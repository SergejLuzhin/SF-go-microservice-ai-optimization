package analysis

import (
	"math"
	"testing"
)

func TestSyntheticAccuracy(t *testing.T) {
	values, anomalies := GenerateSyntheticSeries(42, 200)
	accuracy, _ := Evaluate(values, anomalies, 50)
	if accuracy <= 0.70 {
		t.Fatalf("expected accuracy > 0.70, got %f", accuracy)
	}
	_ = values
	_ = anomalies
}

func TestSyntheticFalsePositiveRate(t *testing.T) {
	values, anomalies := GenerateSyntheticSeries(42, 200)
	_, fpr := Evaluate(values, anomalies, 50)
	if fpr >= 0.10 {
		t.Fatalf("expected falsePositiveRate < 0.10, got %f", fpr)
	}
	_ = values
	_ = anomalies
}

func TestSyntheticAnomalyDetection(t *testing.T) {
	values, anomalies := GenerateSyntheticSeries(42, 200)

	anomalySet := make(map[int]struct{}, len(anomalies))
	for _, idx := range anomalies {
		anomalySet[idx] = struct{}{}
	}

	for _, idx := range anomalies {
		if idx <= 50 {
			continue
		}
		_, isAnomaly := Analyze(values[:idx], values[idx])
		if !isAnomaly {
			t.Fatalf("expected anomaly detection at index %d (value %f)", idx, values[idx])
		}
	}
}

func TestSyntheticDeterministic(t *testing.T) {
	v1, a1 := GenerateSyntheticSeries(42, 200)
	v2, a2 := GenerateSyntheticSeries(42, 200)

	if len(v1) != len(v2) {
		t.Fatalf("different lengths: %d vs %d", len(v1), len(v2))
	}
	for i := range v1 {
		if v1[i] != v2[i] {
			t.Fatalf("mismatch at index %d: %f vs %f", i, v1[i], v2[i])
		}
	}

	if len(a1) != len(a2) {
		t.Fatalf("different anomaly counts: %d vs %d", len(a1), len(a2))
	}
	for i := range a1 {
		if a1[i] != a2[i] {
			t.Fatalf("anomaly mismatch at %d: %d vs %d", i, a1[i], a2[i])
		}
	}
}

func TestEvaluate_ZeroRPSAfterWarmup(t *testing.T) {
	values := make([]float64, 60)
	for i := range values {
		values[i] = 0
	}
	accuracy, fpr := Evaluate(values, nil, 50)
	if math.IsNaN(accuracy) {
		t.Fatal("expected accuracy not NaN")
	}
	if math.IsNaN(fpr) {
		t.Fatal("expected falsePositiveRate not NaN")
	}
	if accuracy != 1.0 {
		t.Fatalf("expected accuracy 1.0 for all-zero series, got %f", accuracy)
	}
	if fpr != 0.0 {
		t.Fatalf("expected falsePositiveRate 0.0 for all-zero series, got %f", fpr)
	}
}
