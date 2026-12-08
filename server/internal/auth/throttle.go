package auth

import (
	"sync"
	"time"
)

// Throttle counts failed attempts per key, such as an email address, and
// blocks the key once it has failed max times within window, until the
// first of those failures is window old. It complements the per-IP rate
// limits: guessing one account's password from many addresses still stops.
//
// Counts live in memory, which suits a single server process; with several
// processes each would count separately.
type Throttle struct {
	mu        sync.Mutex
	max       int
	window    time.Duration
	now       func() time.Time
	fails     map[string]*failures
	lastSweep time.Time
}

type failures struct {
	count int
	first time.Time
}

// throttleKeys caps memory if someone sprays made-up keys; past it, new
// keys go untracked until old ones expire (the per-IP limits still apply).
const throttleKeys = 100_000

func NewThrottle(max int, window time.Duration) *Throttle {
	return &Throttle{max: max, window: window, now: time.Now, fails: map[string]*failures{}}
}

// Blocked reports whether key is blocked and, if so, for how much longer.
func (t *Throttle) Blocked(key string) (time.Duration, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	f := t.fails[key]
	if f == nil || f.count < t.max {
		return 0, false
	}
	left := f.first.Add(t.window).Sub(t.now())
	if left <= 0 {
		delete(t.fails, key)
		return 0, false
	}
	return left, true
}

// Fail records a failed attempt for key.
func (t *Throttle) Fail(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	if now.Sub(t.lastSweep) > t.window {
		t.sweep(now)
	}
	f := t.fails[key]
	if f != nil && now.Sub(f.first) >= t.window {
		f = nil // the old failures have expired
	}
	if f == nil {
		if len(t.fails) >= throttleKeys {
			return
		}
		f = &failures{first: now}
		t.fails[key] = f
	}
	f.count++
}

// Reset forgets key's failures, after a successful attempt.
func (t *Throttle) Reset(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.fails, key)
}

func (t *Throttle) sweep(now time.Time) {
	for k, f := range t.fails {
		if now.Sub(f.first) >= t.window {
			delete(t.fails, k)
		}
	}
	t.lastSweep = now
}
