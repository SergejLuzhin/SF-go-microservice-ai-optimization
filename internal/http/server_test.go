package http

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandlePostMetrics_Valid(t *testing.T) {
	srv := NewServer(":8080")
	srv.SetupRoutes()

	body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":50.0,"rps":100.0}`
	req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"accepted":true`) {
		t.Fatalf("unexpected body: %s", w.Body.String())
	}
}

func TestHandlePostMetrics_BodyTooLarge(t *testing.T) {
	srv := NewServer(":8080")
	srv.SetupRoutes()

	body := strings.Repeat("x", 10*1024*1024)
	req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(body))
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for large body, got %d", w.Code)
	}
}

func TestHandlePostMetrics_EmptyBody(t *testing.T) {
	srv := NewServer(":8080")
	srv.SetupRoutes()

	req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(""))
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestHandlePostMetrics_CPUBoundaryLow(t *testing.T) {
	srv := NewServer(":8080")
	srv.SetupRoutes()

	body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":0,"rps":100}`
	req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(body))
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for CPU=0, got %d", w.Code)
	}
}

func TestHandlePostMetrics_CPUBoundaryHigh(t *testing.T) {
	srv := NewServer(":8080")
	srv.SetupRoutes()

	body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":100,"rps":100}`
	req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(body))
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for CPU=100, got %d", w.Code)
	}
}

func TestHandlePostMetrics_UnknownField(t *testing.T) {
	srv := NewServer(":8080")
	srv.SetupRoutes()

	body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":50,"rps":100,"extra":1}`
	req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(body))
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestHandlePostMetrics_ZeroRPS(t *testing.T) {
	srv := NewServer(":8080")
	srv.SetupRoutes()

	body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":50,"rps":0}`
	req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(body))
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for RPS=0, got %d", w.Code)
	}
}

func TestHandlePostMetrics_ZeroCPU(t *testing.T) {
	srv := NewServer(":8080")
	srv.SetupRoutes()

	body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":0,"rps":100}`
	req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(body))
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for CPU=0, got %d", w.Code)
	}
}
