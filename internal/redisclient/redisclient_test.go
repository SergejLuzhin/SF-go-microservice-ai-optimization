package redisclient

import (
	"errors"
	"testing"
	"time"
)

type mockWindowStore struct {
	updateCurrent float64
	updateHistory []float64
	updateErr     error
	readResult    []float64
	readErr       error
	closeErr      error
}

func (m *mockWindowStore) UpdateAndRead(rps float64) (float64, []float64, error) {
	return m.updateCurrent, m.updateHistory, m.updateErr
}

func (m *mockWindowStore) ReadWindow() ([]float64, error) {
	if m.readResult == nil {
		return []float64{}, m.readErr
	}
	return m.readResult, m.readErr
}

func (m *mockWindowStore) Close() error {
	return m.closeErr
}

func (m *mockWindowStore) Ping() error {
	return nil
}

func (m *mockWindowStore) GetCache(key string) (string, error) {
	return "", nil
}

func (m *mockWindowStore) SetCache(key, value string, ttl time.Duration) error {
	return nil
}

func TestMock_UpdateAndRead(t *testing.T) {
	m := &mockWindowStore{
		updateCurrent: 100.0,
		updateHistory: []float64{99.0, 98.0},
	}
	current, history, err := m.UpdateAndRead(100.0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if current != 100.0 {
		t.Fatalf("expected current=100.0, got %f", current)
	}
	if len(history) != 2 {
		t.Fatalf("expected history length=2, got %d", len(history))
	}
	if history[0] != 99.0 || history[1] != 98.0 {
		t.Fatalf("expected history=[99, 98], got %v", history)
	}
}

func TestMock_UpdateAndRead_Error(t *testing.T) {
	wantErr := errors.New("redis fail")
	m := &mockWindowStore{
		updateErr: wantErr,
	}
	current, history, err := m.UpdateAndRead(100.0)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if err != wantErr {
		t.Fatalf("expected error=%v, got %v", wantErr, err)
	}
	if current != 0 {
		t.Fatalf("expected current=0, got %f", current)
	}
	if history != nil {
		t.Fatalf("expected history=nil, got %v", history)
	}
}

func TestMock_ReadWindow(t *testing.T) {
	want := []float64{100.0, 99.0, 98.0}
	m := &mockWindowStore{
		readResult: want,
	}
	result, err := m.ReadWindow()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 3 {
		t.Fatalf("expected length=3, got %d", len(result))
	}
	if result[0] != 100.0 || result[1] != 99.0 || result[2] != 98.0 {
		t.Fatalf("expected %v, got %v", want, result)
	}
}

func TestMock_ReadWindow_Empty(t *testing.T) {
	m := &mockWindowStore{
		readResult: nil,
	}
	result, err := m.ReadWindow()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result == nil {
		t.Fatal("expected non-nil empty slice, got nil")
	}
	if len(result) != 0 {
		t.Fatalf("expected empty slice, got length %d", len(result))
	}
}
