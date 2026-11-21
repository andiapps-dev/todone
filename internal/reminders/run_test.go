package reminders

import (
	"context"
	"testing"
	"time"
)

// The loop itself: it polls on a timer, delivers what is due, survives a failed pass, and stops when told.
func TestRunDeliversOnItsOwnAndStopsWhenAsked(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.listWithTask(w.sam, "Buy milk", w.now.Add(-time.Minute))
	w.sched.Interval = 5 * time.Millisecond

	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { w.sched.Run(runCtx); close(done) }()

	deadline := time.Now().Add(5 * time.Second)
	for w.snd.n() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if w.snd.n() != 1 {
		t.Fatalf("the loop sent %d notifications, want exactly 1", w.snd.n())
	}
	// Several more passes must not send it again.
	time.Sleep(60 * time.Millisecond)
	if w.snd.n() != 1 {
		t.Fatalf("the loop re-sent a delivered reminder (%d sends)", w.snd.n())
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop after its context ended")
	}
}

func TestRunKeepsGoingAfterAFailedPassAndUsesADefaultInterval(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.listWithTask(w.sam, "Buy milk", w.now.Add(-time.Minute))
	w.sched.Interval = 5 * time.Millisecond

	// Break the reminders query for a while, as an outage would.
	if _, err := rawDB.Exec(`ALTER TABLE reminder_state RENAME TO reminder_state_off`); err != nil {
		t.Fatal(err)
	}
	restored := false
	restore := func() {
		if !restored {
			rawDB.Exec(`ALTER TABLE reminder_state_off RENAME TO reminder_state`)
			restored = true
		}
	}
	defer restore()

	if _, err := w.sched.RunOnce(ctx); err == nil {
		t.Fatal("a pass with the database broken reported no error")
	}

	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { w.sched.Run(runCtx); close(done) }()
	time.Sleep(40 * time.Millisecond) // several failing passes; the loop must not exit or panic
	select {
	case <-done:
		t.Fatal("Run gave up after a failed pass")
	default:
	}
	restore() // the database is back: the next pass delivers the late reminder
	deadline := time.Now().Add(5 * time.Second)
	for w.snd.n() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
	if w.snd.n() != 1 {
		t.Fatalf("after the outage the late reminder was sent %d times, want once", w.snd.n())
	}

	// With no interval configured the loop still runs (15s default); it only has to start and stop cleanly.
	d := &Scheduler{Store: st, Sender: w.snd}
	c2, cancel2 := context.WithCancel(ctx)
	fin := make(chan struct{})
	go func() { d.Run(c2); close(fin) }()
	cancel2()
	select {
	case <-fin:
	case <-time.After(5 * time.Second):
		t.Fatal("a scheduler with the default interval did not stop")
	}
	if d.now().IsZero() {
		t.Fatal("the real clock returned the zero time")
	}
}

func TestSnoozeButtonLabel(t *testing.T) {
	for _, c := range []struct {
		personal, server int
		want             string
	}{
		{0, 0, "Snooze 10m"}, // nothing set anywhere: the built-in default
		{0, 15, "Snooze 15m"},
		{30, 15, "Snooze 30m"}, // a person's own choice wins
		{60, 10, "Snooze 1h"},
		{120, 10, "Snooze 2h"},
		{0, 60, "Snooze 1h"},
	} {
		s := &Scheduler{SnoozeMinutes: c.server}
		if got := s.snoozeLabel(c.personal); got != c.want {
			t.Errorf("personal=%d server=%d: %q, want %q", c.personal, c.server, got, c.want)
		}
	}
}
