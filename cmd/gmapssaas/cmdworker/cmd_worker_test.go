//nolint:testpackage // exercises the internal health-server lifecycle and shared worker statistics
package cmdworker

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gosom/google-maps-scraper/scraper"
)

func TestHealthServersCanShareANetwork(t *testing.T) {
	workerStats.startedAt = time.Now()
	workerStats.concurrency = 1
	client := &http.Client{Timeout: time.Second}
	start := func() (string, context.CancelFunc, <-chan struct{}) {
		t.Helper()

		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}

		address, ok := listener.Addr().(*net.TCPAddr)
		if !ok {
			_ = listener.Close()

			t.Fatal("expected a TCP listener")
		}

		port := address.Port

		if err := listener.Close(); err != nil {
			t.Fatal(err)
		}

		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		manager := scraper.NewScraperManager(nil, 1, true, false, 100, nil)

		go func() {
			defer close(done)

			runHealthServer(ctx, manager, port)
		}()

		t.Cleanup(func() {
			cancel()

			select {
			case <-done:
			case <-time.After(6 * time.Second):
				t.Error("health server did not stop")
			}
		})

		url := "http://127.0.0.1:" + strconv.Itoa(port) + "/health"

		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			response, err := client.Get(url)
			if err == nil {
				_ = response.Body.Close()
				return url, cancel, done
			}

			time.Sleep(10 * time.Millisecond)
		}

		t.Fatal("health server did not become reachable")

		return "", cancel, done
	}

	firstURL, stopFirst, firstDone := start()

	secondURL, _, _ := start()
	if firstURL == secondURL {
		t.Fatal("health servers must use different ports")
	}

	stopFirst()

	select {
	case <-firstDone:
	case <-time.After(6 * time.Second):
		t.Fatal("first health server did not stop")
	}

	response, err := client.Get(secondURL)
	if err != nil {
		t.Fatalf("stopping the first health server affected the second: %v", err)
	}
	defer response.Body.Close()

	var health struct {
		Status string `json:"status"`
		Worker string `json:"worker"`
	}
	if err := json.NewDecoder(response.Body).Decode(&health); err != nil {
		t.Fatal(err)
	}

	if response.StatusCode != http.StatusOK || health.Status != "ok" || health.Worker != "running" {
		t.Fatalf("unexpected second worker health: %+v (HTTP %d)", health, response.StatusCode)
	}
}

func TestInvalidHealthPortFailsBeforeDatabaseConnection(t *testing.T) {
	command := *Command

	err := command.Run(context.Background(), []string{"worker", "--health-port", "65536"})
	if err == nil || !strings.Contains(err.Error(), "health-port must be between") {
		t.Fatalf("expected invalid health port error, got %v", err)
	}
}
