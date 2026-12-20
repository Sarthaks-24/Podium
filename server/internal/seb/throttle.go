// File throttle.go holds the in-memory login throttle for the SEB login (V300-60).

package seb

import (
	"container/list"
	"sync"
	"time"
)

// LoginThrottle slows repeated wrong logins per account and caps how many
// password checks run at once. It keeps no database state: a restart clears
// the delays, which only ever favours a student locked out by a typo. Wrong
// passwords raise a delay and never a lock. The delay map holds at most
// LoginDelayMapMax accounts and evicts the oldest.
type LoginThrottle struct {
	// Now is the clock; tests replace it.
	Now func() time.Time

	mu      sync.Mutex
	entries map[string]*list.Element
	order   *list.List // front is the oldest entry
	sem     chan struct{}
}

type throttleEntry struct {
	key   string
	fails int
	last  time.Time
	until time.Time
}

// NewLoginThrottle returns a throttle with the default limits.
func NewLoginThrottle() *LoginThrottle {
	return &LoginThrottle{
		entries: map[string]*list.Element{},
		order:   list.New(),
		sem:     make(chan struct{}, MaxConcurrentPasswordChecks),
	}
}

func (t *LoginThrottle) now() time.Time {
	if t.Now != nil {
		return t.Now()
	}
	return time.Now()
}

// Acquire reserves one password check slot. It returns false when the
// concurrent cap is reached; the caller answers 429 with Retry-After. A true
// answer must be followed by Release.
func (t *LoginThrottle) Acquire() bool {
	select {
	case t.sem <- struct{}{}:
		return true
	default:
		return false
	}
}

// Release frees a slot taken by Acquire.
func (t *LoginThrottle) Release() { <-t.sem }

// Wait returns how long key must wait before its next attempt, or zero. An
// entry idle for LoginDelayReset is dropped.
func (t *LoginThrottle) Wait(key string) time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	el, ok := t.entries[key]
	if !ok {
		return 0
	}
	e := el.Value.(*throttleEntry)
	now := t.now()
	if now.Sub(e.last) >= LoginDelayReset {
		t.drop(el)
		return 0
	}
	if now.Before(e.until) {
		return e.until.Sub(now)
	}
	return 0
}

// Fail records a wrong login for key and returns the delay that now applies
// before its next attempt (0, 0, 2, 5, 10, then 30 seconds).
func (t *LoginThrottle) Fail(key string) time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.failLocked(key)
}

// Reserve checks and records in one step, so parallel attempts for one
// account cannot all pass the wait check before any failure is counted. When
// key must wait it returns that wait and records nothing. Otherwise it counts
// the attempt as a failure and returns the delay now in force; the caller
// calls Success if the password turns out right, or Refund if the check never
// ran.
func (t *LoginThrottle) Reserve(key string) (wait, delay time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if el, ok := t.entries[key]; ok {
		e := el.Value.(*throttleEntry)
		now := t.now()
		if now.Sub(e.last) >= LoginDelayReset {
			t.drop(el)
		} else if now.Before(e.until) {
			return e.until.Sub(now), 0
		}
	}
	return 0, t.failLocked(key)
}

// Refund takes back one failure counted by Reserve when the password was not
// checked (busy or an internal error).
func (t *LoginThrottle) Refund(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	el, ok := t.entries[key]
	if !ok {
		return
	}
	e := el.Value.(*throttleEntry)
	if e.fails--; e.fails <= 0 {
		t.drop(el)
		return
	}
	e.until = e.last
}

func (t *LoginThrottle) failLocked(key string) time.Duration {
	now := t.now()
	var e *throttleEntry
	if el, ok := t.entries[key]; ok {
		e = el.Value.(*throttleEntry)
		if now.Sub(e.last) >= LoginDelayReset {
			e.fails = 0
		}
		t.order.MoveToBack(el)
	} else {
		e = &throttleEntry{key: key}
		t.entries[key] = t.order.PushBack(e)
		for t.order.Len() > LoginDelayMapMax {
			t.drop(t.order.Front())
		}
	}
	e.fails++
	e.last = now
	d := LoginDelays[min(e.fails-1, len(LoginDelays)-1)]
	e.until = now.Add(d)
	return d
}

// Success clears the delay for key.
func (t *LoginThrottle) Success(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if el, ok := t.entries[key]; ok {
		t.drop(el)
	}
}

// Len is the number of accounts held, for tests.
func (t *LoginThrottle) Len() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.entries)
}

func (t *LoginThrottle) drop(el *list.Element) {
	delete(t.entries, el.Value.(*throttleEntry).key)
	t.order.Remove(el)
}
