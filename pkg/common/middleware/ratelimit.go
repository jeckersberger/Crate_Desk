package middleware

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/jeckersberger/EquipFlow/pkg/common/response"
)

// RateLimitConfig configures the Redis-based rate limiter.
type RateLimitConfig struct {
	// MaxRequests is the maximum number of requests allowed per window.
	MaxRequests int
	// Window is the duration of the rate limit window.
	Window time.Duration
	// Client is the Redis client used for storing counters.
	Client *redis.Client
	// FailClosed rejects requests when the counter cannot be checked. Enable for
	// endpoints that send recovery mail or otherwise require an enforced quota.
	FailClosed bool
	// Key names the caller; the default is the client network. An empty name
	// falls back to the default.
	Key func(*http.Request) string
	// Scope replaces the path in the counter. Use it when the path carries an
	// identifier, which would otherwise give every identifier its own quota.
	Scope string
}

// sharedFactor widens the quota of addresses that stand for many people, so
// that a single visitor behind a tunnel cannot lock everybody else out.
const sharedFactor = 10

// RateLimit returns a middleware that enforces rate limiting per caller + endpoint
// using an atomic Redis counter with a fixed window starting on the first request.
func RateLimit(cfg RateLimitConfig) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			caller, limit := cfg.caller(r)
			scope := cfg.Scope
			if scope == "" {
				scope = r.URL.Path
			}
			key := fmt.Sprintf("ratelimit:%s:%s", caller, scope)

			allowed, err := checkRateLimit(ctx, cfg.Client, key, limit, cfg.Window)
			if err != nil {
				if cfg.FailClosed {
					w.Header().Set("Retry-After", "30")
					response.Error(w, http.StatusServiceUnavailable, "RATE_LIMIT_UNAVAILABLE", "Der Dienst ist gerade nicht erreichbar. Bitte später erneut versuchen.")
					return
				}
				next.ServeHTTP(w, r)
				return
			}

			if !allowed {
				w.Header().Set("Retry-After", strconv.Itoa(int(cfg.Window.Seconds())))
				response.Error(w, http.StatusTooManyRequests, "RATE_LIMITED", "Zu viele Anfragen. Bitte später erneut versuchen.")
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

func checkRateLimit(ctx context.Context, client *redis.Client, key string, max int, window time.Duration) (bool, error) {
	if client == nil || max < 1 || window < time.Millisecond {
		return false, fmt.Errorf("invalid rate limiter configuration")
	}
	count, err := rateLimitCounter.Run(ctx, client, []string{key}, window.Milliseconds()).Int64()
	if err != nil {
		return false, err
	}

	return count <= int64(max), nil
}

var rateLimitCounter = redis.NewScript(`
local count = redis.call('INCR', KEYS[1])
if count == 1 then
    redis.call('PEXPIRE', KEYS[1], ARGV[1])
end
return count
`)

func (cfg RateLimitConfig) caller(r *http.Request) (name string, limit int) {
	if cfg.Key != nil {
		if name := cfg.Key(r); name != "" {
			return name, cfg.MaxRequests
		}
	}
	address := ClientIP(r)
	if SharedAddress(address) {
		return address, cfg.MaxRequests * sharedFactor
	}
	return ClientNetwork(address), cfg.MaxRequests
}

// UserKey counts per signed-in account instead of per address.
func UserKey(r *http.Request) string {
	if claims := GetClaims(r.Context()); claims != nil {
		return "user:" + claims.UserID.String()
	}
	return ""
}
