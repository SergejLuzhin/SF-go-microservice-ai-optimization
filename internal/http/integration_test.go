//go:build redis

package http

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"go-microservice-ai-optimization/internal/engine"
	"go-microservice-ai-optimization/internal/metrics"

	"github.com/prometheus/client_golang/prometheus"
	"go-microservice-ai-optimization/internal/redisclient"
)

func getTestRedisAddr() string {
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		addr = "localhost:6379"
	}
	return addr
}

func newTestHTTPServerWithRedis(t *testing.T, windowPrefix string, cacheEnabled bool) (*httptest.Server, *redisclient.RedisClient) {
	t.Helper()
	addr := getTestRedisAddr()

	rc, err := redisclient.NewRedisClient(addr, "", windowPrefix)
	if err != nil {
		t.Fatalf("Redis unavailable at %s: %v", addr, err)
	}

	eng := engine.NewEngine(rc)
	eng.Run()

	registry := prometheus.NewRegistry()
	collector := metrics.NewPrometheusCollectorWithRegistry(registry)

	server := NewServer("localhost:0", eng, rc, cacheEnabled, collector)
	server.SetupRoutes()

	ts := httptest.NewServer(server)

	t.Cleanup(func() {
		ts.Close()
		eng.Shutdown()
		_ = rc.Close()
	})

	return ts, rc
}

func TestIntegration_HTTP_AnalyzeWithCache(t *testing.T) {
	prefix := fmt.Sprintf("s20_httpcachewith_%d_", os.Getpid())
	ts, rc := newTestHTTPServerWithRedis(t, prefix+"window", true)
	defer ts.Close()

	for i := 0; i < 5; i++ {
		body := fmt.Sprintf(`{"timestamp":"%s","cpu":50,"rps":%d}`, time.Now().Format(time.RFC3339), 100+i)
		resp, err := http.Post(ts.URL+"/metrics", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatalf("POST %d failed: %v", i, err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("POST %d status: %d", i, resp.StatusCode)
		}
	}

	if err := rc.SetCache("analyze:result", "", time.Second); err != nil {
		t.Fatal(err)
	}
	checkAnalyze := func(label string, size, prediction float64) {
		resp, err := http.Get(ts.URL + "/analyze")
		if err != nil {
			t.Fatalf("%s GET /analyze failed: %v", label, err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("%s GET /analyze status: %d", label, resp.StatusCode)
		}
		var body map[string]interface{}
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatalf("%s decode failed: %v", label, err)
		}
		if body["windowSize"] != size || body["prediction"] != prediction {
			t.Fatalf("%s: unexpected response: %v", label, body)
		}
	}

	checkAnalyze("first", 4, 101.5)
	if _, _, err := rc.UpdateAndRead(999.0); err != nil {
		t.Fatal(err)
	}
	checkAnalyze("second (cached)", 4, 101.5)
	time.Sleep(1200 * time.Millisecond)

	checkAnalyze("third (stale cache expired)", 5, 102)
}

func TestIntegration_HTTP_AnalyzeCacheDisabled(t *testing.T) {
	prefix := fmt.Sprintf("s20_httpcachedisabled_%d_", os.Getpid())
	ts, rc := newTestHTTPServerWithRedis(t, prefix+"window", false)
	defer ts.Close()

	for i := 0; i < 5; i++ {
		body := fmt.Sprintf(`{"timestamp":"%s","cpu":50,"rps":%d}`, time.Now().Format(time.RFC3339), 200+i)
		resp, err := http.Post(ts.URL+"/metrics", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatalf("POST %d failed: %v", i, err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("POST %d status: %d", i, resp.StatusCode)
		}
	}

	checkAnalyze := func(label string, size, prediction float64) {
		resp, err := http.Get(ts.URL + "/analyze")
		if err != nil {
			t.Fatalf("%s GET /analyze failed: %v", label, err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("%s GET /analyze status: %d", label, resp.StatusCode)
		}
		var body map[string]interface{}
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatalf("%s decode failed: %v", label, err)
		}
		if body["windowSize"] != size || body["prediction"] != prediction {
			t.Fatalf("%s: unexpected response: %v", label, body)
		}
	}

	checkAnalyze("first", 4, 201.5)

	if _, _, err := rc.UpdateAndRead(888.0); err != nil {
		t.Fatal(err)
	}

	checkAnalyze("second (fresh, no cache)", 5, 202)
}
