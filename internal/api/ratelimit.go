package api

import (
	"net/http"
	"strconv"
	"sync"
	"time"

	"todone-web-api/internal/auth"
)

// How much one signed-in person (or their connection code) may send. Far above anything people and their devices
// do: it is there so a runaway client or someone with a stolen password cannot hammer the database without end.
// Counted per person and not per address, because behind the proxies a whole household can look like one address.
const (
	writeBurst      = 300
	writesPerSecond = 5
)

type bucket struct {
	left float64
	at   time.Time
}

type limiter struct {
	mu      sync.Mutex
	burst   float64
	rate    float64 // per second
	now     func() time.Time
	buckets map[string]*bucket // one per person, so bounded by the number of accounts
}

func newLimiter(burst int, rate float64) *limiter {
	return &limiter{burst: float64(burst), rate: rate, now: time.Now, buckets: map[string]*bucket{}}
}

// take uses one request from key's allowance, or says how long until there is one.
func (l *limiter) take(key string) (ok bool, wait time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	b := l.buckets[key]
	if b == nil {
		b = &bucket{left: l.burst, at: now}
		l.buckets[key] = b
	}
	b.left = min(l.burst, b.left+now.Sub(b.at).Seconds()*l.rate)
	b.at = now
	if b.left < 1 {
		return false, time.Duration((1 - b.left) / l.rate * float64(time.Second))
	}
	b.left--
	return true, 0
}

// limit counts a request that does something against the person's allowance. It goes behind sign-in.
func (s *Server) limit(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if ok, wait := s.writes.take(auth.User(r.Context()).ID); !ok {
				w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
				writeErr(w, http.StatusTooManyRequests, "too many requests at once; try again shortly")
				return
			}
		}
		next(w, r)
	})
}
