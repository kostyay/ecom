package mcp

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestOTLPUsage(t *testing.T) {
	requests := make(chan string, 2)
	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Type") != "application/x-protobuf" {
			w.WriteHeader(http.StatusUnsupportedMediaType)
			return
		}
		if n, err := io.Copy(io.Discard, r.Body); err != nil || n == 0 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		requests <- r.URL.Path
		w.Header().Set("Content-Type", "application/x-protobuf")
	}))
	defer collector.Close()

	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", collector.URL)
	usage, flush, err := startUsage(t.Context(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	usage.record(t.Context(), "search", "bike-discount", time.Now(), nil)
	if err := flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	close(requests)
	seen := make(map[string]bool)
	for path := range requests {
		seen[path] = true
	}
	if !seen["/v1/logs"] || !seen["/v1/traces"] {
		t.Fatalf("received OTLP paths %v", seen)
	}
}
