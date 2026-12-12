package reminders

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"todone-web-api/internal/merge"
	"todone-web-api/internal/store"
)

// Nagging: a reminder that went out and whose task is still open is sent again every hour (or the person's own
// choice), up to store.MaxNags times, until the task is done. These tests drive the real scheduler and database with a
// clock the test moves, and check what each device is actually sent.

func newID() string { return uuid.NewString() }

// prefs saves the person's settings, starting from the defaults.
func (w *world) prefs(u store.User, change func(*store.Settings)) {
	w.t.Helper()
	s := store.DefaultSettings
	change(&s)
	if err := st.SaveSettings(ctx, u.ID, s); err != nil {
		w.t.Fatal(err)
	}
}

// advance moves the clock and runs one pass, returning how many pushes were accepted.
func (w *world) advance(d time.Duration) int {
	w.t.Helper()
	w.now = w.now.Add(d)
	return w.pass()
}

// firstSend makes a due reminder on a new task, announces it, and checks that it went out.
func (w *world) firstSend(title string) scene {
	w.t.Helper()
	sc := w.listWithTask(w.sam, title, w.now.Add(-time.Minute))
	if n := w.pass(); n != 1 {
		w.t.Fatalf("the first announcement sent %d, want 1", n)
	}
	return sc
}

func TestARepeatGoesOutAfterAnHourAndSaysTheTaskIsNotDone(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	sc := w.firstSend("Call the dentist")

	if n := w.advance(59 * time.Minute); n != 0 {
		t.Fatalf("a repeat went out after 59 minutes (%d)", n)
	}
	if n := w.advance(2 * time.Minute); n != 1 {
		t.Fatalf("no repeat after an hour (sent %d)", n)
	}
	first, repeat := w.snd.calls[0].payload, w.snd.calls[1].payload
	if first.Renotify {
		t.Error("the first announcement must not be marked as a repeat")
	}
	if !repeat.Renotify {
		t.Error("the repeat is not marked renotify, so Android would replace the notification silently")
	}
	if repeat.Tag != first.Tag || repeat.Tag != "reminder-"+sc.rem {
		t.Errorf("the repeat has tag %q, want the first one's %q so it replaces it", repeat.Tag, first.Tag)
	}
	if repeat.Title != "Call the dentist" || repeat.ID != sc.rem || repeat.URL != first.URL || repeat.SnoozeLabel != first.SnoozeLabel {
		t.Errorf("repeat differs from the first in more than the wording: %+v vs %+v", repeat, first)
	}
	if !strings.Contains(repeat.Body, "not done yet") || !strings.Contains(repeat.Body, "Groceries") {
		t.Errorf("repeat body = %q, want the list and a note that it is not done", repeat.Body)
	}
}

func TestRepeatsStopAfterTheLimit(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.firstSend("Never gets done")
	for i := 1; i <= store.MaxNags; i++ {
		if n := w.advance(time.Hour + time.Minute); n != 1 {
			t.Fatalf("repeat %d sent %d, want 1", i, n)
		}
	}
	for i := 0; i < 5; i++ {
		if n := w.advance(time.Hour + time.Minute); n != 0 {
			t.Fatalf("a repeat beyond the limit went out (%d)", n)
		}
	}
	if got := w.snd.n(); got != 1+store.MaxNags {
		t.Fatalf("sent %d in all, want the announcement plus %d repeats", got, store.MaxNags)
	}
}

func TestEachRepeatGoesToEveryDeviceAndCountsOnce(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.subscribe(w.sam, "https://push.example/laptop")
	sc := w.listWithTask(w.sam, "Two devices", w.now.Add(-time.Minute))
	if n := w.pass(); n != 2 {
		t.Fatalf("announcement sent %d, want 2", n)
	}
	for i := 1; i <= store.MaxNags; i++ {
		if n := w.advance(time.Hour + time.Minute); n != 2 {
			t.Fatalf("repeat %d sent %d, want 2 (one per device)", i, n)
		}
	}
	if n := w.advance(time.Hour + time.Minute); n != 0 {
		t.Fatalf("two devices used up the limit twice over: sent %d more", n)
	}
	_ = sc
}

