package rqueue

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ErrScrapeRequestNotFound means no job has been accepted with that request ID.
var ErrScrapeRequestNotFound = errors.New("scrape request not found")

// ErrScrapeRequestConflict means the request ID was used for different scrape parameters.
var ErrScrapeRequestConflict = errors.New("idempotency key already used for a different scrape request")

// ErrInvalidScrapeRequest means the provider couldn't normalize the request before queueing it.
var ErrInvalidScrapeRequest = errors.New("invalid scrape request")

var errConcurrentScrapeRequest = errors.New("another transaction accepted this scrape request")

type scrapeRequestReceipt struct {
	jobID       string
	fingerprint []byte
}

// ScrapeRequestIDsAvailable checks whether the provider's durable request ledger is installed.
func (c *Client) ScrapeRequestIDsAvailable(ctx context.Context) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	var available bool
	if err := c.dbPool.QueryRow(ctx, `SELECT to_regclass('scrape_requests') IS NOT NULL`).Scan(&available); err != nil {
		return false, fmt.Errorf("check scrape request ledger: %w", err)
	}

	return available, nil
}

// LookupScrapeRequest returns the original encoded job ID even after the job and results have been deleted.
func (c *Client) LookupScrapeRequest(ctx context.Context, requestID uuid.UUID) (string, error) {
	receipt, err := c.readScrapeRequestReceipt(ctx, requestID)
	return receipt.jobID, err
}

// InsertIdempotentJob queues a scrape and records its receipt in one PostgreSQL transaction.
func (c *Client) InsertIdempotentJob(ctx context.Context, requestID uuid.UUID, args ScrapeJobArgs) (string, error) { //nolint:gocritic // River requires ScrapeJobArgs by value.
	if err := normalizeScrapeRequest(&args); err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidScrapeRequest, err)
	}

	encodedArgs, err := json.Marshal(args)
	if err != nil {
		return "", fmt.Errorf("encode scrape request fingerprint: %w", err)
	}

	fingerprint := sha256.Sum256(encodedArgs)

	receipt, err := c.replayScrapeRequest(ctx, requestID, fingerprint[:])
	if !errors.Is(err, ErrScrapeRequestNotFound) {
		return receipt, err
	}

	var acceptedJobID string

	err = pgx.BeginFunc(ctx, c.dbPool, func(tx pgx.Tx) error {
		job, insertErr := c.riverClient.InsertTx(ctx, tx, args, nil)
		if insertErr != nil {
			return fmt.Errorf("insert scrape job: %w", insertErr)
		}

		acceptedJobID = encodeJobID(job.Job.ID)

		inserted, insertErr := tx.Exec(ctx, `INSERT INTO scrape_requests (request_id, payload_hash, remote_job_id)
			VALUES ($1, $2, $3) ON CONFLICT (request_id) DO NOTHING`, requestID.String(), fingerprint[:], acceptedJobID)
		if insertErr != nil {
			return fmt.Errorf("write scrape request receipt: %w", insertErr)
		}

		if inserted.RowsAffected() == 0 {
			// Abort the speculative River insert before reading the winning transaction's receipt.
			return errConcurrentScrapeRequest
		}

		return nil
	})
	if errors.Is(err, errConcurrentScrapeRequest) {
		return c.replayScrapeRequest(ctx, requestID, fingerprint[:])
	}

	if err != nil {
		return "", fmt.Errorf("accept scrape request: %w", err)
	}

	return acceptedJobID, nil
}

func (c *Client) replayScrapeRequest(ctx context.Context, requestID uuid.UUID, fingerprint []byte) (string, error) {
	receipt, err := c.readScrapeRequestReceipt(ctx, requestID)
	if err != nil {
		return "", err
	}

	if !bytes.Equal(receipt.fingerprint, fingerprint) {
		return "", ErrScrapeRequestConflict
	}

	return receipt.jobID, nil
}

func (c *Client) readScrapeRequestReceipt(ctx context.Context, requestID uuid.UUID) (scrapeRequestReceipt, error) {
	var receipt scrapeRequestReceipt

	err := c.dbPool.QueryRow(ctx, `SELECT remote_job_id, payload_hash FROM scrape_requests WHERE request_id = $1`, requestID.String()).Scan(&receipt.jobID, &receipt.fingerprint)
	if errors.Is(err, pgx.ErrNoRows) {
		return scrapeRequestReceipt{}, ErrScrapeRequestNotFound
	}

	if err != nil {
		return scrapeRequestReceipt{}, fmt.Errorf("look up scrape request receipt: %w", err)
	}

	return receipt, nil
}

func normalizeScrapeRequest(args *ScrapeJobArgs) error {
	if err := validateScrapeTimeout(args); err != nil {
		return err
	}

	if args.Radius == 0 {
		args.Radius = 0 // Use the same representation for positive and negative zero.
	}

	if args.GeoCoordinates == "" {
		return nil
	}

	latText, lonText, ok := strings.Cut(args.GeoCoordinates, ",")
	if !ok {
		return fmt.Errorf("geo_coordinates must be latitude,longitude")
	}

	lat, err := canonicalCoordinate(latText, 90)
	if err != nil {
		return fmt.Errorf("invalid latitude: %w", err)
	}

	lon, err := canonicalCoordinate(lonText, 180)
	if err != nil {
		return fmt.Errorf("invalid longitude: %w", err)
	}

	args.GeoCoordinates = lat + "," + lon

	return nil
}

func canonicalCoordinate(text string, maxAngle float64) (string, error) {
	parsed, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	if err != nil {
		return "", err
	}

	if math.IsNaN(parsed) || math.Abs(parsed) > maxAngle {
		return "", fmt.Errorf("coordinate must be between %g and %g", -maxAngle, maxAngle)
	}

	if parsed == 0 {
		return "0", nil
	}

	return strconv.FormatFloat(parsed, 'f', -1, 64), nil
}
