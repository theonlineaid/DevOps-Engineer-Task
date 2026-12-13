// Package main implements a production-ready HTTP microservice for the
// DevOps Engineer Candidate Assessment Task.
//
// Features:
//   - GET /        : Returns service metadata (message, status, version)
//   - GET /health  : Liveness and readiness probe endpoint
//   - GET /metrics : Exposes Prometheus-compatible metrics (requests, errors, latency histogram)
//   - Structured JSON logging to stdout via log/slog
//   - Environment-variable configuration (PORT, LOG_LEVEL, ENVIRONMENT, APP_VERSION)
//   - Graceful shutdown on SIGTERM / SIGINT
//   - Built-in -healthcheck CLI flag so minimal distroless containers can run Docker HEALTHCHECK
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// appVersion can be overridden at build time via:
// go build -ldflags="-X main.appVersion=1.2.3"
var appVersion = "1.0.0"

// Config holds all runtime configuration loaded from environment variables.
type Config struct {
	Port        string
	LogLevel    slog.Level
	Environment string
	Version     string
}

// loadConfig reads configuration from environment variables with sensible defaults.
func loadConfig() Config {
	port := getEnv("PORT", "8080")
	env := getEnv("ENVIRONMENT", "development")
	version := getEnv("APP_VERSION", appVersion)
	level := parseLogLevel(getEnv("LOG_LEVEL", "info"))

	return Config{
		Port:        port,
		LogLevel:    level,
		Environment: env,
		Version:     version,
	}
}

// getEnv returns the value of an environment variable or a fallback default.
func getEnv(key, fallback string) string {
	if val, ok := os.LookupEnv(key); ok && strings.TrimSpace(val) != "" {
		return strings.TrimSpace(val)
	}
	return fallback
}

// parseLogLevel converts a string log level into a slog.Level.
func parseLogLevel(levelStr string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(levelStr)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// ---------------------------------------------------------------------------
// Thread-safe Prometheus Metrics Registry (Zero external dependencies)
// ---------------------------------------------------------------------------

// histogramBuckets defines standard Prometheus latency buckets in seconds.
var histogramBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1.0, 2.5, 5.0}

type metricKey struct {
	Method string
	Path   string
	Status string
}

type histogramData struct {
	Buckets []uint64 // cumulative counts per bucket + 1 for +Inf
	Sum     float64
	Count   uint64
}

// Metrics stores HTTP request counters, error counters, and latency histograms.
type Metrics struct {
	mu       sync.RWMutex
	requests map[metricKey]uint64
	errors   map[metricKey]uint64
	latency  map[string]*histogramData // keyed by path
}

// NewMetrics initializes an empty Metrics registry.
func NewMetrics() *Metrics {
	return &Metrics{
		requests: make(map[metricKey]uint64),
		errors:   make(map[metricKey]uint64),
		latency:  make(map[string]*histogramData),
	}
}

// Observe records a completed HTTP request's count, error status, and duration.
func (m *Metrics) Observe(method, path string, status int, duration time.Duration) {
	statusStr := strconv.Itoa(status)
	key := metricKey{Method: method, Path: path, Status: statusStr}
	secs := duration.Seconds()

	m.mu.Lock()
	defer m.mu.Unlock()

	m.requests[key]++
	if status >= 400 {
		m.errors[key]++
	}

	h, exists := m.latency[path]
	if !exists {
		h = &histogramData{
			Buckets: make([]uint64, len(histogramBuckets)+1), // +1 for +Inf
		}
		m.latency[path] = h
	}

	// Increment every bucket whose upper bound >= secs (cumulative histogram)
	for i, bound := range histogramBuckets {
		if secs <= bound {
			h.Buckets[i]++
		}
	}
	// Always increment +Inf bucket
	h.Buckets[len(histogramBuckets)]++
	h.Sum += secs
	h.Count++
}

// WritePrometheus writes all collected metrics in Prometheus text exposition format (v0.0.4).
func (m *Metrics) WritePrometheus(w http.ResponseWriter) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")

	var sb strings.Builder

	// 1. Total HTTP requests counter
	sb.WriteString("# HELP http_requests_total Total number of HTTP requests processed.\n")
	sb.WriteString("# TYPE http_requests_total counter\n")
	reqKeys := sortedKeys(m.requests)
	for _, k := range reqKeys {
		fmt.Fprintf(&sb, "http_requests_total{method=%q,path=%q,status=%q} %d\n",
			k.Method, k.Path, k.Status, m.requests[k])
	}

	// 2. Total HTTP error responses counter (4xx and 5xx)
	sb.WriteString("# HELP http_errors_total Total number of HTTP requests resulting in 4xx or 5xx errors.\n")
	sb.WriteString("# TYPE http_errors_total counter\n")
	errKeys := sortedKeys(m.errors)
	for _, k := range errKeys {
		fmt.Fprintf(&sb, "http_errors_total{method=%q,path=%q,status=%q} %d\n",
			k.Method, k.Path, k.Status, m.errors[k])
	}

	// 3. HTTP request latency histogram
	sb.WriteString("# HELP http_request_duration_seconds HTTP request latency distributions in seconds.\n")
	sb.WriteString("# TYPE http_request_duration_seconds histogram\n")

	paths := make([]string, 0, len(m.latency))
	for p := range m.latency {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	for _, path := range paths {
		h := m.latency[path]
		for i, bound := range histogramBuckets {
			fmt.Fprintf(&sb, "http_request_duration_seconds_bucket{path=%q,le=%q} %d\n",
				path, strconv.FormatFloat(bound, 'f', -1, 64), h.Buckets[i])
		}
		fmt.Fprintf(&sb, "http_request_duration_seconds_bucket{path=%q,le=\"+Inf\"} %d\n",
			path, h.Buckets[len(histogramBuckets)])
		fmt.Fprintf(&sb, "http_request_duration_seconds_sum{path=%q} %g\n", path, h.Sum)
		fmt.Fprintf(&sb, "http_request_duration_seconds_count{path=%q} %d\n", path, h.Count)
	}

	_, _ = w.Write([]byte(sb.String()))
}

