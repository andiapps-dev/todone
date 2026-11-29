package reminders

import (
	"errors"
	"slices"
	"testing"
	"time"
)

func TestHealthNamesWhatIsWrong(t *testing.T) {
	t0 := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	min := func(n int) time.Time { return t0.Add(time.Duration(n) * time.Minute) }
	check := func(h *Health, at time.Time, want ...string) {
		t.Helper()
		if got := h.Problems(at); !slices.Equal(got, want) {
			t.Errorf("at %s: %v, want %v", at.Sub(t0), got, want)
		}
	}
	h := NewHealth(t0)
	check(h, min(4))
	check(h, min(5), "reminders") // no pass ever succeeded
	h.pass(min(6), errors.New("broken"))
	check(h, min(6), "reminders")
	h.pass(min(7), nil)
	check(h, min(7))

	h = NewHealth(t0)
	fail := func(at int) { h.pass(min(at), nil); h.send(min(at), false, true) }
	fail(0)
	h.pass(min(4), nil)
	check(h, min(4)) // a blip
	fail(5)
	check(h, min(5), "push")
	h.send(min(6), true, false)
	check(h, min(6)) // something got through

	fail(10)
	h.pass(min(40), nil)
	check(h, min(40)) // nothing has failed for half an hour
	fail(41)
	check(h, min(41)) // a new outage, timed from its start
	h.send(min(46), false, false)
	fail(46)
	check(h, min(46), "push")

	var none *Health
	none.pass(t0, nil)
	none.send(t0, false, true)
	check(none, min(60))
}

func TestTheSchedulerReportsItsHealth(t *testing.T) {
	w, _ := failingWorld(t)
	start := w.now
	w.sched.Health = NewHealth(start)
	w.run(10 * time.Minute)
	if got := w.sched.Health.Problems(w.now); !slices.Equal(got, []string{"push"}) {
		t.Fatalf("during an outage: %v", got)
	}
	delete(w.snd.errFor, flaky)
	w.run(16 * time.Minute)
	if got := w.sched.Health.Problems(w.now); len(got) != 0 {
		t.Fatalf("after it ended: %v", got)
	}
}
