package http

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go-microservice-ai-optimization/internal/engine"
)

type testWindowStore struct {
	current        float64
	history        []float64
	readData       []float64
	returnErr      error
	cachedValue    string
	setCacheCalled bool
	setCacheKey    string
	setCacheValue  string
	setCacheTTL    time.Duration
}

func (tws *testWindowStore) UpdateAndRead(rps float64) (float64, []float64, error) {
	tws.current = rps
	tws.history = append(tws.history, rps)
	if len(tws.history) > 50 {
		tws.history = tws.history[len(tws.history)-50:]
	}
	return rps, tws.history, tws.returnErr
}

func (tws *testWindowStore) ReadWindow() ([]float64, error) {
	if tws.returnErr != nil {
		return nil, tws.returnErr
	}
	if tws.readData != nil {
		return tws.readData, nil
	}
	if tws.current == 0 && len(tws.history) == 0 {
		return nil, nil
	}
	result := make([]float64, 0, len(tws.history)+1)
	result = append(result, tws.current)
	result = append(result, tws.history...)
	return result, nil
}

func (tws *testWindowStore) Close() error {
	return nil
}

func (tws *testWindowStore) Ping() error {
	return tws.returnErr
}

func (tws *testWindowStore) GetCache(key string) (string, error) {
	if tws.cachedValue != "" {
		return tws.cachedValue, nil
	}
	return "", nil
}

func (tws *testWindowStore) SetCache(key, value string, ttl time.Duration) error {
	tws.setCacheCalled = true
	tws.setCacheKey = key
	tws.setCacheValue = value
	tws.setCacheTTL = ttl
	return nil
}

type testWindowStoreWriteErr struct {
	testWindowStore
}

func (tws *testWindowStoreWriteErr) Ping() error {
	return nil
}

func (tws *testWindowStoreWriteErr) UpdateAndRead(rps float64) (float64, []float64, error) {
	return 0, nil, errors.New("redis write error")
}

type testMetricsCollector struct {
	accepted int
	anomaly  int
	durObs   bool
}

func (m *testMetricsCollector) IncAccepted()                      { m.accepted++ }
func (m *testMetricsCollector) IncAnomaly()                       { m.anomaly++ }
func (m *testMetricsCollector) ObservePostDuration(time.Duration) { m.durObs = true }

func newTestServer(t *testing.T) *Server {
	t.Helper()
	tws := &testWindowStore{
		readData: nil,
	}
	eng := engine.NewEngine(tws)
	eng.Run()
	t.Cleanup(func() { eng.Shutdown() })
	srv := NewServer(":8080", eng, tws, true, &testMetricsCollector{})
	srv.SetupRoutes()
	return srv
}

func newTestServerWithRedisErr(t *testing.T) *Server {
	t.Helper()
	tws := &testWindowStore{
		returnErr: errors.New("redis unavailable"),
	}
	eng := engine.NewEngine(tws)
	eng.Run()
	t.Cleanup(func() { eng.Shutdown() })
	srv := NewServer(":8080", eng, tws, true, &testMetricsCollector{})
	srv.SetupRoutes()
	return srv
}

func newTestServerWithPingErr(t *testing.T) *Server {
	t.Helper()
	tws := &testWindowStore{
		returnErr: errors.New("redis unavailable"),
	}
	eng := engine.NewEngine(tws)
	eng.Run()
	t.Cleanup(func() { eng.Shutdown() })
	srv := NewServer(":8080", eng, tws, true, &testMetricsCollector{})
	srv.SetupRoutes()
	return srv
}

func newTestServerWithEmptyRead(t *testing.T) *Server {
	t.Helper()
	tws := &testWindowStore{
		readData: nil,
	}
	eng := engine.NewEngine(tws)
	eng.Run()
	t.Cleanup(func() { eng.Shutdown() })
	srv := NewServer(":8080", eng, tws, true, &testMetricsCollector{})
	srv.SetupRoutes()
	return srv
}

func newTestServerCacheDisabled(t *testing.T) *Server {
	t.Helper()
	tws := &testWindowStore{
		readData: nil,
	}
	eng := engine.NewEngine(tws)
	eng.Run()
	t.Cleanup(func() { eng.Shutdown() })
	srv := NewServer(":8080", eng, tws, false, &testMetricsCollector{})
	srv.SetupRoutes()
	return srv
}