func TestRepeatsFollowThePersonsChosenGap(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.prefs(w.sam, func(s *store.Settings) { s.NagMinutes = 30 })
	w.firstSend("Half hourly")
	if n := w.advance(29 * time.Minute); n != 0 {
		t.Fatal("repeat before the 30 minutes were up")
	}
	if n := w.advance(2 * time.Minute); n != 1 {
		t.Fatal("no repeat after 30 minutes")
	}
	// And the next one is 30 minutes after that one, not after the first announcement.
	if n := w.advance(29 * time.Minute); n != 0 {
		t.Fatal("second repeat came early")
	}
	if n := w.advance(2 * time.Minute); n != 1 {
		t.Fatal("no second repeat")
	}
}

func TestChangingTheGapAppliesToTheNextRepeat(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.firstSend("Gap changes")
	w.advance(61 * time.Minute) // the first repeat, an hour in
	w.prefs(w.sam, func(s *store.Settings) { s.NagMinutes = 240 })
	if n := w.advance(2 * time.Hour); n != 1 {
		t.Fatal("the repeat already scheduled should still go at its hourly time")
	}
	if n := w.advance(3 * time.Hour); n != 0 {
		t.Fatal("the new four-hour gap was not used after that")
	}
	if n := w.advance(2 * time.Hour); n != 1 {
		t.Fatal("no repeat four hours after the last")
	}
}

func TestCompletingTheTaskStopsTheRepeats(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	sc := w.firstSend("Almost done")
	w.advance(61 * time.Minute) // one repeat
	w.push(w.sam, w.change(merge.TypeTask, sc.task, "completed", true))
	if n := w.advance(time.Hour + time.Minute); n != 0 {
		t.Fatal("kept nagging about a task that is done")
	}
	// Ticking it off by mistake and undoing that soon after is still the same unanswered reminder.
	w.push(w.sam, w.change(merge.TypeTask, sc.task, "completed", false))
	if n := w.advance(time.Hour + time.Minute); n != 1 {
		t.Fatalf("a task reopened within the series' window should be nagged about again (sent %d)", n)
	}
}

func TestReopeningATaskAfterTheSeriesWindowDoesNotRevivePastNagging(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	sc := w.firstSend("Done yesterday")
	w.push(w.sam, w.change(merge.TypeTask, sc.task, "completed", true))
	w.advance(store.NagWindow + time.Hour)
	w.push(w.sam, w.change(merge.TypeTask, sc.task, "completed", false))
	before := w.snd.n()
	if n := w.advance(time.Hour); n != 0 || w.snd.n() != before {
		t.Fatal("nagged about a reminder from more than a day ago")
	}
}

func TestTheDoneButtonStopsTheRepeats(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	sc := w.firstSend("Tap done")
	if err := st.CompleteReminderTask(ctx, w.sam.ID, sc.rem); err != nil {
		t.Fatal(err)
	}
	if n := w.advance(time.Hour + time.Minute); n != 0 {
		t.Fatal("kept nagging after Done was tapped on the notification")
	}
}

func TestDeletingTheWorkStopsTheRepeats(t *testing.T) {
	cases := map[string]func(w *world, sc scene){
		"task":     func(w *world, sc scene) { w.push(w.sam, w.change(merge.TypeTask, sc.task, "deleted", true)) },
		"reminder": func(w *world, sc scene) { w.push(w.sam, w.change(merge.TypeReminder, sc.rem, "deleted", true)) },
		"list":     func(w *world, sc scene) { w.push(w.sam, w.change(merge.TypeList, sc.list, "deleted", true)) },
	}
	for name, doIt := range cases {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.subscribe(w.sam, "https://push.example/phone")
			sc := w.firstSend("Doomed")
			doIt(w, sc)
			if n := w.advance(time.Hour + time.Minute); n != 0 {
				t.Fatalf("kept nagging after the %s was deleted", name)
			}
		})
	}
}

