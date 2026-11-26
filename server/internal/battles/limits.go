package battles

import (
	"sync"
	"time"
)

// Room limits per student and hour.
const (
	createPerHour = 10
	joinPerHour   = 30
	limitWindow   = time.Hour
)

// joinLimiter counts joins per student over the last hour in memory. A
// restart clears it; the join limit only has to stop scripts.
type joinLimiter struct {
	mu   sync.Mutex
	hits map[int64][]time.Time
}

// allow records a join and reports whether the student is within the limit.
func (l *joinLimiter) allow(user int64, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.hits == nil {
		l.hits = map[int64][]time.Time{}
	}
	keep := l.hits[user][:0]
	for _, t := range l.hits[user] {
		if now.Sub(t) < limitWindow {
			keep = append(keep, t)
		}
	}
	if len(keep) >= joinPerHour {
		l.hits[user] = keep
		return false
	}
	l.hits[user] = append(keep, now)
	return true
}
