package http

import (
	"fmt"
	"net/http"
	"time"

	"go-microservice-ai-optimization/internal/analysis"
	"go-microservice-ai-optimization/internal/engine"
	"go-microservice-ai-optimization/internal/redisclient"
)

type Server struct {
	Addr         string
	engine       *engine.Engine
	windowStore  redisclient.WindowStore
	mux          *http.ServeMux
	cacheEnabled bool
}

func NewServer(addr string, eng *engine.Engine, ws redisclient.WindowStore, cacheEnabled bool) *Server {
	return &Server{
		Addr:         addr,
		engine:       eng,
		windowStore:  ws,
		mux:          http.NewServeMux(),
		cacheEnabled: cacheEnabled,
	}
}

func (s *Server) SetupRoutes() {
	s.mux.HandleFunc("GET /healthz", s.HandleHealthz)
	s.mux.HandleFunc("POST /metrics", s.HandlePostMetrics)
	s.mux.HandleFunc("GET /analyze", s.HandleAnalyze)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) HandleHealthz(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

func (s *Server) HandlePostMetrics(w http.ResponseWriter, r *http.Request) {
	req, err := ParseMetricsRequest(r)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"` + err.Error() + `"}`))
		return
	}

	if err := s.windowStore.Ping(); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":"Redis unavailable"}`))
		return
	}

	resp := make(chan engine.Result, 1)
	s.engine.ProcessEvent(req.RPS, resp)
	result := <-resp

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"accepted":true,"anomaly":` + fmt.Sprintf("%t", result.IsAnomaly) + `}`))
}

func (s *Server) HandleAnalyze(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	if s.cacheEnabled {
		cached, err := s.windowStore.GetCache("analyze:result")
		if err == nil && cached != "" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(cached))
			return
		}
	}

	ws, err := s.windowStore.ReadWindow()
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":"Redis unavailable"}`))
		return
	}

	if len(ws) == 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"no data"}`))
		return
	}

	current := ws[0]
	history := ws[1:]

	pred, anom := analysis.Analyze(history, current)
	windowSize := len(history)
	isWarmup := windowSize < 50

	jsonBody := fmt.Sprintf(
		`{"prediction":%f,"isAnomaly":%t,"windowSize":%d,"isWarmup":%t}`,
		pred, anom, windowSize, isWarmup,
	)

	if s.cacheEnabled {
		_ = s.windowStore.SetCache("analyze:result", jsonBody, 1*time.Second)
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(jsonBody))
}
