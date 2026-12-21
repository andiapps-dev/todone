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

// take reserves one try for key. It refuses, and says for how long, when the key has used its tries; otherwise it counts
// this try at once, before the slow password check, so many requests sent together cannot each find the count short.
// A try that turns out to be good is handed back with give.
func (t *throttle) take(key string) (bool, time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	list := t.recent(key)
	if len(list) >= t.limit {
		return true, list[len(list)-t.limit].Add(t.window).Sub(t.now())
	}
	t.add(key)
	return false, 0
}

// give returns the most recent try of a key: the one taken for a sign-in that was not a failure after all.
func (t *throttle) give(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if list := t.recent(key); len(list) > 0 {
		t.fails[key] = list[:len(list)-1]
		if len(t.fails[key]) == 0 {
			delete(t.fails, key)
		}
	}
}

// fail records a failed try.
func (t *throttle) fail(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.add(key)
}

// add records a try. Call with the lock held.
func (t *throttle) add(key string) {
	if _, ok := t.fails[key]; !ok && len(t.fails) >= t.max {
		// Full: forget everything that has aged out. If that frees nothing, the key with the fewest recent failures
		// makes way (the oldest of those), so a flood of one-off names cannot push out a name that is being attacked.
		var victim string
		var victimN int
		var victimAt time.Time
		for k := range t.fails {
			n := len(t.recent(k))
			if n == 0 {
				continue
			}
			if last := t.fails[k][n-1]; victim == "" || n < victimN || (n == victimN && last.Before(victimAt)) {
				victim, victimN, victimAt = k, n, last
			}
		}
		if len(t.fails) >= t.max && victim != "" {
			delete(t.fails, victim)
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
