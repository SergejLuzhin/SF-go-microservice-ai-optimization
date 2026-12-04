package main

import (
	"context"
	"log"
	"net/http"
	_ "net/http/pprof"
	"os"
	"os/signal"
	"syscall"
	"time"

	enginepkg "go-microservice-ai-optimization/internal/engine"
	apphttp "go-microservice-ai-optimization/internal/http"
	"go-microservice-ai-optimization/internal/metrics"
	"go-microservice-ai-optimization/internal/redisclient"
)

func pprofHandler(inner http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.URL.Path) >= len("/debug/pprof/") && r.URL.Path[:len("/debug/pprof/")] == "/debug/pprof/" {
			http.DefaultServeMux.ServeHTTP(w, r)
			return
		}
		inner.ServeHTTP(w, r)
	})
}

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	redisAddr := os.Getenv("REDIS_ADDR")
	if redisAddr == "" {
		redisAddr = "localhost:6379"
	}
	redisPassword := os.Getenv("REDIS_PASSWORD")

	ws, err := redisclient.NewRedisClient(redisAddr, redisPassword, "metrics")
	if err != nil {
		log.Fatalf("Redis connection failed: %v", err)
	}
	defer ws.Close()

	eng := enginepkg.NewEngine(ws)
	eng.Run()
	defer eng.Shutdown()

	cacheEnabled := true
	if os.Getenv("CACHE_ENABLED") == "false" {
		cacheEnabled = false
	}

	collector := metrics.NewPrometheusCollector()

	srv := apphttp.NewServer(":"+port, eng, ws, cacheEnabled, collector)
	srv.SetupRoutes()

	server := &http.Server{
		Addr:         ":" + port,
		Handler:      pprofHandler(srv),
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	log.Printf("Starting HTTP server on %s with Prometheus metrics", server.Addr)

	go func() {
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Server failed: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("Shutting down server...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		log.Fatalf("Server forced to shutdown: %v", err)
	}
	log.Println("Server exited")
}
