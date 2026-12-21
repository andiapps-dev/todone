package auth

import (
	"sync"
	"time"
)

// throttle slows down password guessing. It counts failed sign-ins per key (a username, and separately an address)
// and, after too many inside the window, refuses further tries for that key until the window has passed. It lives in
// memory: a restart forgets it, which costs an attacker nothing they did not already have, and keeps it out of the
// database. The table is bounded, so it cannot be used to fill the server's memory.
type throttle struct {
	mu     sync.Mutex
	limit  int
	window time.Duration
	max    int
	now    func() time.Time
	fails  map[string][]time.Time
}

func newThrottle(limit int, window time.Duration) *throttle {
	return &throttle{limit: limit, window: window, max: 10000, now: time.Now, fails: map[string][]time.Time{}}
}

// recent drops the failures that have aged out and returns the rest. Call with the lock held.
func (t *throttle) recent(key string) []time.Time {
	cut := t.now().Add(-t.window)
	list := t.fails[key]
	i := 0
	for i < len(list) && !list[i].After(cut) {
		i++
	}
	list = list[i:]
	if len(list) == 0 {
		delete(t.fails, key)
		return nil
	}
	t.fails[key] = list
	return list
}

// blocked says whether this key has used up its tries, and how long until it may try again.
func (t *throttle) blocked(key string) (bool, time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	list := t.recent(key)
	if len(list) < t.limit {
		return false, 0
	}
	return true, list[len(list)-t.limit].Add(t.window).Sub(t.now())
}

// fail records a failed try.
func (t *throttle) fail(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, ok := t.fails[key]; !ok && len(t.fails) >= t.max {
		// Full: forget everything that has aged out, and if that frees nothing, the oldest key makes way.
		var oldest string
		var oldestAt time.Time
		for k := range t.fails {
			if len(t.recent(k)) == 0 {
				continue
			}
			if last := t.fails[k][len(t.fails[k])-1]; oldest == "" || last.Before(oldestAt) {
				oldest, oldestAt = k, last
			}
		}
		if len(t.fails) >= t.max && oldest != "" {
			delete(t.fails, oldest)
		}
	}
	t.fails[key] = append(t.recent(key), t.now())
}

// clear forgets a key's failures, after a good sign-in.
func (t *throttle) clear(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.fails, key)
}
