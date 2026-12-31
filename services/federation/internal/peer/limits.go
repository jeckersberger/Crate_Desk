package peer

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
)

// bell wakes everybody who waits for a key. It only shortens waiting: the
// database is the truth, because another process may hold the other end.
type bell struct {
	mu      sync.Mutex
	waiting map[uuid.UUID]chan struct{}
}

func newBell() *bell { return &bell{waiting: map[uuid.UUID]chan struct{}{}} }

func (b *bell) wait(key uuid.UUID) <-chan struct{} {
	b.mu.Lock()
	defer b.mu.Unlock()
	channel, ok := b.waiting[key]
	if !ok {
		channel = make(chan struct{})
		b.waiting[key] = channel
	}
	return channel
}

func (b *bell) ring(key uuid.UUID) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if channel, ok := b.waiting[key]; ok {
		close(channel)
		delete(b.waiting, key)
	}
}

// newest lets the latest poll of a partner replace an older one whose
// connection may be dead, so a partner never holds more than one.
type newest struct {
	mu      sync.Mutex
	current map[uuid.UUID]*context.CancelFunc
}

func newNewest() *newest { return &newest{current: map[uuid.UUID]*context.CancelFunc{}} }

func (n *newest) begin(ctx context.Context, key uuid.UUID) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	n.mu.Lock()
	defer n.mu.Unlock()
	if previous := n.current[key]; previous != nil {
		(*previous)()
	}
	n.current[key] = &cancel
	return ctx, func() {
		cancel()
		n.mu.Lock()
		defer n.mu.Unlock()
		if n.current[key] == &cancel {
			delete(n.current, key)
		}
	}
}

// slots limits how many requests of one partner are processed at the same time.
type slots struct {
	mu   sync.Mutex
	size int
	used map[uuid.UUID]chan struct{}
}

func newSlots(size int) *slots { return &slots{size: size, used: map[uuid.UUID]chan struct{}{}} }

func (s *slots) acquire(ctx context.Context, key uuid.UUID) (release func(), ok bool) {
	s.mu.Lock()
	channel := s.used[key]
	if channel == nil {
		channel = make(chan struct{}, s.size)
		s.used[key] = channel // one entry per connected partner, that stays small
	}
	s.mu.Unlock()
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	select {
	case channel <- struct{}{}:
		return func() { <-channel }, true
	case <-timer.C:
	case <-ctx.Done():
	}
	return nil, false
}

// window counts events per key in fixed time windows.
type window struct {
	mu      sync.Mutex
	limit   int
	length  time.Duration
	entries map[string]*counter
}

type counter struct {
	count int
	until time.Time
}

const windowKeys = 10_000

func newWindow(limit int, length time.Duration) *window {
	return &window{limit: limit, length: length, entries: map[string]*counter{}}
}

func (w *window) allow(key string, factor int, now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	entry := w.entries[key]
	if entry == nil || !now.Before(entry.until) {
		if len(w.entries) >= windowKeys {
			for old, candidate := range w.entries {
				if !now.Before(candidate.until) {
					delete(w.entries, old)
				}
			}
		}
		if len(w.entries) >= windowKeys {
			key = "overflow" // memory stays bounded, further callers share one quota
			if entry = w.entries[key]; entry == nil || !now.Before(entry.until) {
				entry = nil
			}
		} else {
			entry = nil
		}
		if entry == nil {
			entry = &counter{until: now.Add(w.length)}
			w.entries[key] = entry
		}
	}
	entry.count++
	return entry.count <= w.limit*factor
}
