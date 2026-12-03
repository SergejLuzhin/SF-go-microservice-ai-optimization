package http

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go-microservice-ai-optimization/internal/engine"
)

func TestHandleHealthz_Get(t *testing.T) {
	eng := engine.NewEngine()
	eng.Run()
	defer eng.Shutdown()
	srv := NewServer(":8080", eng)
	srv.SetupRoutes()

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
	eng := engine.NewEngine()
	eng.Run()
	defer eng.Shutdown()
	srv := NewServer(":8080", eng)
	srv.SetupRoutes()

	req := httptest.NewRequest(http.MethodPost, "/healthz", nil)
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", w.Code)
	}
}

func TestHandleHealthz_Delete(t *testing.T) {
	eng := engine.NewEngine()
	eng.Run()
	defer eng.Shutdown()
	srv := NewServer(":8080", eng)
	srv.SetupRoutes()

	req := httptest.NewRequest(http.MethodDelete, "/healthz", nil)
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", w.Code)
	}
}
