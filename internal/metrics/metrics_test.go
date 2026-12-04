package metrics

import (
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	promtestutil "github.com/prometheus/client_golang/prometheus/testutil"
)

func TestPrometheusCollector_IncAccepted(t *testing.T) {
	reg := prometheus.NewRegistry()
	collector := NewPrometheusCollectorWithRegistry(reg)
	collector.IncAccepted()

	val := promtestutil.ToFloat64(collector.accepted)
	if val != 1 {
		t.Errorf("expected accepted=1, got %f", val)
	}
}

func TestPrometheusCollector_IncAnomaly(t *testing.T) {
	reg := prometheus.NewRegistry()
	collector := NewPrometheusCollectorWithRegistry(reg)
	collector.IncAnomaly()

	val := promtestutil.ToFloat64(collector.anomalies)
	if val != 1 {
		t.Errorf("expected anomalies=1, got %f", val)
	}
}

func TestPrometheusCollector_ObservePostDuration(t *testing.T) {
	reg := prometheus.NewRegistry()
	collector := NewPrometheusCollectorWithRegistry(reg)

	start := time.Now()
	time.Sleep(5 * time.Millisecond)
	collector.ObservePostDuration(time.Since(start))

	samples, err := reg.Gather()
	if err != nil {
		t.Fatalf("failed to gather metrics: %v", err)
	}

	found := false
	for _, mf := range samples {
		name := mf.GetName()
		if name == "go_service_post_duration_seconds" {
			found = true
			if len(mf.GetMetric()) == 0 {
				t.Fatal("expected at least one histogram metric")
			}
			h := mf.GetMetric()[0].GetHistogram()
			if h == nil {
				t.Fatal("expected histogram metric type")
			}
			if h.GetSampleCount() < 1 {
				t.Errorf("expected postDuration sample count >= 1, got %d", h.GetSampleCount())
			}
		}
	}

	if !found {
		t.Error("expected go_service_post_duration_seconds metric to exist")
	}
}

func TestPrometheusCollector_MultipleCalls(t *testing.T) {
	reg := prometheus.NewRegistry()
	collector := NewPrometheusCollectorWithRegistry(reg)

	for i := 0; i < 5; i++ {
		collector.IncAccepted()
	}

	val := promtestutil.ToFloat64(collector.accepted)
	if val != 5 {
		t.Errorf("expected accepted=5 after 5 calls, got %f", val)
	}
}

func TestPrometheusCollector_AllMetrics(t *testing.T) {
	reg := prometheus.NewRegistry()
	collector := NewPrometheusCollectorWithRegistry(reg)

	collector.IncAccepted()
	collector.IncAccepted()
	collector.IncAnomaly()
	collector.ObservePostDuration(10 * time.Millisecond)

	acceptedVal := promtestutil.ToFloat64(collector.accepted)
	anomalyVal := promtestutil.ToFloat64(collector.anomalies)

	if acceptedVal != 2 {
		t.Errorf("expected accepted=2, got %f", acceptedVal)
	}
	if anomalyVal != 1 {
		t.Errorf("expected anomalies=1, got %f", anomalyVal)
	}
}
