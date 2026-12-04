package http

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

type MetricsRequest struct {
	Timestamp string  `json:"timestamp"`
	CPU       float64 `json:"cpu"`
	RPS       float64 `json:"rps"`
}

func ParseMetricsRequest(r *http.Request) (*MetricsRequest, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 4*1024))
	if err != nil {
		return nil, fmt.Errorf("read body: %w", err)
	}
	if len(body) == 0 {
		return nil, errors.New("invalid JSON")
	}

	var rawMap map[string]interface{}
	if err := json.Unmarshal(body, &rawMap); err != nil {
		return nil, errors.New("invalid JSON")
	}
	for key := range rawMap {
		switch key {
		case "timestamp", "cpu", "rps":
		default:
			return nil, fmt.Errorf("unknown field: %s", key)
		}
	}

	var req MetricsRequest
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		return nil, errors.New("invalid JSON")
	}

	if rawMap["timestamp"] == nil {
		return nil, errors.New("missing field: timestamp")
	}
	if rawMap["cpu"] == nil {
		return nil, errors.New("missing field: cpu")
	}
	if rawMap["rps"] == nil {
		return nil, errors.New("missing field: rps")
	}

	if req.Timestamp == "" {
		return nil, errors.New("missing field: timestamp")
	}
	if _, err := time.Parse(time.RFC3339, req.Timestamp); err != nil {
		return nil, errors.New("invalid timestamp")
	}

	if req.CPU < 0 || req.CPU > 100 {
		return nil, errors.New("cpu out of range [0, 100]")
	}

	if req.RPS < 0 {
		return nil, errors.New("rps must be non-negative")
	}

	return &req, nil
}