func newTestServerWithWriteErr(t *testing.T) (*Server, *testMetricsCollector) {
	t.Helper()
	tws := &testWindowStoreWriteErr{
		testWindowStore: testWindowStore{readData: nil},
	}
	eng := engine.NewEngine(tws)
	eng.Run()
	t.Cleanup(func() { eng.Shutdown() })
	collector := &testMetricsCollector{}
	srv := NewServer(":8080", eng, tws, true, collector)
	srv.SetupRoutes()
	return srv, collector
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
	srv := newTestServerWithEmptyRead(t)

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

func TestHandlePostMetrics_RedisUnavailable(t *testing.T) {
	srv := newTestServerWithPingErr(t)

	body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":50,"rps":100}`
	req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"error"`) {
		t.Fatalf("unexpected body: %s", w.Body.String())
	}
}

func TestHandlePostMetrics_RedisWriteError(t *testing.T) {
	srv, collector := newTestServerWithWriteErr(t)

	body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":50,"rps":100}`
	req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"error"`) {
		t.Fatalf("unexpected body: %s", w.Body.String())
	}
	if collector.accepted != 0 {
		t.Fatalf("expected accepted=0, got %d", collector.accepted)
	}
	if collector.anomaly != 0 {
		t.Fatalf("expected anomaly=0, got %d", collector.anomaly)
	}
}

func TestHandleAnalyze_RedisUnavailable(t *testing.T) {
	tws := &testWindowStore{
		returnErr: errors.New("redis unavailable"),
	}
	eng := engine.NewEngine(tws)
	eng.Run()
	t.Cleanup(func() { eng.Shutdown() })
	srv := NewServer(":8080", eng, tws, true, &testMetricsCollector{})
	srv.SetupRoutes()

	req := httptest.NewRequest(http.MethodGet, "/analyze", nil)
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", w.Code)
	}
}

func TestHandleAnalyze_CacheMiss(t *testing.T) {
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
	bodyStr := w.Body.String()
	for _, field := range []string{"prediction", "isAnomaly", "windowSize", "isWarmup"} {
		if !strings.Contains(bodyStr, `"`+field+`"`) {
			t.Fatalf("missing field %s in body: %s", field, bodyStr)
		}
	}
}

func TestHandleAnalyze_CacheHit(t *testing.T) {
	srv := newTestServer(t)

	for i := 0; i < 51; i++ {
		body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":50,"rps":100}`
		req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(body))
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, req)
	}

	req1 := httptest.NewRequest(http.MethodGet, "/analyze", nil)
	w1 := httptest.NewRecorder()
	srv.ServeHTTP(w1, req1)

	if w1.Code != http.StatusOK {
		t.Fatalf("expected 200 on first GET, got %d", w1.Code)
	}

	tws := srv.windowStore.(*testWindowStore)
	if !tws.setCacheCalled {
		t.Fatal("expected SetCache to be called on first GET")
	}
	if tws.setCacheKey != "analyze:result" {
		t.Fatalf("expected cache key 'analyze:result', got %s", tws.setCacheKey)
	}

	req2 := httptest.NewRequest(http.MethodGet, "/analyze", nil)
	w2 := httptest.NewRecorder()
	srv.ServeHTTP(w2, req2)

	if w2.Code != http.StatusOK {
		t.Fatalf("expected 200 on second GET, got %d", w2.Code)
	}
	if w1.Body.String() != w2.Body.String() {
		t.Fatalf("expected identical body on cache hit, got %s vs %s", w1.Body.String(), w2.Body.String())
	}
}

func TestHandleAnalyze_CacheDisabled(t *testing.T) {
	srv := newTestServerCacheDisabled(t)

	for i := 0; i < 51; i++ {
		body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":50,"rps":100}`
		req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(body))
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, req)
	}

	req1 := httptest.NewRequest(http.MethodGet, "/analyze", nil)
	w1 := httptest.NewRecorder()
	srv.ServeHTTP(w1, req1)

	if w1.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w1.Code)
	}

	req2 := httptest.NewRequest(http.MethodGet, "/analyze", nil)
	w2 := httptest.NewRecorder()
	srv.ServeHTTP(w2, req2)

	if w2.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w2.Code)
	}
	if w1.Body.String() != w2.Body.String() {
		t.Fatalf("expected identical body when cache disabled, got %s vs %s", w1.Body.String(), w2.Body.String())
	}
}

