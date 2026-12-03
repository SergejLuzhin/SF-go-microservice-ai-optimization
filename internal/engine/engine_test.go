package engine

import (
	"math"
	"sync"
	"testing"
)

func TestEngine_EmptyWindow(t *testing.T) {
	e := NewEngine()
	result, ok := e.GetAnalyze()
	if ok {
		t.Fatal("expected ok=false for empty window")
	}
	if result.WindowSize != 0 {
		t.Fatalf("expected WindowSize=0, got %d", result.WindowSize)
	}
	e.Shutdown()
}

func TestEngine_SingleEvent(t *testing.T) {
	e := NewEngine()
	e.Run()
	defer e.Shutdown()

	resp := make(chan Result, 1)
	e.ProcessEvent(100.0, resp)
	result := <-resp

	if result.WindowSize != 1 {
		t.Fatalf("expected WindowSize=1, got %d", result.WindowSize)
	}
	if !result.IsWarmup {
		t.Fatal("expected IsWarmup=true for single event")
	}
	if result.Prediction != 100.0 {
		t.Fatalf("expected Prediction=100.0, got %f", result.Prediction)
	}
	if result.IsAnomaly {
		t.Fatal("expected IsAnomaly=false for single event")
	}
}

func TestEngine_Warmup(t *testing.T) {
	e := NewEngine()
	e.Run()
	defer e.Shutdown()

	for i := 0; i < 30; i++ {
		resp := make(chan Result, 1)
		e.ProcessEvent(100.0, resp)
		<-resp
	}

	result, ok := e.GetAnalyze()
	if !ok {
		t.Fatal("expected ok=true after events")
	}
	if result.WindowSize != 30 {
		t.Fatalf("expected WindowSize=30, got %d", result.WindowSize)
	}
	if !result.IsWarmup {
		t.Fatal("expected IsWarmup=true for 30 events")
	}
}

func TestEngine_PostWarmup(t *testing.T) {
	e := NewEngine()
	e.Run()
	defer e.Shutdown()

	for i := 0; i < 51; i++ {
		resp := make(chan Result, 1)
		e.ProcessEvent(100.0, resp)
		<-resp
	}

	result, ok := e.GetAnalyze()
	if !ok {
		t.Fatal("expected ok=true")
	}
	if result.WindowSize != 50 {
		t.Fatalf("expected WindowSize=50 after trimming, got %d", result.WindowSize)
	}
	if result.IsWarmup {
		t.Fatal("expected IsWarmup=false after 51 events")
	}
}

func TestEngine_AnomalyDetection(t *testing.T) {
	e := NewEngine()
	e.Run()
	defer e.Shutdown()

	for i := 0; i < 50; i++ {
		resp := make(chan Result, 1)
		e.ProcessEvent(100.0, resp)
		<-resp
	}

	resp := make(chan Result, 1)
	e.ProcessEvent(350.0, resp)
	result := <-resp

	if !result.IsAnomaly {
		t.Fatal("expected IsAnomaly=true for outlier value 350.0")
	}
}

func TestEngine_NormalEvent(t *testing.T) {
	e := NewEngine()
	e.Run()
	defer e.Shutdown()

	for i := 0; i < 50; i++ {
		rps := 100.0 + 10*math.Sin(float64(i))
		resp := make(chan Result, 1)
		e.ProcessEvent(rps, resp)
		<-resp
	}

	resp := make(chan Result, 1)
	e.ProcessEvent(105.0, resp)
	result := <-resp

	if result.IsAnomaly {
		t.Fatal("expected IsAnomaly=false for normal value 105.0")
	}
}

func TestEngine_ParallelRequests(t *testing.T) {
	e := NewEngine()
	e.Run()
	defer e.Shutdown()

	var wg sync.WaitGroup
	results := make([]Result, 20)
	for i := range results {
		results[i] = Result{}
	}

	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			resp := make(chan Result, 1)
			e.ProcessEvent(float64(100+idx), resp)
			results[idx] = <-resp
		}(i)
	}
	wg.Wait()

	result, ok := e.GetAnalyze()
	if !ok {
		t.Fatal("expected ok=true after parallel events")
	}
	if result.WindowSize < 20 {
		t.Fatalf("expected WindowSize >= 20, got %d", result.WindowSize)
	}
}

func TestEngine_Shutdown(t *testing.T) {
	e := NewEngine()
	e.Run()

	for i := 0; i < 5; i++ {
		resp := make(chan Result, 1)
		e.ProcessEvent(float64(i), resp)
		<-resp
	}

	e.Shutdown()
}
