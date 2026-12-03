package engine

import (
	"go-microservice-ai-optimization/internal/analysis"
	"sync"
)

type Result struct {
	Prediction float64
	IsAnomaly  bool
	WindowSize int
	IsWarmup   bool
}

type Engine struct {
	mu            sync.Mutex
	eventsCh      chan event
	window        []float64
	currentResult Result
	hasData       bool
	wg            sync.WaitGroup
}

type event struct {
	rps  float64
	resp chan<- Result
}

func NewEngine() *Engine {
	return &Engine{
		eventsCh:      make(chan event, 1),
		window:        make([]float64, 0, 50),
		currentResult: Result{},
		hasData:       false,
	}
}

func (e *Engine) Run() {
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		for ev := range e.eventsCh {
			e.window = append(e.window, ev.rps)
			if len(e.window) > 50 {
				e.window = e.window[len(e.window)-50:]
			}

			pred, anom := analysis.Analyze(e.window, ev.rps)

			result := Result{
				Prediction: pred,
				IsAnomaly:  anom,
				WindowSize: len(e.window),
				IsWarmup:   len(e.window) < 50,
			}

			e.mu.Lock()
			e.currentResult = result
			e.hasData = true
			e.mu.Unlock()

			ev.resp <- result
		}
	}()
}

func (e *Engine) ProcessEvent(rps float64, resp chan<- Result) {
	e.eventsCh <- event{rps: rps, resp: resp}
}

func (e *Engine) GetAnalyze() (Result, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.currentResult, e.hasData
}

func (e *Engine) Shutdown() {
	close(e.eventsCh)
	e.wg.Wait()
}
