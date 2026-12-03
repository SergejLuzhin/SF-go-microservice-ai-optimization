package http

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go-microservice-ai-optimization/internal/engine"
)

type noopWindowStore struct{}

func (noopWindowStore) UpdateAndRead(rps float64) (float64, []float64, error) {
	return 0, nil, nil
}

func (noopWindowStore) ReadWindow() ([]float64, error) {
	return nil, nil
}

func (noopWindowStore) Close() error { return nil }

func (noopWindowStore) Ping() error { return nil }

func (noopWindowStore) GetCache(key string) (string, error) {
	return "", nil
}

func (noopWindowStore) SetCache(key, value string, ttl time.Duration) error {
	return nil
}

func newHealthzServer(t *testing.T) *Server {
	t.Helper()
	tws := noopWindowStore{}
	eng := engine.NewEngine(tws)
	eng.Run()
	t.Cleanup(func() { eng.Shutdown() })
	srv := NewServer(":8080", eng, tws, true, &testMetricsCollector{})
	srv.SetupRoutes()
	return srv
}

func TestHandleHealthz_Get(t *testing.T) {
	srv := newHealthzServer(t)

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"status":"ok"`) {
		t.Fatalf("unexpected body: %s", w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("expected Content-Type application/json, got %s", ct)
	}
}

func TestHandleHealthz_Post(t *testing.T) {
	srv := newHealthzServer(t)

	req := httptest.NewRequest(http.MethodPost, "/healthz", nil)
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", w.Code)
	}
}

func TestHandleHealthz_Delete(t *testing.T) {
	srv := newHealthzServer(t)

	req := httptest.NewRequest(http.MethodDelete, "/healthz", nil)
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", w.Code)
	}
}
