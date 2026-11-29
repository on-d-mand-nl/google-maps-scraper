package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/gosom/google-maps-scraper/api"
	"github.com/gosom/google-maps-scraper/migrations"
	"github.com/gosom/google-maps-scraper/rqueue"
)

const requestRoute = "/api/v1/scrape/idempotent"

type testAPIKeyStore struct{}

func (testAPIKeyStore) ValidateAPIKey(_ context.Context, key string) (userID int, name string, err error) {
	if key != "test-key" {
		return 0, "", errors.New("invalid test key")
	}

	return 1, "test", nil
}

func serveScrapeRequest(router http.Handler, method, path, body string, keys ...string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("X-API-Key", "test-key")

	for _, key := range keys {
		request.Header.Add("Idempotency-Key", key)
	}

	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	return response
}

func TestIdempotentRoutesRejectInvalidRequestIDs(t *testing.T) {
	router := chi.NewRouter()
	api.Routes(router, api.NewAppState(nil, testAPIKeyStore{}))

	const valid = "7fbedb02-d9d6-40e7-912b-e1173d42ea3a"
	for _, keys := range [][]string{nil, {"garbage"}, {"00000000-0000-0000-0000-000000000000"}, {strings.ReplaceAll(valid, "-", "")}, {valid, valid}} {
		response := serveScrapeRequest(router, http.MethodPost, requestRoute, `{"keyword":"restaurants"}`, keys...)
		require.Equal(t, http.StatusBadRequest, response.Code)
	}

	response := serveScrapeRequest(router, http.MethodGet, "/api/v1/requests/invalid", "")
	require.Equal(t, http.StatusBadRequest, response.Code)

	request := httptest.NewRequest(http.MethodPost, requestRoute, strings.NewReader(`{"keyword":"restaurants"}`))
	request.Header.Set("Idempotency-Key", valid)

	unauthorized := httptest.NewRecorder()
	router.ServeHTTP(unauthorized, request)
	require.Equal(t, http.StatusUnauthorized, unauthorized.Code)
}

func TestHealthReturnsUnavailableWhenCapabilityCheckFails(t *testing.T) {
	pool, err := pgxpool.New(context.Background(), "postgres://127.0.0.1:1/disposable?sslmode=disable")
	require.NoError(t, err)

	defer pool.Close()

	queue, err := rqueue.NewClient(pool, nil)
	require.NoError(t, err)
	pool.Close()

	router := chi.NewRouter()
	api.Routes(router, api.NewAppState(queue, testAPIKeyStore{}))
	response := serveScrapeRequest(router, http.MethodGet, "/api/v1/health", "")
	require.Equal(t, http.StatusServiceUnavailable, response.Code)
	require.NotContains(t, response.Body.String(), "idempotencyKey")
}

func TestIdempotentScrapeUsesOneDurableJob(t *testing.T) {
	dsn := os.Getenv("GOSOM_IDEMPOTENCY_TEST_DSN")
	if dsn == "" {
		t.Skip("set GOSOM_IDEMPOTENCY_TEST_DSN to a disposable empty PostgreSQL database")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err)

	defer pool.Close()

	var empty bool

	err = pool.QueryRow(ctx, `SELECT to_regclass('river_job') IS NULL AND to_regclass('scrape_requests') IS NULL`).Scan(&empty)
	require.NoError(t, err)
	require.True(t, empty, "use a new disposable PostgreSQL database")

	queue, err := rqueue.NewClient(pool, nil)
	require.NoError(t, err)

	router := chi.NewRouter()
	api.Routes(router, api.NewAppState(queue, testAPIKeyStore{}))

	readHealth := func() api.HealthCheckResponse {
		response := serveScrapeRequest(router, http.MethodGet, "/api/v1/health", "")
		require.Equal(t, http.StatusOK, response.Code)

		var health api.HealthCheckResponse
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &health))
		require.Equal(t, "ok", health.Status)

		return health
	}

	require.Nil(t, readHealth().Features)

	_, err = migrations.RunWithDSN(dsn)
	require.NoError(t, err)

	health := readHealth()
	require.NotNil(t, health.Features)
	require.True(t, health.Features.IdempotencyKey)

	const key = "7fbedb02-d9d6-40e7-912b-e1173d42ea3a"

	lookupPath := "/api/v1/requests/" + key
	missing := serveScrapeRequest(router, http.MethodGet, lookupPath, "")
	require.Equal(t, http.StatusNotFound, missing.Code)

	const (
		body        = `{"keyword":"restaurants","geo_coordinates":"52.10, 4.20"}`
		equivalent  = `{"timeout":300,"geo_coordinates":"52.1,4.2","lang":"en","max_depth":1,"keyword":"restaurants"}`
		submissions = 20
	)

	begin := make(chan struct{})

	responses := make(chan *httptest.ResponseRecorder, submissions)
	for i := range submissions {
		go func() {
			<-begin

			if i%2 == 0 {
				responses <- serveScrapeRequest(router, http.MethodPost, requestRoute, body, key)
				return
			}

			responses <- serveScrapeRequest(router, http.MethodPost, requestRoute, equivalent, strings.ToUpper(key))
		}()
	}

	close(begin)

	var receipt api.ScrapeResponse

	for i := range submissions {
		var response *httptest.ResponseRecorder
		select {
		case response = <-responses:
		case <-ctx.Done():
			t.Fatal("timed out waiting for concurrent scrape submissions")
		}

		require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())

		var got api.ScrapeResponse
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &got))
		require.NotEmpty(t, got.JobID)
		require.Equal(t, "pending", got.Status)

		if i == 0 {
			receipt = got
		} else {
			require.Equal(t, receipt, got)
		}
	}

	assertJobCount := func(expected int) {
		var jobs int

		err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM river_job WHERE kind = 'scrape'`).Scan(&jobs)
		require.NoError(t, err)
		require.Equal(t, expected, jobs)
	}
	assertJobCount(1)

	conflict := serveScrapeRequest(router, http.MethodPost, requestRoute, `{"keyword":"restaurants","geo_coordinates":"51.1,4.2"}`, key)
	require.Equal(t, http.StatusConflict, conflict.Code)
	assertJobCount(1)

	// Simulate the provider's deletion worker. Receipts survive job and result cleanup.
	_, err = pool.Exec(ctx, `DELETE FROM river_job WHERE kind = 'scrape'`)
	require.NoError(t, err)

	for _, method := range []string{http.MethodGet, http.MethodPost} {
		path, requestBody, status := lookupPath, "", http.StatusOK
		if method == http.MethodPost {
			path, requestBody, status = requestRoute, equivalent, http.StatusAccepted
		}

		response := serveScrapeRequest(router, method, path, requestBody, key)
		require.Equal(t, status, response.Code)

		var got api.ScrapeResponse
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &got))
		require.Equal(t, receipt, got)
	}

	assertJobCount(0)

	legacy := serveScrapeRequest(router, http.MethodPost, "/api/v1/scrape", body)
	require.Equal(t, http.StatusAccepted, legacy.Code)
	assertJobCount(1)
}
