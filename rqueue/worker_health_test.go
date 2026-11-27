//nolint:testpackage // Exercise private worker health and port-selection helpers without exporting them.
package rqueue

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPWorkerHealth(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		code       int
		reachable  bool
	}{
		{"healthy", `{"status":"ok","jobs_processed":2,"results_collected":8}`, 200, true},
		{"invalid", `invalid`, 200, false},
		{"error", `{"status":"ok"}`, 503, false},
		{"unhealthy", `{"status":"error"}`, 200, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(tc.code); _, _ = w.Write([]byte(tc.body)) }))
			defer server.Close()

			result := checkHTTPWorkerHealth(context.Background(), strings.TrimPrefix(server.URL, "http://"))
			if result.Reachable != tc.reachable || result.CheckedAt == "" {
				t.Fatalf("unexpected health: %+v", result)
			}

			if tc.reachable && result.ResultsCollected != 8 {
				t.Fatalf("metrics lost: %+v", result)
			}
		})
	}
}

func TestExternalWorkerHealthAddress(t *testing.T) {
	for _, tc := range []struct{ port, want string }{
		{"", "100.64.0.1:18080"},
		{"18081", "100.64.0.1:18081"},
		{"18082", "100.64.0.1:18082"},
		{"bad", "100.64.0.1:18080"},
		{"0", "100.64.0.1:18080"},
		{"65536", "100.64.0.1:18080"},
	} {
		if got := externalWorkerHealthAddress("100.64.0.1", tc.port); got != tc.want {
			t.Errorf("port %q: got %q, want %q", tc.port, got, tc.want)
		}
	}
}