func TestATaskUnderADeletedTaskIsNotNaggedAbout(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	parent := w.listWithTask(w.sam, "Parent", w.now.Add(time.Hour*24))
	child, rem := newID(), newID()
	w.push(w.sam,
		w.change(merge.TypeTask, child, "list_id", parent.list, "parent_id", parent.task, "title", "Child", "position", "V"),
		w.change(merge.TypeReminder, rem, "task_id", child, "remind_at", rfc(w.now.Add(-time.Minute))),
	)
	if n := w.pass(); n != 1 {
		t.Fatalf("subtask reminder sent %d, want 1", n)
	}
	if body := w.snd.calls[0].payload.Body; !strings.Contains(body, "Parent") {
		t.Fatalf("body %q does not name the parent task", body)
	}
	w.push(w.sam, w.change(merge.TypeTask, parent.task, "deleted", true))
	if n := w.advance(time.Hour + time.Minute); n != 0 {
		t.Fatal("kept nagging about a subtask whose parent was deleted")
	}
}

func TestAcknowledgingTheReminderInTheAppStopsTheRepeats(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	at := rfc(w.now.Add(-time.Minute))
	sc := w.firstSend("Seen it")
	w.push(w.sam, w.change(merge.TypeReminder, sc.rem, "acked_for", at))
	if n := w.advance(time.Hour + time.Minute); n != 0 {
		t.Fatal("kept nagging after the person acknowledged it in the app")
	}
}

