package main

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// newTestServer creates a router instance with discarded logs for clean unit test output.
func newTestServer() http.Handler {
	cfg := Config{
		Port:        "8080",
		LogLevel:    slog.LevelDebug,
		Environment: "test",
		Version:     "1.2.3-test",
	}
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	metrics := NewMetrics()
	return newRouter(cfg, logger, metrics)
}

func TestRootEndpoint(t *testing.T) {
	handler := newTestServer()

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rec.Code)
	}

	var body map[string]string
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("failed to decode JSON response: %v", err)
	}

	if body["message"] != "Hello from DevOps Task!" {
		t.Errorf("unexpected message: %q", body["message"])
	}
	if body["status"] != "running" {
		t.Errorf("unexpected status: %q", body["status"])
	}
	if body["version"] != "1.2.3-test" {
		t.Errorf("unexpected version: %q", body["version"])
	}
}

func TestHealthEndpoint(t *testing.T) {
	handler := newTestServer()

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rec.Code)
	}

	var body map[string]string
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("failed to decode JSON response: %v", err)
	}

	if body["status"] != "healthy" {
		t.Errorf("expected status 'healthy', got %q", body["status"])
	}
}

func TestMetricsEndpoint(t *testing.T) {
	handler := newTestServer()

	// Trigger a 200 OK and a 404 Not Found so both request and error metrics are populated
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/nonexistent", nil))

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rec.Code)
	}

	metricsBody := rec.Body.String()
	expectedSubstrings := []string{
		"http_requests_total",
		"http_errors_total",
		"http_request_duration_seconds_bucket",
		"http_request_duration_seconds_sum",
		"http_request_duration_seconds_count",
		`path="/",status="200"`,
		`path="/other",status="404"`,
	}

	for _, substr := range expectedSubstrings {
		if !strings.Contains(metricsBody, substr) {
			t.Errorf("expected /metrics output to contain %q, got:\n%s", substr, metricsBody)
		}
	}
}

func TestNotFoundReturns404(t *testing.T) {
	handler := newTestServer()

	req := httptest.NewRequest(http.MethodGet, "/unknown", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status 404, got %d", rec.Code)
	}
}
