//go:build redis

package redisclient

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"
)

const (
	testRedisAddr = "localhost:6379"
	testTimeout   = 2 * time.Second
	testTTL       = 1 * time.Second
)

func getTestRedisClient(t *testing.T, testName string) (*RedisClient, func()) {
	t.Helper()
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		addr = testRedisAddr
	}

	prefix := fmt.Sprintf("s20_%s_%d_", testName, os.Getpid())

	rc, err := NewRedisClient(addr, "", prefix+"window")
	if err != nil {
		t.Fatalf("Redis unavailable at %s: %v", addr, err)
	}

	return rc, func() {
		ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
		defer cancel()
		_ = cleanupPrefix(ctx, rc, prefix)
		_ = rc.Close()
	}
}

func cleanupPrefix(ctx context.Context, rc *RedisClient, prefix string) error {
	cursor := uint64(0)
	for {
		keys, nextCursor, err := rc.client.Scan(ctx, cursor, prefix+"*", 100).Result()
		if err != nil {
			return err
		}
		if len(keys) > 0 {
			if delErr := rc.client.Del(ctx, keys...).Err(); delErr != nil {
				return delErr
			}
		}
		cursor = nextCursor
		if cursor == 0 {
			break
		}
	}
	return nil
}

func TestIntegration_WindowUpdate(t *testing.T) {
	rc, cleanup := getTestRedisClient(t, "windowupdate")
	defer cleanup()

	current, history, err := rc.UpdateAndRead(100.0)
	if err != nil {
		t.Fatalf("first update failed: %v", err)
	}
	if current != 100.0 {
		t.Errorf("expected current=100, got %f", current)
	}
	if len(history) != 0 {
		t.Errorf("expected empty history, got %v", history)
	}

	current, history, err = rc.UpdateAndRead(200.0)
	if err != nil {
		t.Fatalf("second update failed: %v", err)
	}
	if current != 200.0 {
		t.Errorf("expected current=200, got %f", current)
	}
	if len(history) != 1 || history[0] != 100.0 {
		t.Errorf("expected history=[100], got %v", history)
	}
}

func TestIntegration_WindowLimit(t *testing.T) {
	rc, cleanup := getTestRedisClient(t, "windowlimit")
	defer cleanup()

	for i := 1; i <= 55; i++ {
		_, _, err := rc.UpdateAndRead(float64(i))
		if err != nil {
			t.Fatalf("update %d failed: %v", i, err)
		}
	}

	window, err := rc.ReadWindow()
	if err != nil {
		t.Fatalf("ReadWindow failed: %v", err)
	}
	if len(window) != 51 {
		t.Fatalf("expected window size 51, got %d", len(window))
	}
	if window[0] != 55.0 {
		t.Errorf("expected first element 55, got %f", window[0])
	}
	if window[1] != 54.0 {
		t.Errorf("expected second element 54, got %f", window[1])
	}
}

func TestIntegration_WindowMultiClient(t *testing.T) {
	rc, cleanup := getTestRedisClient(t, "windowmulticlient")
	defer cleanup()

	other, err := NewRedisClient(rc.client.Options().Addr, "", rc.key[len("window:"):])
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	var wg sync.WaitGroup
	numGoroutines := 10
	iterations := 6
	errs := make(chan error, numGoroutines*iterations)

	for g := 0; g < numGoroutines; g++ {
		wg.Add(1)
		go func(gID int) {
			defer wg.Done()
			base := float64(gID * 100)
			client := rc
			if gID%2 != 0 {
				client = other
			}
			for i := 0; i < iterations; i++ {
				_, _, err := client.UpdateAndRead(base + float64(gID)*10 + float64(i) + 1)
				if err != nil {
					errs <- err
				}
			}
		}(g)
	}

	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("concurrent update failed: %v", err)
	}

	window, err := rc.ReadWindow()
	if err != nil {
		t.Fatalf("ReadWindow failed: %v", err)
	}
	if len(window) != 51 {
		t.Fatalf("expected window size 51 after concurrent writes, got %d", len(window))
	}
	for i, v := range window {
		if v == 0 {
			t.Errorf("window[%d] is zero, expected non-zero value", i)
		}
	}
}

func TestIntegration_WriteError(t *testing.T) {
	rc, cleanup := getTestRedisClient(t, "writeerror")
	defer cleanup()
	ctx := context.Background()
	if err := rc.client.Set(ctx, rc.key, "not a list", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	_, _, err := rc.UpdateAndRead(100)
	if err == nil {
		t.Fatal("expected error writing to a non-list Redis key")
	}
}

func TestIntegration_CacheMiss(t *testing.T) {
	rc, cleanup := getTestRedisClient(t, "cachemiss")
	defer cleanup()

	testKey := fmt.Sprintf("s20_cachemiss_%d:noexist", os.Getpid())
	val, err := rc.GetCache(testKey)
	if err != nil {
		t.Fatalf("GetCache failed: %v", err)
	}
	if val != "" {
		t.Errorf("expected empty string for missing key, got %q", val)
	}
}

func TestIntegration_CacheHit(t *testing.T) {
	rc, cleanup := getTestRedisClient(t, "cachehit")
	defer cleanup()

	testKey := fmt.Sprintf("s20_cachehit_%d:hit", os.Getpid())
	err := rc.SetCache(testKey, "cached-value", 10*time.Second)
	if err != nil {
		t.Fatalf("SetCache failed: %v", err)
	}

	val, err := rc.GetCache(testKey)
	if err != nil {
		t.Fatalf("GetCache failed: %v", err)
	}
	if val != "cached-value" {
		t.Errorf("expected 'cached-value', got %q", val)
	}
}

func TestIntegration_CacheTTLExpiry(t *testing.T) {
	rc, cleanup := getTestRedisClient(t, "cacetttl")
	defer cleanup()

	testKey := fmt.Sprintf("s20_cacetttl_%d:ttl", os.Getpid())
	err := rc.SetCache(testKey, "expire-me", testTTL)
	if err != nil {
		t.Fatalf("SetCache failed: %v", err)
	}

	val, err := rc.GetCache(testKey)
	if err != nil {
		t.Fatalf("GetCache (before expiry) failed: %v", err)
	}
	if val != "expire-me" {
		t.Errorf("expected 'expire-me', got %q", val)
	}

	time.Sleep(2 * testTTL)

	val, err = rc.GetCache(testKey)
	if err != nil {
		t.Fatalf("GetCache (after expiry) failed: %v", err)
	}
	if val != "" {
		t.Errorf("expected empty string after TTL, got %q", val)
	}
}

func TestIntegration_CacheDisabled(t *testing.T) {
	rc, cleanup := getTestRedisClient(t, "cachedisabled")
	defer cleanup()

	testKey := fmt.Sprintf("s20_cachedisabled_%d:disabled", os.Getpid())

	err := rc.SetCache(testKey, "some-value", 10*time.Second)
	if err != nil {
		t.Fatalf("SetCache failed: %v", err)
	}

	val, err := rc.GetCache(testKey)
	if err != nil {
		t.Fatalf("GetCache failed: %v", err)
	}
	if val != "some-value" {
		t.Errorf("expected 'some-value', got %q", val)
	}

	_ = rc.client.Del(context.Background(), testKey).Err()
}

func TestIntegration_Ping(t *testing.T) {
	rc, cleanup := getTestRedisClient(t, "ping")
	defer cleanup()

	if err := rc.Ping(); err != nil {
		t.Fatalf("Ping failed: %v", err)
	}
}
