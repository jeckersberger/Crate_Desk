package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

func TestRateLimitUnavailable(t *testing.T) {
	client := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", MaxRetries: -1, DialTimeout: 50 * time.Millisecond})
	t.Cleanup(func() { _ = client.Close() })
	for _, tc := range []struct {
		name   string
		closed bool
		status int
	}{{"recovery fails closed", true, 503}, {"existing routes remain fail open", false, 204}} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true; w.WriteHeader(204) })
			h := RateLimit(RateLimitConfig{Client: client, Window: time.Minute, MaxRequests: 3, FailClosed: tc.closed})(next)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("POST", "/auth/forgot-password", nil))
			if w.Code != tc.status || called == tc.closed {
				t.Fatalf("status=%d downstream=%v", w.Code, called)
			}
			if tc.closed && w.Header().Get("Retry-After") == "" {
				t.Fatal("missing retry guidance")
			}
		})
	}
}

func TestRateLimitCaller(t *testing.T) {
	cfg := RateLimitConfig{MaxRequests: 10}
	public := httptest.NewRequest("POST", "/auth/login", nil)
	public.RemoteAddr = "172.18.0.2:4000"
	public.Header.Set("X-Forwarded-For", "203.0.113.7")
	if name, limit := cfg.caller(public); name != "203.0.113.7" || limit != 10 {
		t.Fatalf("own quota expected, got %s %d", name, limit)
	}
	tunnel := httptest.NewRequest("POST", "/auth/login", nil)
	tunnel.RemoteAddr = "172.18.0.2:4000"
	if name, limit := cfg.caller(tunnel); name != "172.18.0.2" || limit != 100 {
		t.Fatalf("shared quota expected, got %s %d", name, limit)
	}
	cfg.Key = func(*http.Request) string { return "user:1" }
	if name, limit := cfg.caller(public); name != "user:1" || limit != 10 {
		t.Fatalf("account quota expected, got %s %d", name, limit)
	}
}

func TestRateLimitAtomicWindowIntegration(t *testing.T) {
	url := os.Getenv("TEST_REDIS_URL")
	if url == "" {
		t.Skip("set TEST_REDIS_URL to an isolated Redis fixture")
	}
	opts, err := redis.ParseURL(url)
	if err != nil {
		t.Fatal(err)
	}
	client := redis.NewClient(opts)
	t.Cleanup(func() { _ = client.Close() })
	ctx := context.Background()
	key := "ratelimit-test:" + uuid.NewString()
	t.Cleanup(func() { client.Del(ctx, key) })
	var allowed atomic.Int32
	var failed atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := checkRateLimit(ctx, client, key, 7, time.Minute)
			if err != nil {
				failed.Add(1)
			} else if ok {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()
	if allowed.Load() != 7 || failed.Load() != 0 {
		t.Fatalf("allowed=%d errors=%d", allowed.Load(), failed.Load())
	}
	// Existing counters keep their deadline, including when the client is blocked.
	if err := client.PExpire(ctx, key, time.Second).Err(); err != nil {
		t.Fatal(err)
	}
	if ok, err := checkRateLimit(ctx, client, key, 7, time.Minute); err != nil || ok {
		t.Fatalf("quota bypass: %v %v", ok, err)
	}
	if ttl := client.PTTL(ctx, key).Val(); ttl <= 0 || ttl > time.Second {
		t.Fatalf("request extended the quota window: %v", ttl)
	}
}
