package reminders

import (
	"sync"
	"time"
)

const (
	// A pass runs every 15 seconds; none succeeding for this long means reminders are not going out.
	passStaleAfter = 5 * time.Minute
	// Sends failing, with none succeeding, for this long is an outage rather than a blip...
	pushFailingAfter = 5 * time.Minute
	// ...unless nothing has failed for this long either: retries are at most 15 minutes apart, so by then there is
	// nothing left failing.
	pushQuietAfter = 30 * time.Minute
)

// Health records how the scheduler is doing, for the readiness check. A nil *Health records nothing.
type Health struct {
	mu           sync.Mutex
	lastPass     time.Time // last pass without an error (or when watching began)
	failingSince time.Time // first failed send since the last successful one
	lastFailure  time.Time
}

// NewHealth starts watching at now, which gives the first pass time to run.
func NewHealth(now time.Time) *Health { return &Health{lastPass: now} }

func (h *Health) pass(now time.Time, err error) {
	if h == nil || err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.lastPass = now
}

func (h *Health) send(now time.Time, delivered, transient bool) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	switch {
	case delivered:
		h.failingSince = time.Time{}
	case transient:
		if h.failingSince.IsZero() || now.Sub(h.lastFailure) >= pushQuietAfter {
			h.failingSince = now
		}
		h.lastFailure = now
	}
}

// Problems names what is wrong at now: "reminders" (the passes are failing or have stopped) and "push" (nothing
// can be sent). Empty when all is well.
func (h *Health) Problems(now time.Time) []string {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	if now.Sub(h.lastPass) >= passStaleAfter {
		out = append(out, "reminders")
	}
	if !h.failingSince.IsZero() && now.Sub(h.failingSince) >= pushFailingAfter && now.Sub(h.lastFailure) < pushQuietAfter {
		out = append(out, "push")
	}
	return out
}
