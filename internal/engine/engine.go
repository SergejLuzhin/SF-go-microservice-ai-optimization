package engine

import (
	"go-microservice-ai-optimization/internal/analysis"
	"go-microservice-ai-optimization/internal/redisclient"
	"sync"
)

type Result struct {
	Prediction float64
	IsAnomaly  bool
	WindowSize int
	IsWarmup   bool
	Err        error
}

type Engine struct {
	mu            sync.Mutex
	eventsCh      chan event
	windowStore   redisclient.WindowStore
	currentResult Result
	hasData       bool
	wg            sync.WaitGroup
}

type event struct {
	rps  float64
	resp chan<- Result
}

func NewEngine(ws redisclient.WindowStore) *Engine {
	return &Engine{
		eventsCh:      make(chan event, 1),
		windowStore:   ws,
		currentResult: Result{},
		hasData:       false,
	}
}

func (e *Engine) Run() {
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		for ev := range e.eventsCh {
			current, history, err := e.windowStore.UpdateAndRead(ev.rps)
			if err != nil {
				result := Result{
					Prediction: 0,
					IsAnomaly:  false,
					WindowSize: 0,
					IsWarmup:   true,
					Err:        err,
				}
				e.mu.Lock()
				e.currentResult = result
				e.hasData = false
				e.mu.Unlock()
				ev.resp <- result
				continue
			}

			pred, anom := analysis.Analyze(history, current)

			result := Result{
				Prediction: pred,
				IsAnomaly:  anom,
				WindowSize: len(history),
				IsWarmup:   len(history) < 50,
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
