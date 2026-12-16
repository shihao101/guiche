package httpapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/shihao101/guiche/internal/platform/config"
)

func testConfig() config.Config {
	return config.Config{
		HTTPAddr:          "127.0.0.1:0",
		ReadHeaderTimeout: time.Second,
		ReadTimeout:       time.Second,
		WriteTimeout:      time.Second,
		IdleTimeout:       time.Second,
		ShutdownTimeout:   time.Second,
	}
}

func TestMemoryRoutesRegisterWithoutPatternConflict(t *testing.T) {
	mux := http.NewServeMux()
	registerMemoryRoutes(mux, nil, nil, nil, nil)
}

func TestLiveEndpoint(t *testing.T) {
	t.Parallel()
	api := New(testConfig(), BuildInfo{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/health/live", nil)

	api.httpServer.Handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if !strings.Contains(recorder.Body.String(), "alive") {
		t.Fatalf("body does not report alive: %s", recorder.Body.String())
	}
	if recorder.Header().Get("X-Request-ID") == "" {
		t.Fatal("missing X-Request-ID response header")
	}
}

func TestReadyEndpointIsClosedUntilChecksAreConfigured(t *testing.T) {
	t.Parallel()
	api := New(testConfig(), BuildInfo{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/health/ready", nil)

	api.httpServer.Handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusServiceUnavailable)
	}
}

func TestReadyEndpointChecksDependencies(t *testing.T) {
	t.Parallel()
	api := New(testConfig(), BuildInfo{}, slog.New(slog.NewTextHandler(io.Discard, nil)),
		ReadinessCheck{Name: "postgres", Check: func(context.Context) error { return nil }},
		ReadinessCheck{Name: "policy", Check: func(context.Context) error { return errors.New("not initialized") }},
	)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/health/ready", nil)

	api.httpServer.Handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusServiceUnavailable)
	}
	if !strings.Contains(recorder.Body.String(), "postgres") || !strings.Contains(recorder.Body.String(), "policy") {
		t.Fatalf("readiness response missing dependency statuses: %s", recorder.Body.String())
	}
}

func TestVersionEndpoint(t *testing.T) {
	t.Parallel()
	api := New(testConfig(), BuildInfo{Version: "1.0.0", BuildID: "unit-test"}, nil)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/version", nil)

	api.httpServer.Handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if !strings.Contains(recorder.Body.String(), "1.0.0") {
		t.Fatalf("version response missing version: %s", recorder.Body.String())
	}
}