func TestSnoozingStopsTheRepeatsThenRestartsThemAfterTheSnooze(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	sc := w.firstSend("Later please")
	if err := st.SnoozeReminder(ctx, w.sam.ID, sc.rem, w.now.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	// The old series would have repeated in an hour; the snooze answered it.
	if n := w.advance(time.Hour + time.Minute); n != 0 {
		t.Fatal("repeated during a snooze")
	}
	if n := w.advance(time.Hour); n != 1 {
		t.Fatal("the snoozed reminder did not come back")
	}
	// And now it nags again, because the task is still open.
	if n := w.advance(time.Hour + time.Minute); n != 1 {
		t.Fatal("a reminder that returned after a snooze did not start repeating again")
	}
}

func TestSnoozingARepeatingReminderStopsItsRepeatsToo(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	sc := w.listWithTask(w.sam, "Pills", w.now.Add(-time.Minute))
	w.push(w.sam, w.change(merge.TypeReminder, sc.rem, "repeat", "daily", "tz", "UTC"))
	w.pass()
	if err := st.SnoozeReminder(ctx, w.sam.ID, sc.rem, w.now.Add(3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if n := w.advance(time.Hour + time.Minute); n != 0 {
		t.Fatal("the series kept repeating after its occurrence was snoozed")
	}
}

func TestMovingTheReminderToAnotherTimeEndsTheOldSeries(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	sc := w.firstSend("Rescheduled")
	w.push(w.sam, w.change(merge.TypeReminder, sc.rem, "remind_at", rfc(w.now.Add(5*time.Hour))))
	if n := w.advance(time.Hour + time.Minute); n != 0 {
		t.Fatal("repeated about a time the person has moved away from")
	}
	if n := w.advance(4 * time.Hour); n != 1 {
		t.Fatal("the new time did not fire")
	}
}

func TestNaggingCanBeSwitchedOff(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.prefs(w.sam, func(s *store.Settings) { s.NagOff = true })
	w.firstSend("No repeats please")
	if n := w.advance(5 * time.Hour); n != 0 {
		t.Fatal("repeated although nagging is off")
	}
	// Turning it on later does not retroactively nag about what already went out.
	w.prefs(w.sam, func(s *store.Settings) {})
	if n := w.advance(5 * time.Hour); n != 0 {
		t.Fatal("switching nagging on revived a reminder that went out while it was off")
	}
}

func TestSwitchingNaggingOffInTheMiddleEndsTheSeries(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.firstSend("Changed my mind")
	w.prefs(w.sam, func(s *store.Settings) { s.NagOff = true })
	if n := w.advance(time.Hour + time.Minute); n != 0 {
		t.Fatal("repeated after nagging was switched off")
	}
	w.prefs(w.sam, func(s *store.Settings) {})
	if n := w.advance(5 * time.Hour); n != 0 {
		t.Fatal("the ended series came back when nagging was switched on again")
	}
}

func TestSwitchingNotificationsOffEndsTheSeries(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.firstSend("Muted")
	w.prefs(w.sam, func(s *store.Settings) { s.PushEnabled = false })
	if n := w.advance(time.Hour + time.Minute); n != 0 {
		t.Fatal("repeated although notifications are off")
	}
}

func TestQuietHoursHoldARepeatWithoutUsingItUp(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.prefs(w.sam, func(s *store.Settings) { s.QuietStart, s.QuietEnd, s.TZ = "22:00", "07:00", "UTC" })
	w.now = time.Date(2026, 11, 21, 20, 30, 0, 0, time.UTC)
	w.firstSend("Evening errand")
	if n := w.advance(2 * time.Hour); n != 0 { // 22:30: quiet
		t.Fatal("repeated during quiet hours")
	}
	if n := w.advance(5 * time.Hour); n != 0 { // 03:30: still quiet
		t.Fatal("repeated during quiet hours")
	}
	w.now = time.Date(2026, 11, 22, 7, 1, 0, 0, time.UTC)
	if n := w.pass(); n != 1 {
		t.Fatal("the held repeat did not go out when quiet hours ended")
	}
	// Holding it did not use up a repeat: two more are still to come.
	for i := 0; i < store.MaxNags-1; i++ {
		if n := w.advance(time.Hour + time.Minute); n != 1 {
			t.Fatalf("repeat %d after quiet hours: sent %d, want 1", i+2, n)
		}
	}
	if n := w.advance(time.Hour + time.Minute); n != 0 {
		t.Fatal("more repeats than the limit")
	}
}

func TestASeriesHeldUpForADayEndsInsteadOfAnnouncingStaleNews(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.firstSend("Long ago")
	w.snd.status["https://push.example/phone"] = 500 // the push service is down for more than a day
	w.advance(time.Hour + time.Minute)
	for i := 0; i < 30; i++ {
		w.advance(time.Hour)
	}
	w.snd.status["https://push.example/phone"] = 201 // and recovers
	before := w.snd.n()
	if n := w.advance(time.Hour); n != 0 || w.snd.n() != before {
		t.Fatal("announced a repeat for a series more than a day old")
	}
}

func TestAFailedRepeatIsRetriedSoonAndNotCounted(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.firstSend("Flaky network")
	w.snd.errFor["https://push.example/phone"] = errors.New("network down")
	if n := w.advance(time.Hour + time.Minute); n != 0 {
		t.Fatal("counted a send that failed")
	}
	attempts := w.snd.n()
	if n := w.advance(time.Minute); n != 0 || w.snd.n() != attempts {
		t.Fatal("retried straight away instead of waiting")
	}
	delete(w.snd.errFor, "https://push.example/phone")
	if n := w.advance(5 * time.Minute); n != 1 {
		t.Fatal("did not retry after the wait once the network was back")
	}
	// The failed attempts did not use up the repeats.
	for i := 1; i < store.MaxNags; i++ {
		if n := w.advance(time.Hour + time.Minute); n != 1 {
			t.Fatalf("repeat %d sent %d", i+1, n)
		}
	}
	if n := w.advance(time.Hour + time.Minute); n != 0 {
		t.Fatal("more repeats than the limit")
	}
}

func TestADeviceThatHasGoneEndsTheSeries(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.firstSend("Phone lost")
	w.snd.status["https://push.example/phone"] = 410
	if n := w.advance(time.Hour + time.Minute); n != 0 {
		t.Fatal("sent to a device the push service says is gone")
	}
	// Even if a new device signs up, the old series is over.
	w.subscribe(w.sam, "https://push.example/new-phone")
	if n := w.advance(2 * time.Hour); n != 0 {
		t.Fatal("a series with no devices should have ended, not waited for a new one")
	}
}

func TestNoDevicesEndsTheSeries(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.firstSend("Signed out")
	if err := st.DeleteSubscription(ctx, w.sam.ID, "https://push.example/phone"); err != nil {
		t.Fatal(err)
	}
	if n := w.advance(time.Hour + time.Minute); n != 0 {
		t.Fatal("nowhere to send, yet a send was counted")
	}
}

func TestAReminderThatFailedToSendDoesNotStartASeriesUntilItIsSent(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.snd.errFor["https://push.example/phone"] = errors.New("network down")
	w.listWithTask(w.sam, "Late announcement", w.now.Add(-time.Minute))
	if n := w.pass(); n != 0 {
		t.Fatal("sent despite the failure")
	}
	var series int
	if err := rawDB.QueryRow(`SELECT count(*) FROM reminder_state WHERE nag_next_at IS NOT NULL`).Scan(&series); err != nil || series != 0 {
		t.Fatalf("a series started for something never delivered (%d, %v)", series, err)
	}
	delete(w.snd.errFor, "https://push.example/phone")
	if n := w.advance(time.Hour); n != 1 {
		t.Fatal("the delayed announcement did not go out")
	}
	if n := w.advance(time.Hour + time.Minute); n != 1 {
		t.Fatal("no repeat once it had finally been delivered")
	}
}

func TestARepeatingReminderNagsAboutTheOccurrenceThatFired(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	at := w.now.Add(-time.Minute)
	sc := w.listWithTask(w.sam, "Take pills", at)
	w.push(w.sam, w.change(merge.TypeReminder, sc.rem, "repeat", "daily", "tz", "UTC"))
	w.pass()
	if got := w.field(sc.rem, "remind_at"); got != rfc(at.Add(24*time.Hour)) {
		t.Fatalf("the series did not move on: %s", got)
	}
	// Tomorrow's time is a day away, but today's occurrence is still unanswered.
	if n := w.advance(time.Hour + time.Minute); n != 1 {
		t.Fatal("a repeating reminder did not nag about the occurrence that fired")
	}
}

func TestTheNextOccurrenceStartsAFreshSeries(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	at := w.now.Add(-time.Minute)
	sc := w.listWithTask(w.sam, "Take pills", at)
	w.push(w.sam, w.change(merge.TypeReminder, sc.rem, "repeat", "daily", "tz", "UTC"))
	w.pass()
	for i := 0; i < store.MaxNags; i++ {
		w.advance(time.Hour + time.Minute)
	}
	if n := w.advance(time.Hour + time.Minute); n != 0 {
		t.Fatal("today's series did not end at the limit")
	}
	// Tomorrow it fires again, and gets its full set of repeats.
	w.now = at.Add(24*time.Hour + time.Minute)
	if n := w.pass(); n != 1 {
		t.Fatal("tomorrow's occurrence did not fire")
	}
	for i := 1; i <= store.MaxNags; i++ {
		if n := w.advance(time.Hour + time.Minute); n != 1 {
			t.Fatalf("tomorrow's repeat %d sent %d, want 1", i, n)
		}
	}
	if n := w.advance(time.Hour + time.Minute); n != 0 {
		t.Fatal("tomorrow's series ran past the limit")
	}
}

func TestACompletedRepeatingTaskIsNotNaggedAbout(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	sc := w.listWithTask(w.sam, "Bins", w.now.Add(-time.Minute))
	w.push(w.sam, w.change(merge.TypeReminder, sc.rem, "repeat", "daily", "tz", "UTC"))
	w.pass()
	w.push(w.sam, w.change(merge.TypeTask, sc.task, "completed", true))
	if n := w.advance(time.Hour + time.Minute); n != 0 {
		t.Fatal("nagged about a completed task")
	}
}

func TestSomeoneRemovedFromTheListIsNotNaggedAboutIt(t *testing.T) {
	w := newWorld(t)
	kim := w.user("kim")
	w.subscribe(kim, "https://push.example/kim")
	sc := w.listWithTask(w.sam, "Shared chore", w.now.Add(time.Hour))
	if err := st.SetMember(ctx, w.sam.ID, sc.list, kim.ID, "editor"); err != nil {
		t.Fatal(err)
	}
	kimRem := newID()
	w.push(kim, w.change(merge.TypeReminder, kimRem, "task_id", sc.task, "remind_at", rfc(w.now.Add(time.Minute))))
	if n := w.advance(2 * time.Minute); n != 1 {
		t.Fatalf("kim's reminder sent %d, want 1", n)
	}
	if err := st.RemoveMember(ctx, w.sam.ID, sc.list, kim.ID); err != nil {
		t.Fatal(err)
	}
	if n := w.advance(time.Hour + time.Minute); n != 0 {
		t.Fatal("nagged someone who is no longer on the list")
	}
}

func TestOnlyTheReminderOwnerIsNaggedOnASharedTask(t *testing.T) {
	w := newWorld(t)
	kim := w.user("kim")
	w.subscribe(kim, "https://push.example/kim")
	w.subscribe(w.sam, "https://push.example/sam")
	sc := w.listWithTask(w.sam, "Shared chore", w.now.Add(time.Hour))
	w.push(w.sam, w.change(merge.TypeReminder, sc.rem, "deleted", true)) // sam has no reminder of their own on it
	if err := st.SetMember(ctx, w.sam.ID, sc.list, kim.ID, "editor"); err != nil {
		t.Fatal(err)
	}
	w.push(kim, w.change(merge.TypeReminder, newID(), "task_id", sc.task, "remind_at", rfc(w.now.Add(time.Minute))))
	w.advance(2 * time.Minute)
	w.advance(time.Hour + time.Minute)
	for _, c := range w.snd.calls {
		if c.sub.UserID != kim.ID {
			t.Fatalf("someone other than the reminder's owner was notified: %+v", c.sub)
		}
	}
	if w.snd.n() != 2 {
		t.Fatalf("sent %d, want the announcement and one repeat", w.snd.n())
	}
}

func TestAReadOnlyMemberIsOfferedSnoozeButNotDoneOnARepeat(t *testing.T) {
	w := newWorld(t)
	vic := w.user("vic")
	w.subscribe(vic, "https://push.example/vic")
	sc := w.listWithTask(w.sam, "Look but don't touch", w.now.Add(time.Hour))
	if err := st.SetMember(ctx, w.sam.ID, sc.list, vic.ID, "viewer"); err != nil {
		t.Fatal(err)
	}
	w.push(vic, w.change(merge.TypeReminder, newID(), "task_id", sc.task, "remind_at", rfc(w.now.Add(time.Minute))))
	w.advance(2 * time.Minute)
	w.advance(time.Hour + time.Minute)
	if w.snd.n() != 2 {
		t.Fatalf("sent %d, want 2", w.snd.n())
	}
	for _, c := range w.snd.calls {
		if !c.payload.NoDone {
			t.Fatalf("a viewer was offered a Done button: %+v", c.payload)
		}
	}
}

func TestAVeryOldReminderDoesNotStartASeries(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.listWithTask(w.sam, "Ancient", w.now.Add(-10*24*time.Hour))
	if w.pass() != 0 {
		t.Fatal("announced a ten-day-old reminder")
	}
	if n := w.advance(2 * time.Hour); n != 0 {
		t.Fatal("repeated something that was never announced")
	}
}

func TestTwoRemindersOnOneTaskNagIndependently(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	sc := w.listWithTask(w.sam, "Two reminders", w.now.Add(-time.Minute))
	second := newID()
	w.push(w.sam, w.change(merge.TypeReminder, second, "task_id", sc.task, "remind_at", rfc(w.now.Add(30*time.Minute))))
	if n := w.pass(); n != 1 {
		t.Fatalf("first reminder sent %d", n)
	}
	if n := w.advance(31 * time.Minute); n != 1 { // the second one's announcement
		t.Fatalf("second reminder sent %d", n)
	}
	if n := w.advance(30 * time.Minute); n != 1 { // the first one's repeat, an hour after its announcement
		t.Fatalf("first repeat sent %d", n)
	}
	if n := w.advance(31 * time.Minute); n != 1 { // the second one's repeat
		t.Fatalf("second repeat sent %d", n)
	}
	last := w.snd.calls[w.snd.n()-1].payload
	if last.ID != second || !last.Renotify {
		t.Fatalf("last send = %+v, want the second reminder's repeat", last)
	}
}

func TestRepeatsSurviveARestart(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.firstSend("Server restarts")
	// A restarted server is a new scheduler over the same database.
	w.sched = &Scheduler{Store: st, Sender: w.snd, Now: func() time.Time { return w.now }, SnoozeMinutes: 10}
	if n := w.advance(time.Hour + time.Minute); n != 1 {
		t.Fatal("the series was lost across a restart")
	}
}

func TestSettingsForNaggingAreValidatedAndDefaulted(t *testing.T) {
	w := newWorld(t)
	got, err := st.Settings(ctx, w.sam.ID)
	if err != nil || got.NagOff || got.NagMinutes != store.DefaultNagMinutes {
		t.Fatalf("defaults = %+v (%v), want nagging on every %d minutes", got, err, store.DefaultNagMinutes)
	}
	bad := store.DefaultSettings
	for _, m := range []int{-5, 1, store.MinNagMinutes - 1, 1441, 100000} {
		bad.NagMinutes = m
		if err := st.SaveSettings(ctx, w.sam.ID, bad); !errors.Is(err, store.ErrBadRequest) {
			t.Errorf("%d minutes: err = %v, want a bad-request error", m, err)
		}
	}
	for _, m := range []int{store.MinNagMinutes, 30, 60, 240, 1440} {
		ok := store.DefaultSettings
		ok.NagMinutes = m
		if err := st.SaveSettings(ctx, w.sam.ID, ok); err != nil {
			t.Errorf("%d minutes refused: %v", m, err)
		} else if got, _ := st.Settings(ctx, w.sam.ID); got.NagMinutes != m {
			t.Errorf("saved %d, read back %d", m, got.NagMinutes)
		}
	}
	// A settings save from an older copy of the app does not mention nagging: that must not turn it off or fail.
	old := store.Settings{PushEnabled: true, SnoozeMinutes: 20, DigestEnabled: true, DigestTime: "07:00"}
	if err := st.SaveSettings(ctx, w.sam.ID, old); err != nil {
		t.Fatalf("a save without the nagging fields failed: %v", err)
	}
	got, _ = st.Settings(ctx, w.sam.ID)
	if got.NagOff || got.NagMinutes != store.DefaultNagMinutes {
		t.Fatalf("an older client's save changed nagging: %+v", got)
	}
}

func TestTheGapBetweenRepeats(t *testing.T) {
	for in, want := range map[int]time.Duration{0: time.Hour, -1: time.Hour, 4: time.Hour, 5: 5 * time.Minute, 30: 30 * time.Minute, 240: 4 * time.Hour} {
		if got := store.NagEvery(in); got != want {
			t.Errorf("NagEvery(%d) = %v, want %v", in, got, want)
		}
	}
}

// ---- when the database misbehaves ----
// A problem with one repeat must be reported (the health check shows it) without stopping the others or the
// reminders, and must not silently end or count a series.

// breakUpdates makes every change to reminder_state fail until the returned function is called.
func breakUpdates(t *testing.T) (restore func()) {
	t.Helper()
	for _, q := range []string{
		`CREATE OR REPLACE FUNCTION nag_boom() RETURNS trigger AS $f$ BEGIN RAISE EXCEPTION 'boom'; END $f$ LANGUAGE plpgsql`,
		`CREATE TRIGGER nag_boom BEFORE UPDATE ON reminder_state FOR EACH ROW EXECUTE FUNCTION nag_boom()`,
	} {
		if _, err := rawDB.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return func() {
		if _, err := rawDB.Exec(`DROP TRIGGER IF EXISTS nag_boom ON reminder_state`); err != nil {
			t.Fatal(err)
		}
	}
}

func (w *world) passErr() error {
	w.t.Helper()
	_, err := w.sched.RunOnce(ctx)
	return err
}

func TestARepeatThatCannotBeRecordedIsReportedAndRetried(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.firstSend("Recording fails")
	restore := breakUpdates(t)
	w.now = w.now.Add(time.Hour + time.Minute)
	if err := w.passErr(); err == nil || !strings.Contains(err.Error(), "record repeat") {
		restore()
		t.Fatalf("err = %v, want the failure to record the repeat", err)
	}
	restore()
	// Nothing was recorded, so the next pass sends it again rather than losing it.
	if n := w.advance(time.Minute); n != 1 {
		t.Fatalf("the repeat was lost after a recording failure (sent %d)", n)
	}
}

func TestAFailedRetryOfARepeatIsReported(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.firstSend("Both fail")
	w.snd.errFor["https://push.example/phone"] = errors.New("network down")
	restore := breakUpdates(t)
	defer restore()
	w.now = w.now.Add(time.Hour + time.Minute)
	if err := w.passErr(); err == nil || !strings.Contains(err.Error(), "schedule retry of repeat") {
		t.Fatalf("err = %v, want the failure to schedule the retry", err)
	}
}

func TestAnEndedSeriesThatCannotBeClosedIsReported(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.firstSend("Cannot close")
	w.prefs(w.sam, func(s *store.Settings) { s.NagOff = true })
	restore := breakUpdates(t)
	defer restore()
	w.now = w.now.Add(time.Hour + time.Minute)
	if err := w.passErr(); err == nil || !strings.Contains(err.Error(), "end repeats") {
		t.Fatalf("err = %v, want the failure to end the series", err)
	}
}

func TestADeadSeriesWithNoDevicesThatCannotBeClosedIsReported(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.firstSend("No devices, cannot close")
	if err := st.DeleteSubscription(ctx, w.sam.ID, "https://push.example/phone"); err != nil {
		t.Fatal(err)
	}
	restore := breakUpdates(t)
	defer restore()
	w.now = w.now.Add(time.Hour + time.Minute)
	if err := w.passErr(); err == nil || !strings.Contains(err.Error(), "end repeats") {
		t.Fatalf("err = %v, want the failure to end the series", err)
	}
}

func TestAGoneDeviceThatCannotBeClosedIsReported(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.firstSend("Gone, cannot close")
	w.snd.status["https://push.example/phone"] = 410
	restore := breakUpdates(t)
	defer restore()
	w.now = w.now.Add(time.Hour + time.Minute)
	if err := w.passErr(); err == nil || !strings.Contains(err.Error(), "end repeats") {
		t.Fatalf("err = %v, want the failure to end the series", err)
	}
}

func TestRepeatsReportWhenTheirQueriesFail(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.firstSend("Queries fail")
	w.now = w.now.Add(time.Hour + time.Minute)

	// The devices cannot be read.
	if _, err := rawDB.Exec(`ALTER TABLE push_subscriptions RENAME TO push_subscriptions_x`); err != nil {
		t.Fatal(err)
	}
	err := w.passErr()
	if _, e := rawDB.Exec(`ALTER TABLE push_subscriptions_x RENAME TO push_subscriptions`); e != nil {
		t.Fatal(e)
	}
	if err == nil || !strings.Contains(err.Error(), "devices for repeat") {
		t.Fatalf("err = %v, want the failure to read devices", err)
	}

	// The repeats themselves cannot be read.
	if _, err := rawDB.Exec(`ALTER TABLE reminder_state RENAME COLUMN nag_started_at TO nag_started_x`); err != nil {
		t.Fatal(err)
	}
	_, err = st.DueNags(ctx, w.now)
	_, perr := w.sched.nagPass(ctx)
	if _, e := rawDB.Exec(`ALTER TABLE reminder_state RENAME COLUMN nag_started_x TO nag_started_at`); e != nil {
		t.Fatal(e)
	}
	if err == nil || perr == nil {
		t.Fatalf("a failing query was not reported: %v / %v", err, perr)
	}
	// And once the database is well again the repeat goes out: nothing was lost or counted.
	if n := w.pass(); n != 1 {
		t.Fatalf("the repeat did not go out after recovery (sent %d)", n)
	}
}

func TestStartingARepeatThatFailsIsReportedAndTheReminderStillCounts(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.listWithTask(w.sam, "Series cannot start", w.now.Add(-time.Minute))
	if _, err := rawDB.Exec(`ALTER TABLE reminder_state RENAME COLUMN nag_started_at TO nag_started_x`); err != nil {
		t.Fatal(err)
	}
	err := w.passErr()
	if _, e := rawDB.Exec(`ALTER TABLE reminder_state RENAME COLUMN nag_started_x TO nag_started_at`); e != nil {
		t.Fatal(e)
	}
	if err == nil || !strings.Contains(err.Error(), "start repeats") {
		t.Fatalf("err = %v, want the failure to start the series", err)
	}
	if w.snd.n() != 1 {
		t.Fatalf("the announcement itself went out %d times, want once", w.snd.n())
	}
}
