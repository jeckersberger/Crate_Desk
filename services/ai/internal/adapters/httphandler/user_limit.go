package httphandler

import (
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
)

// aiRequestsPerMinute keeps one account from running up the bill of the AI provider.
const aiRequestsPerMinute = 20

// perUser limits requests per signed-in account and minute. The counters live
// in memory, which suffices for the single instance of this service.
func perUser(limit int) func(http.Handler) http.Handler {
	var mu sync.Mutex
	var started time.Time
	counts := map[uuid.UUID]int{}
	allow := func(user uuid.UUID) bool {
		mu.Lock()
		defer mu.Unlock()
		if time.Since(started) >= time.Minute {
			started = time.Now()
			clear(counts)
		}
		counts[user]++
		return counts[user] <= limit
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if claims := middleware.GetClaims(r.Context()); claims != nil && !allow(claims.UserID) {
				w.Header().Set("Retry-After", "60")
				response.Error(w, http.StatusTooManyRequests, "RATE_LIMITED", "Zu viele KI-Anfragen. Bitte eine Minute warten.")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
