package http

import (
	"net/http"
	"strings"
	"testing"
)

func TestParseMetricsRequest_Valid(t *testing.T) {
	body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":50.0,"rps":100.0}`
	req, err := ParseMetricsRequest(&http.Request{Body: nopReadCloser{strings.NewReader(body)}})
	if err != nil {
		t.Fatalf("expected nil error, got: %v", err)
	}
	if req.CPU != 50.0 || req.RPS != 100.0 || req.Timestamp != "2026-01-15T10:30:00Z" {
		t.Fatalf("unexpected request fields: %+v", req)
	}
}

func TestParseMetricsRequest_ZeroRPS(t *testing.T) {
	body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":50.0,"rps":0}`
	req, err := ParseMetricsRequest(&http.Request{Body: nopReadCloser{strings.NewReader(body)}})
	if err != nil {
		t.Fatalf("expected nil error, got: %v", err)
	}
	if req.RPS != 0 {
		t.Fatalf("expected RPS 0, got %f", req.RPS)
	}
}

func TestParseMetricsRequest_ZeroCPU(t *testing.T) {
	body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":0,"rps":100}`
	req, err := ParseMetricsRequest(&http.Request{Body: nopReadCloser{strings.NewReader(body)}})
	if err != nil {
		t.Fatalf("expected nil error, got: %v", err)
	}
	if req.CPU != 0 {
		t.Fatalf("expected CPU 0, got %f", req.CPU)
	}
}

func TestParseMetricsRequest_CPUMax(t *testing.T) {
	body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":100,"rps":100}`
	req, err := ParseMetricsRequest(&http.Request{Body: nopReadCloser{strings.NewReader(body)}})
	if err != nil {
		t.Fatalf("expected nil error, got: %v", err)
	}
	if req.CPU != 100 {
		t.Fatalf("expected CPU 100, got %f", req.CPU)
	}
}

func TestParseMetricsRequest_EmptyBody(t *testing.T) {
	_, err := ParseMetricsRequest(&http.Request{Body: nopReadCloser{strings.NewReader("")}})
	if err == nil {
		t.Fatal("expected error for empty body")
	}
	if !strings.Contains(err.Error(), "invalid JSON") {
		t.Fatalf("expected 'invalid JSON' error, got: %v", err)
	}
}

func TestParseMetricsRequest_BadJSON(t *testing.T) {
	_, err := ParseMetricsRequest(&http.Request{Body: nopReadCloser{strings.NewReader(`{"not valid json`)}})
	if err == nil {
		t.Fatal("expected error for bad JSON")
	}
	if !strings.Contains(err.Error(), "invalid JSON") {
		t.Fatalf("expected 'invalid JSON' error, got: %v", err)
	}
}

func TestParseMetricsRequest_MissingCPU(t *testing.T) {
	body := `{"timestamp":"2026-01-15T10:30:00Z","rps":100}`
	_, err := ParseMetricsRequest(&http.Request{Body: nopReadCloser{strings.NewReader(body)}})
	if err == nil {
		t.Fatal("expected error for missing CPU")
	}
	if !strings.Contains(err.Error(), "missing field") {
		t.Fatalf("expected 'missing field' error, got: %v", err)
	}
}

func TestParseMetricsRequest_CPUOutOfRange(t *testing.T) {
	body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":101,"rps":100}`
	_, err := ParseMetricsRequest(&http.Request{Body: nopReadCloser{strings.NewReader(body)}})
	if err == nil {
		t.Fatal("expected error for CPU > 100")
	}
	if !strings.Contains(err.Error(), "cpu out of range") {
		t.Fatalf("expected 'cpu out of range' error, got: %v", err)
	}
}

func TestParseMetricsRequest_CPUNegative(t *testing.T) {
	body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":-1,"rps":100}`
	_, err := ParseMetricsRequest(&http.Request{Body: nopReadCloser{strings.NewReader(body)}})
	if err == nil {
		t.Fatal("expected error for negative CPU")
	}
	if !strings.Contains(err.Error(), "cpu out of range") {
		t.Fatalf("expected 'cpu out of range' error, got: %v", err)
	}
}

func TestParseMetricsRequest_NegativeRPS(t *testing.T) {
	body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":50,"rps":-1}`
	_, err := ParseMetricsRequest(&http.Request{Body: nopReadCloser{strings.NewReader(body)}})
	if err == nil {
		t.Fatal("expected error for negative RPS")
	}
	if !strings.Contains(err.Error(), "rps must be non-negative") {
		t.Fatalf("expected 'rps must be non-negative' error, got: %v", err)
	}
}

func TestParseMetricsRequest_InvalidTimestamp(t *testing.T) {
	body := `{"timestamp":"yesterday","cpu":50,"rps":100}`
	_, err := ParseMetricsRequest(&http.Request{Body: nopReadCloser{strings.NewReader(body)}})
	if err == nil {
		t.Fatal("expected error for invalid timestamp")
	}
	if !strings.Contains(err.Error(), "invalid timestamp") {
		t.Fatalf("expected 'invalid timestamp' error, got: %v", err)
	}
}

func TestParseMetricsRequest_UnknownField(t *testing.T) {
	body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":50,"rps":100,"extra":1}`
	_, err := ParseMetricsRequest(&http.Request{Body: nopReadCloser{strings.NewReader(body)}})
	if err == nil {
		t.Fatal("expected error for unknown field")
	}
	if !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("expected 'unknown field' error, got: %v", err)
	}
}

func TestParseMetricsRequest_RFC3339Nano(t *testing.T) {
	body := `{"timestamp":"2026-01-15T10:30:00.123456789Z","cpu":50,"rps":100}`
	req, err := ParseMetricsRequest(&http.Request{Body: nopReadCloser{strings.NewReader(body)}})
	if err != nil {
		t.Fatalf("expected nil error for RFC3339Nano, got: %v", err)
	}
	if req.Timestamp != "2026-01-15T10:30:00.123456789Z" {
		t.Fatalf("unexpected timestamp: %s", req.Timestamp)
	}
}

type nopReadCloser struct {
	*strings.Reader
}

func (n nopReadCloser) Close() error { return nil }
