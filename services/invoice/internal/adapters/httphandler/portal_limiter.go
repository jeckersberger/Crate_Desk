package httphandler

import (
	"sync"
	"time"

	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
)

const (
	limitWindow  = 10 * time.Minute
	limitTracked = 10_000
)

// attemptLimiter zählt Fehlversuche je Absender in festen Zeitfenstern.
type attemptLimiter struct {
	mu      sync.Mutex
	max     int
	now     func() time.Time
	entries map[string]*attempts
}

type attempts struct {
	count int
	until time.Time
}

func newAttemptLimiter(max int) *attemptLimiter {
	return &attemptLimiter{max: max, now: time.Now, entries: map[string]*attempts{}}
}

func (l *attemptLimiter) blocked(client string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	limit := l.max
	// Eine interne Adresse steht für alle Besucher hinter demselben Tunnel. Das
	// höhere Kontingent verhindert, dass ein Einzelner alle Kunden aussperrt.
	if middleware.SharedAddress(client) {
		limit *= 10
	}
	entry := l.entries[client]
	return entry != nil && l.now().Before(entry.until) && entry.count >= limit
}

func (l *attemptLimiter) add(client string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if len(l.entries) >= limitTracked {
		for key, entry := range l.entries {
			if !now.Before(entry.until) {
				delete(l.entries, key)
			}
		}
		if len(l.entries) >= limitTracked {
			client = "overflow" // Speicher bleibt begrenzt, neue Absender teilen sich ein Kontingent
		}
	}
	entry := l.entries[client]
	if entry == nil || !now.Before(entry.until) {
		entry = &attempts{until: now.Add(limitWindow)}
		l.entries[client] = entry
	}
	entry.count++
}