func sortedKeys(m map[metricKey]uint64) []metricKey {
	keys := make([]metricKey, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].Path != keys[j].Path {
			return keys[i].Path < keys[j].Path
		}
		if keys[i].Method != keys[j].Method {
			return keys[i].Method < keys[j].Method
		}
		return keys[i].Status < keys[j].Status
	})
	return keys
}

// ---------------------------------------------------------------------------
// HTTP Handlers & Middleware
// ---------------------------------------------------------------------------

// statusResponseWriter wraps http.ResponseWriter to capture the HTTP status code.
type statusResponseWriter struct {
	http.ResponseWriter
	statusCode int
}

func (srw *statusResponseWriter) WriteHeader(code int) {
	srw.statusCode = code
	srw.ResponseWriter.WriteHeader(code)
}

// newRouter builds the HTTP handler with logging and metrics middleware.
func newRouter(cfg Config, logger *slog.Logger, metrics *Metrics) http.Handler {
	mux := http.NewServeMux()

	// GET / - Root endpoint returning service info
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			writeJSON(w, http.StatusNotFound, map[string]string{
				"error": "not found",
				"path":  r.URL.Path,
			})
			return
		}
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{
				"error": "method not allowed",
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{
			"message": "Hello from DevOps Task!",
			"status":  "running",
			"version": cfg.Version,
		})
	})

	// GET /health - Liveness and readiness check endpoint
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{
				"error": "method not allowed",
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{
			"status":      "healthy",
			"environment": cfg.Environment,
			"version":     cfg.Version,
		})
	})

	// GET /metrics - Prometheus exposition endpoint
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{
				"error": "method not allowed",
			})
			return
		}
		metrics.WritePrometheus(w)
	})

	// GET /error-test - Optional helper endpoint to simulate 500 errors for testing alerts/logs
	mux.HandleFunc("/error-test", func(w http.ResponseWriter, r *http.Request) {
		logger.Error("simulated internal server error triggered",
			slog.String("path", r.URL.Path),
			slog.String("method", r.Method),
		)
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error": "simulated internal server error",
		})
	})

	// Wrap mux with observability middleware (metrics + structured JSON access logging)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		srw := &statusResponseWriter{ResponseWriter: w, statusCode: http.StatusOK}

		mux.ServeHTTP(srw, r)

		duration := time.Since(start)
		// Normalize unknown paths to avoid high-cardinality metric explosion
		metricPath := normalizePath(r.URL.Path)
		metrics.Observe(r.Method, metricPath, srw.statusCode, duration)

		// Log every request as structured JSON to stdout.
		// Skip noisy /health and /metrics debug logs unless LOG_LEVEL=debug.
		logLevel := slog.LevelInfo
		if srw.statusCode >= 500 {
			logLevel = slog.LevelError
		} else if srw.statusCode >= 400 {
			logLevel = slog.LevelWarn
		} else if r.URL.Path == "/health" || r.URL.Path == "/metrics" {
			logLevel = slog.LevelDebug
		}

		logger.Log(r.Context(), logLevel, "http_request",
			slog.String("method", r.Method),
			slog.String("path", metricPath),
			slog.Int("status", srw.statusCode),
			slog.Float64("duration_ms", float64(duration.Microseconds())/1000.0),
			slog.String("remote_addr", r.RemoteAddr),
		)
	})
}

// normalizePath maps known routes directly and groups unknown routes under "/other"
// to keep Prometheus & Loki label cardinality bounded.
func normalizePath(p string) string {
	switch p {
	case "/", "/health", "/metrics", "/error-test":
		return p
	default:
		return "/other"
	}
}

// writeJSON serializes payload as JSON with the given HTTP status code.
func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// runHealthcheck performs an HTTP GET against the local /health endpoint.
// Used by Docker HEALTHCHECK in distroless images where curl/wget are absent.
func runHealthcheck(port string) int {
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://127.0.0.1:" + port + "/health")
	if err != nil {
		fmt.Fprintf(os.Stderr, "healthcheck failed: %v\n", err)
		return 1
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		fmt.Fprintf(os.Stderr, "healthcheck returned status %d\n", resp.StatusCode)
		return 1
	}
	return 0
}

func main() {
	healthcheckFlag := flag.Bool("healthcheck", false, "Run local HTTP healthcheck and exit")
	flag.Parse()

	cfg := loadConfig()

	if *healthcheckFlag {
		os.Exit(runHealthcheck(cfg.Port))
	}

	// Configure structured JSON logger to stdout with environment metadata
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: cfg.LogLevel,
	})).With(
		slog.String("service", "devops-task-api"),
		slog.String("env", cfg.Environment),
		slog.String("version", cfg.Version),
	)

	metrics := NewMetrics()
	handler := newRouter(cfg, logger, metrics)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	// Listen for SIGTERM / SIGINT to trigger graceful shutdown
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	go func() {
		logger.Info("starting HTTP server", slog.String("port", cfg.Port))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("server failed unexpectedly", slog.String("error", err.Error()))
			os.Exit(1)
		}
	}()

	// Block until shutdown signal is received
	<-ctx.Done()
	logger.Info("shutdown signal received, draining active connections")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", slog.String("error", err.Error()))
		os.Exit(1)
	}

	logger.Info("server stopped cleanly")
}
