package engine

import (
	"errors"
	"math"
	"sync"
	"testing"
	"time"
)

type testWindowStore struct {
	rps        float64
	current    float64
	history    []float64
	returnErr  error
	readResult []float64
}

func (tws *testWindowStore) UpdateAndRead(rps float64) (float64, []float64, error) {
	tws.rps = rps
	return tws.current, tws.history, tws.returnErr
}

func (tws *testWindowStore) ReadWindow() ([]float64, error) {
	return tws.readResult, nil
}

func (tws *testWindowStore) Close() error {
	return nil
}

func (tws *testWindowStore) Ping() error {
	return nil
}

func (tws *testWindowStore) GetCache(key string) (string, error) {
	return "", nil
}

func (tws *testWindowStore) SetCache(key, value string, ttl time.Duration) error {
	return nil
}

func newTestEngine(t *testing.T) *Engine {
	t.Helper()
	mws := &testWindowStore{
		current:   100.0,
		history:   nil,
		returnErr: nil,
	}
	e := NewEngine(mws)
	e.Run()
	t.Cleanup(func() { e.Shutdown() })
	return e
}

func TestEngine_EmptyWindow(t *testing.T) {
	mws := &testWindowStore{
		current:   0,
		history:   nil,
		returnErr: nil,
	}
	e := NewEngine(mws)
	result, ok := e.GetAnalyze()
	if ok {
		t.Fatal("expected ok=false for empty window")
	}
	if result.WindowSize != 0 {
		t.Fatalf("expected WindowSize=0, got %d", result.WindowSize)
	}
}

func TestEngine_SingleEvent(t *testing.T) {
	e := newTestEngine(t)

	resp := make(chan Result, 1)
	e.ProcessEvent(100.0, resp)
	result := <-resp

	if result.WindowSize != 0 {
		t.Fatalf("expected WindowSize=0, got %d", result.WindowSize)
	}
	if !result.IsWarmup {
		t.Fatal("expected IsWarmup=true for single event")
	}
	if result.Prediction != 0 {
		t.Fatalf("expected Prediction=0 (empty history), got %f", result.Prediction)
	}
	if result.IsAnomaly {
		t.Fatal("expected IsAnomaly=false for single event")
	}
}

func TestEngine_Warmup(t *testing.T) {
	e := newTestEngine(t)

	mws := e.windowStore.(*testWindowStore)
	mws.history = make([]float64, 30)
	for i := range mws.history {
		mws.history[i] = 100.0
	}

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
	e := newTestEngine(t)

	mws := e.windowStore.(*testWindowStore)
	mws.history = make([]float64, 50)
	for i := range mws.history {
		mws.history[i] = 100.0
	}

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
	e := newTestEngine(t)

	mws := e.windowStore.(*testWindowStore)
	mws.history = make([]float64, 50)
	for i := range mws.history {
		mws.history[i] = 100.0
	}
	mws.current = 350.0

	resp := make(chan Result, 1)
	e.ProcessEvent(350.0, resp)
	result := <-resp

	if !result.IsAnomaly {
		t.Fatal("expected IsAnomaly=true for outlier value 350.0")
	}
}

func TestEngine_NormalEvent(t *testing.T) {
	e := newTestEngine(t)

	mws := e.windowStore.(*testWindowStore)
	mws.history = make([]float64, 50)
	for i := range mws.history {
		mws.history[i] = 100.0 + 10*math.Sin(float64(i))
	}
	mws.current = 105.0

	resp := make(chan Result, 1)
	e.ProcessEvent(105.0, resp)
	result := <-resp

	if result.IsAnomaly {
		t.Fatal("expected IsAnomaly=false for normal value 105.0")
	}
}

func TestEngine_ParallelRequests(t *testing.T) {
	e := newTestEngine(t)

	mws := e.windowStore.(*testWindowStore)
	mws.history = make([]float64, 50)
	for i := range mws.history {
		mws.history[i] = 100.0
	}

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

func TestEngine_ErrorPropagation(t *testing.T) {
	mws := &testWindowStore{
		returnErr: errors.New("redis fail"),
	}
	e := NewEngine(mws)
	e.Run()
	defer e.Shutdown()

	resp := make(chan Result, 1)
	e.ProcessEvent(100.0, resp)
	result := <-resp

	if result.Err == nil {
		t.Fatal("expected Err to be set on error result")
	}
	if result.Prediction != 0 {
		t.Fatalf("expected Prediction=0, got %f", result.Prediction)
	}
	if result.IsAnomaly {
		t.Fatal("expected IsAnomaly=false on error")
	}
	if !result.IsWarmup {
		t.Fatal("expected IsWarmup=true on error")
	}
}

func TestEngine_Shutdown(t *testing.T) {
	e := newTestEngine(t)

	mws := e.windowStore.(*testWindowStore)
	for i := 0; i < 5; i++ {
		mws.history = make([]float64, i)
		mws.current = float64(i)

		resp := make(chan Result, 1)
		e.ProcessEvent(float64(i), resp)
		<-resp
	}
}
