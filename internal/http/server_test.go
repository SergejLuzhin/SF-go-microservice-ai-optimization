package http

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go-microservice-ai-optimization/internal/engine"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	eng := engine.NewEngine()
	eng.Run()
	t.Cleanup(func() { eng.Shutdown() })
	srv := NewServer(":8080", eng)
	srv.SetupRoutes()
	return srv
}

func TestHandlePostMetrics_Valid(t *testing.T) {
	srv := newTestServer(t)

	body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":50.0,"rps":100.0}`
	req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"accepted":true`) {
		t.Fatalf("unexpected body: %s", w.Body.String())
	}
}

func TestHandlePostMetrics_BodyTooLarge(t *testing.T) {
	srv := newTestServer(t)

	body := strings.Repeat("x", 10*1024*1024)
	req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(body))
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for large body, got %d", w.Code)
	}
}

func TestHandlePostMetrics_EmptyBody(t *testing.T) {
	srv := newTestServer(t)

	req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(""))
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestHandlePostMetrics_CPUBoundaryLow(t *testing.T) {
	srv := newTestServer(t)

	body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":0,"rps":100}`
	req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(body))
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for CPU=0, got %d", w.Code)
	}
}

func TestHandlePostMetrics_CPUBoundaryHigh(t *testing.T) {
	srv := newTestServer(t)

	body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":100,"rps":100}`
	req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(body))
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for CPU=100, got %d", w.Code)
	}
}

func TestHandlePostMetrics_UnknownField(t *testing.T) {
	srv := newTestServer(t)

	body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":50,"rps":100,"extra":1}`
	req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(body))
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestHandlePostMetrics_ZeroRPS(t *testing.T) {
	srv := newTestServer(t)

	body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":50,"rps":0}`
	req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(body))
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for RPS=0, got %d", w.Code)
	}
}

func TestHandlePostMetrics_ZeroCPU(t *testing.T) {
	srv := newTestServer(t)

	body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":0,"rps":100}`
	req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(body))
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for CPU=0, got %d", w.Code)
	}
}

func TestHandlePostMetrics_ReturnsAnomalyFlag(t *testing.T) {
	srv := newTestServer(t)

	for i := 0; i < 50; i++ {
		body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":50,"rps":100}`
		req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(body))
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, req)
	}

	body := `{"timestamp":"2026-01-15T10:30:01Z","cpu":50,"rps":350}`
	req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(body))
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if !strings.Contains(w.Body.String(), `"anomaly":true`) {
		t.Fatalf("expected anomaly:true, got body: %s", w.Body.String())
	}
}

func TestHandleAnalyze_Empty(t *testing.T) {
	srv := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/analyze", nil)
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"error"`) {
		t.Fatalf("unexpected body: %s", w.Body.String())
	}
}

func TestHandleAnalyze_AfterPost(t *testing.T) {
	srv := newTestServer(t)

	body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":50,"rps":100}`
	req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(body))
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	req = httptest.NewRequest(http.MethodGet, "/analyze", nil)
	w = httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	bodyStr := w.Body.String()
	for _, field := range []string{"prediction", "isAnomaly", "windowSize", "isWarmup"} {
		if !strings.Contains(bodyStr, `"`+field+`"`) {
			t.Fatalf("missing field %s in body: %s", field, bodyStr)
		}
	}
}

func TestHandleAnalyze_Warmup(t *testing.T) {
	srv := newTestServer(t)

	for i := 0; i < 10; i++ {
		body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":50,"rps":100}`
		req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(body))
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, req)
	}

	req := httptest.NewRequest(http.MethodGet, "/analyze", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"isWarmup":true`) {
		t.Fatalf("expected isWarmup:true, got body: %s", w.Body.String())
	}
}

func TestHandleAnalyze_PostWarmup(t *testing.T) {
	srv := newTestServer(t)

	for i := 0; i < 51; i++ {
		body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":50,"rps":100}`
		req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(body))
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, req)
	}

	req := httptest.NewRequest(http.MethodGet, "/analyze", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"isWarmup":false`) {
		t.Fatalf("expected isWarmup:false, got body: %s", w.Body.String())
	}
}

func TestHandleAnalyze_AfterAnomaly(t *testing.T) {
	srv := newTestServer(t)

	var w *httptest.ResponseRecorder
	for i := 0; i < 50; i++ {
		body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":50,"rps":100}`
		req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(body))
		w = httptest.NewRecorder()
		srv.ServeHTTP(w, req)
	}

	body := `{"timestamp":"2026-01-15T10:30:01Z","cpu":50,"rps":350}`
	req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(body))
	w = httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	req = httptest.NewRequest(http.MethodGet, "/analyze", nil)
	w = httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"isAnomaly":true`) {
		t.Fatalf("expected isAnomaly:true, got body: %s", w.Body.String())
	}
}

func TestHandlePostMetrics_AcceptedZeroRPS(t *testing.T) {
	srv := newTestServer(t)

	body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":50,"rps":0}`
	req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(body))
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"accepted":true`) {
		t.Fatalf("unexpected body: %s", w.Body.String())
	}
}

func TestHealthz(t *testing.T) {
	srv := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"status":"ok"`) {
		t.Fatalf("unexpected body: %s", w.Body.String())
	}
}