func TestHandleAnalyze_ErrorNotCached(t *testing.T) {
	tws := &testWindowStore{
		returnErr: errors.New("redis unavailable"),
	}
	eng := engine.NewEngine(tws)
	eng.Run()
	t.Cleanup(func() { eng.Shutdown() })
	srv := NewServer(":8080", eng, tws, true, &testMetricsCollector{})
	srv.SetupRoutes()

	req := httptest.NewRequest(http.MethodGet, "/analyze", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", w.Code)
	}
	if tws.setCacheCalled {
		t.Fatal("expected SetCache NOT to be called on 503 error")
	}
}

func TestHandleAnalyze_404NotCached(t *testing.T) {
	tws := &testWindowStore{
		readData: nil,
	}
	eng := engine.NewEngine(tws)
	eng.Run()
	t.Cleanup(func() { eng.Shutdown() })
	srv := NewServer(":8080", eng, tws, true, &testMetricsCollector{})
	srv.SetupRoutes()

	req := httptest.NewRequest(http.MethodGet, "/analyze", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w.Code)
	}
	if tws.setCacheCalled {
		t.Fatal("expected SetCache NOT to be called on 404")
	}
}

func TestHandleMetricsEndpoint(t *testing.T) {
	srv := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	ct := w.Header().Get("Content-Type")
	if !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("expected text/plain prometheus content type, got %s", ct)
	}
	if w.Body.Len() == 0 {
		t.Fatal("expected non-empty body for metrics endpoint")
	}
}

func TestMetricsAcceptedCounter(t *testing.T) {
	tws := &testWindowStore{readData: nil}
	collector := &testMetricsCollector{}
	eng := engine.NewEngine(tws)
	eng.Run()
	defer eng.Shutdown()
	srv := NewServer(":8080", eng, tws, true, collector)
	srv.SetupRoutes()

	for i := 0; i < 5; i++ {
		body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":50,"rps":100}`
		req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(body))
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, req)
	}

	if collector.accepted != 5 {
		t.Fatalf("expected accepted=5, got %d", collector.accepted)
	}
}

func TestMetricsAnomalyCounter(t *testing.T) {
	tws := &testWindowStore{readData: nil}
	collector := &testMetricsCollector{}
	eng := engine.NewEngine(tws)
	eng.Run()
	defer eng.Shutdown()
	srv := NewServer(":8080", eng, tws, true, collector)
	srv.SetupRoutes()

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

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if collector.accepted != 51 {
		t.Fatalf("expected accepted=51, got %d", collector.accepted)
	}
	if collector.anomaly != 1 {
		t.Fatalf("expected anomaly=1, got %d", collector.anomaly)
	}
}

func TestMetricsGETAnalyzeDoesNotIncreaseAnomaly(t *testing.T) {
	tws := &testWindowStore{readData: nil}
	collector := &testMetricsCollector{}
	eng := engine.NewEngine(tws)
	eng.Run()
	defer eng.Shutdown()
	srv := NewServer(":8080", eng, tws, true, collector)
	srv.SetupRoutes()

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

	anomalyAfterPost := collector.anomaly

	for i := 0; i < 10; i++ {
		req = httptest.NewRequest(http.MethodGet, "/analyze", nil)
		w = httptest.NewRecorder()
		srv.ServeHTTP(w, req)
	}

	if collector.anomaly != anomalyAfterPost {
		t.Fatalf("expected anomaly to not change after GET /analyze, got %d (was %d)", collector.anomaly, anomalyAfterPost)
	}
}

func TestMetricsInvalidPOSTDoesNotIncreaseAccepted(t *testing.T) {
	tws := &testWindowStore{readData: nil}
	collector := &testMetricsCollector{}
	eng := engine.NewEngine(tws)
	eng.Run()
	defer eng.Shutdown()
	srv := NewServer(":8080", eng, tws, true, collector)
	srv.SetupRoutes()

	body := `{"invalid":true}`
	req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(body))
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
	if collector.accepted != 0 {
		t.Fatalf("expected accepted=0 on invalid request, got %d", collector.accepted)
	}
}

func TestMetricsHistogramObserved(t *testing.T) {
	tws := &testWindowStore{readData: nil}
	collector := &testMetricsCollector{}
	eng := engine.NewEngine(tws)
	eng.Run()
	defer eng.Shutdown()
	srv := NewServer(":8080", eng, tws, true, collector)
	srv.SetupRoutes()

	body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":50,"rps":100}`
	req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(body))
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if !collector.durObs {
		t.Fatal("expected ObservePostDuration to be called")
	}
}
