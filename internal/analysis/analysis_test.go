package analysis

import (
	"math"
	"testing"
)

func TestAnalyze_EmptyHistory(t *testing.T) {
	pred, anom := Analyze(nil, 50)
	if pred != 0 {
		t.Fatalf("expected prediction 0, got %f", pred)
	}
	if anom {
		t.Fatal("expected isAnomaly false for empty history")
	}
}

func TestAnalyze_SingleValue(t *testing.T) {
	pred, anom := Analyze([]float64{50}, 50)
	if pred != 50 {
		t.Fatalf("expected prediction 50, got %f", pred)
	}
	if anom {
		t.Fatal("expected isAnomaly false when current equals mean and sigma=0")
	}
}

func TestAnalyze_SingleValueDeviation(t *testing.T) {
	pred, anom := Analyze([]float64{50}, 60)
	if pred != 50 {
		t.Fatalf("expected prediction 50, got %f", pred)
	}
	if !anom {
		t.Fatal("expected isAnomaly true when current differs from mean and sigma=0")
	}
}

func TestAnalyze_Window50Values(t *testing.T) {
	history := make([]float64, 50)
	for i := range history {
		history[i] = 100
	}
	pred, anom := Analyze(history, 100)
	if pred != 100 {
		t.Fatalf("expected prediction 100, got %f", pred)
	}
	if anom {
		t.Fatal("expected isAnomaly false when current equals mean with full window")
	}
}

func TestAnalyze_Window50ValuesExceed(t *testing.T) {
	history := make([]float64, 50)
	for i := range history {
		history[i] = 100
	}
	pred, anom := Analyze(history, 300)
	if pred != 100 {
		t.Fatalf("expected prediction 100, got %f", pred)
	}
	if !anom {
		t.Fatal("expected isAnomaly true when current deviates from mean with full window and sigma=0")
	}
}

func TestAnalyze_WindowExceeds50(t *testing.T) {
	history := make([]float64, 51)
	for i := range history {
		history[i] = 50
	}
	pred, anom := Analyze(history, 50)
	if pred != 50 {
		t.Fatalf("expected prediction 50, got %f", pred)
	}
	if anom {
		t.Fatal("expected isAnomaly false when current equals mean after trimming")
	}
}

func TestAnalyze_NormalVariationBelowThreshold(t *testing.T) {
	history := make([]float64, 50)
	avg := 100.0
	for i := range history {
		history[i] = avg + 10*math.Sin(float64(i))
	}
	actualAvg := mean(history)
	actualSd := stddev(history, actualAvg)

	pred, anom := Analyze(history, actualAvg+10)
	if math.Abs(pred-actualAvg) > 1e-9 {
		t.Fatalf("expected prediction near %f, got %f", actualAvg, pred)
	}
	if anom {
		t.Fatalf("expected isAnomaly false for deviation 10 with sigma=%f", actualSd)
	}
	_ = actualSd
}

func TestAnalyze_AnomalyAboveThreshold(t *testing.T) {
	history := make([]float64, 50)
	avg := 100.0
	for i := range history {
		history[i] = avg + 10*math.Sin(float64(i))
	}
	actualAvg := mean(history)

	pred, anom := Analyze(history, actualAvg+25)
	if math.Abs(pred-actualAvg) > 1e-9 {
		t.Fatalf("expected prediction near %f, got %f", actualAvg, pred)
	}
	if !anom {
		t.Fatal("expected isAnomaly true for deviation exceeding 2*sigma")
	}
}

func TestAnalyze_AnomalyBelowThreshold(t *testing.T) {
	history := make([]float64, 50)
	avg := 100.0
	for i := range history {
		history[i] = avg + 10*math.Sin(float64(i))
	}
	actualAvg := mean(history)

	pred, anom := Analyze(history, actualAvg-25)
	if math.Abs(pred-actualAvg) > 1e-9 {
		t.Fatalf("expected prediction near %f, got %f", actualAvg, pred)
	}
	if !anom {
		t.Fatal("expected isAnomaly true for negative deviation exceeding 2*sigma")
	}
}

func TestAnalyze_ZeroRPSHistory(t *testing.T) {
	history := make([]float64, 50)
	pred, anom := Analyze(history, 0)
	if pred != 0 {
		t.Fatalf("expected prediction 0, got %f", pred)
	}
	if anom {
		t.Fatal("expected isAnomaly false when both history and current are zero")
	}
}

func TestAnalyze_ZeroRPSDeviation(t *testing.T) {
	history := make([]float64, 50)
	pred, anom := Analyze(history, 1)
	if pred != 0 {
		t.Fatalf("expected prediction 0, got %f", pred)
	}
	if !anom {
		t.Fatal("expected isAnomaly true when current deviates from all-zero history")
	}
}
