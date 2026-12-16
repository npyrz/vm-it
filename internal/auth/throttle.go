package auth

import (
	"sync"
	"time"
)

// Throttle slows down guessing. Each address gets a few free tries, then has to
// wait longer after every miss. A second, shared budget catches guessing that is
// spread over many addresses.
type Throttle struct {
	mu     sync.Mutex
	now    func() time.Time
	byAddr map[string]*misses
	all    misses
}

type misses struct {
	count int
	until time.Time
	last  time.Time
}

const (
	freeTries    = 5
	freeTriesAll = 50
	maxWait      = 15 * time.Minute
	forgetAfter  = time.Hour
)

func NewThrottle() *Throttle {
	return &Throttle{now: time.Now, byAddr: map[string]*misses{}}
}

// Wait returns how long addr must hold off before trying again.
func (t *Throttle) Wait(addr string) time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	wait := t.all.until.Sub(now)
	if m := t.byAddr[addr]; m != nil {
		wait = max(wait, m.until.Sub(now))
	}
	return max(wait, 0)
}

func (t *Throttle) Miss(addr string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	for a, m := range t.byAddr {
		if now.Sub(m.last) > forgetAfter {
			delete(t.byAddr, a)
		}
	}
	m := t.byAddr[addr]
	if m == nil {
		m = &misses{}
		t.byAddr[addr] = m
	}
	m.miss(now, freeTries)
	if now.Sub(t.all.last) > forgetAfter {
		t.all = misses{}
	}
	t.all.miss(now, freeTriesAll)
}

func (t *Throttle) Hit(addr string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.byAddr, addr)
}

func (m *misses) miss(now time.Time, free int) {
	m.count++
	m.last = now
	if over := m.count - free; over >= 0 {
		wait := maxWait
		if over < 10 {
			wait = min(time.Second<<over, maxWait)
		}
		m.until = now.Add(wait)
	}
}
