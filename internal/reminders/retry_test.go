package reminders

import (
	"errors"
	"testing"
	"time"

	"todone-web-api/internal/merge"
)

const flaky = "https://push.example/flaky"

// run makes a pass every 15 seconds for d, as the running scheduler does.
func (w *world) run(d time.Duration) int { return w.every(15*time.Second, d) }

// every makes a pass each step for d: long stretches use a bigger step to keep the tests quick.
func (w *world) every(step, d time.Duration) (sent int) {
	for end := w.now.Add(d); w.now.Before(end); w.now = w.now.Add(step) {
		sent += w.pass()
	}
	return sent
}

func failingWorld(t *testing.T) (*world, scene) {
	w := newWorld(t)
	w.subscribe(w.sam, flaky)
	w.snd.errFor[flaky] = errors.New("network down")
	return w, w.listWithTask(w.sam, "x", w.now.Add(-time.Minute))
}

func TestAReminderSurvivesAnOutageOfSeveralHours(t *testing.T) {
	w, _ := failingWorld(t)
	w.every(5*time.Minute, 6*time.Hour)
	delete(w.snd.errFor, flaky)
	if n := w.run(16 * time.Minute); n != 1 {
		t.Fatalf("after the outage sent %d, want exactly 1", n)
	}
}

func TestRetriesSlowDownRatherThanHammering(t *testing.T) {
	w, _ := failingWorld(t)
	w.run(time.Hour)
	// 0s, 15s, 45s, 1m45s, 3m45s, 8m45s, 18m45s, then every 15 minutes.
	if n := w.snd.n(); n != 9 {
		t.Fatalf("%d attempts in the first hour, want 9", n)
	}
}

func TestARefusedServerKeyUsesNothingUp(t *testing.T) {
	for _, status := range []int{401, 403} {
		w := newWorld(t)
		w.subscribe(w.sam, flaky)
		w.snd.status[flaky] = status
		w.listWithTask(w.sam, "x", w.now.Add(-time.Minute))
		w.every(5*time.Minute, time.Hour)
		delete(w.snd.status, flaky)
		if n := w.run(16 * time.Minute); n != 1 {
			t.Fatalf("after a %d was fixed, sent %d, want 1", status, n)
		}
	}
}

func TestAFailingReminderIsDroppedOnceTooOld(t *testing.T) {
	w, _ := failingWorld(t)
	w.now = w.now.Add(staleAfter - time.Hour)
	w.every(15*time.Minute, 2*time.Hour)
	tried := w.snd.n()
	w.every(15*time.Minute, time.Hour)
	if w.snd.n() != tried {
		t.Fatal("still trying a reminder more than a week old")
	}
}

func TestARepeatingReminderMovesOnAfterADayOfFailures(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, flaky)
	w.snd.errFor[flaky] = errors.New("network down")
	first := w.now.Add(-time.Minute)
	sc := w.listWithTask(w.sam, "x", first)
	w.push(w.sam, w.change(merge.TypeReminder, sc.rem, "repeat", "daily", "tz", "UTC"))
	at := func() (v string) {
		if err := rawDB.QueryRow(`SELECT fields->'remind_at'->>'value' FROM entities WHERE id=$1`, sc.rem).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	w.every(30*time.Minute, 23*time.Hour)
	if at() != first.UTC().Format(time.RFC3339) {
		t.Fatalf("moved on before a day had passed: %s", at())
	}
	w.every(15*time.Minute, 2*time.Hour)
	if at() == first.UTC().Format(time.RFC3339) {
		t.Fatal("stuck on the same day's occurrence")
	}
}

func TestChangingTheTimeDuringARetryWaitTakesEffectAtOnce(t *testing.T) {
	w, sc := failingWorld(t)
	w.run(time.Hour) // now waiting 15 minutes between tries
	delete(w.snd.errFor, flaky)
	w.push(w.sam, w.change(merge.TypeReminder, sc.rem, "remind_at", w.now.Add(-time.Second).UTC().Format(time.RFC3339)))
	if w.pass() != 1 {
		t.Fatal("the new time waited for the old one's retry")
	}
}
