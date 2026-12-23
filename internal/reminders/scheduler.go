package reminders

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"todone-web-api/internal/recur"
	"todone-web-api/internal/store"
)

// A reminder this long overdue is not announced (the in-app view still lists it):
// a notification about last week's errand would only confuse.
const staleAfter = 7 * 24 * time.Hour

// A repeating reminder that still cannot be sent after this long is given up so that the series moves on: otherwise
// a daily reminder would stay stuck on one day's occurrence for a week.
const repeatRetryFor = 24 * time.Hour

type Scheduler struct {
	Store         *store.Store
	Sender        Sender
	Now           func() time.Time
	Interval      time.Duration
	SnoozeMinutes int
	// Health, when set, is told how passes and sends go (see /readyz).
	Health *Health
}

func (s *Scheduler) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// snoozeLabel names the Snooze button: the person's own setting, else the
// server default.
func (s *Scheduler) snoozeLabel(personal int) string {
	m := personal
	if m <= 0 {
		m = s.SnoozeMinutes
	}
	if m <= 0 {
		m = 10
	}
	if m%60 == 0 {
		return fmt.Sprintf("Snooze %dh", m/60)
	}
	return fmt.Sprintf("Snooze %dm", m)
}

// Run checks for due reminders until ctx ends. Polling the database (not
// in-memory timers) means a restart or outage simply delivers late reminders on
// the next pass.
func (s *Scheduler) Run(ctx context.Context) {
	every := s.Interval
	if every <= 0 {
		every = 15 * time.Second
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		_, err := s.RunOnce(ctx)
		if err != nil {
			slog.Error("reminder pass failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// RunOnce announces everything due right now and returns how many pushes were
// accepted by a push service.
// The reminders, their repeats and the daily summaries are separate: a failure in one does not stop the other.
func (s *Scheduler) RunOnce(ctx context.Context) (int, error) {
	sent, rerr := s.reminderPass(ctx)
	nags, nerr := s.nagPass(ctx)
	n, derr := s.digestPass(ctx)
	err := errors.Join(rerr, nerr, derr)
	s.Health.pass(s.now(), err)
	return sent + nags + n, err
}

// reminderPass announces the due reminders. A problem with one is reported at the end, after the others were tried.
func (s *Scheduler) reminderPass(ctx context.Context) (int, error) {
	now := s.now()
	due, err := s.Store.DueReminders(ctx, now)
	if err != nil {
		return 0, err
	}
	sent := 0
	var failed []error
	// finish records that this time has been dealt with and, for a repeating
	// reminder, moves it on to its next occurrence.
	finish := func(d store.DueReminder) {
		if err := s.Store.MarkReminder(ctx, d.ID, d.At); err != nil {
			failed = append(failed, fmt.Errorf("record reminder %s: %w", d.ID, err))
			return
		}
		if d.Repeat != "" {
			if err := s.Store.AdvanceReminder(ctx, d, now); err != nil {
				failed = append(failed, fmt.Errorf("move repeating reminder %s on: %w", d.ID, err))
			}
		}
	}
	for _, d := range due {
		// Quiet hours: hold it until they end (nothing is recorded, so the next
		// pass after the window announces it).
		if recur.InQuiet(now, d.Prefs.QuietStart, d.Prefs.QuietEnd, d.Prefs.TZ) {
			continue
		}
		at, perr := time.Parse(time.RFC3339, d.At)
		if perr == nil && now.Sub(at) > staleAfter {
			finish(d)
			continue
		}
		// Notifications switched off: the reminder still shows in the app.
		if !d.Prefs.PushEnabled {
			finish(d)
			continue
		}
		subs, err := s.Store.Subscriptions(ctx, d.RecipientID)
		if err != nil {
			failed = append(failed, fmt.Errorf("devices for reminder %s: %w", d.ID, err))
			continue
		}
		if len(subs) == 0 { // nowhere to send; the in-app reminders view covers it
			finish(d)
			continue
		}
		body := d.ListName
		if d.FromName != "" {
			body = "from " + d.FromName + " · " + body
		}
		if d.ParentTitle != "" {
			body += " › " + d.ParentTitle
		}
		if d.DueDate != "" {
			body += " · due " + d.DueDate
		}
		payload := Marshal(Payload{
			// Tapping it opens the task itself, not just the list it is in.
			Title: d.Title, Body: body, URL: "/#/l/" + d.ListID + "/t/" + d.TaskID,
			Tag: "reminder-" + d.ID, ID: d.ID, SnoozeLabel: s.snoozeLabel(d.Prefs.SnoozeMinutes), NoDone: d.ReadOnly,
		})

		delivered, transient, n := s.deliver(ctx, subs, payload)
		sent += n
		// Done if any device took it, or nothing is worth retrying (all gone or refused for good).
		if delivered || !transient || (d.Repeat != "" && perr == nil && now.Sub(at) >= repeatRetryFor) {
			finish(d)
			// Announced and the task is still open: ask again a little later, unless the person turned that off.
			if delivered && !d.Prefs.NagOff {
				if err := s.Store.StartNag(ctx, d.ID, d.At, now, store.NagEvery(d.Prefs.NagMinutes)); err != nil {
					failed = append(failed, fmt.Errorf("start repeats of reminder %s: %w", d.ID, err))
				}
			}
		} else if err := s.Store.RetryReminder(ctx, d.ID, d.At, now); err != nil {
			failed = append(failed, fmt.Errorf("schedule retry of reminder %s: %w", d.ID, err))
		}
	}
	return sent, errors.Join(failed...)
}

// deliver sends one payload to every device a person has registered (see Deliver).
func (s *Scheduler) deliver(ctx context.Context, subs []store.Subscription, payload []byte) (delivered, transient bool, sent int) {
	delivered, transient, sent = Deliver(ctx, s.Store, s.Sender, subs, payload)
	s.Health.send(s.now(), delivered, transient)
	return delivered, transient, sent
}

// Deliver sends one payload to every device a person has registered, and tidies up after what the push services
// say (a device that has unsubscribed is forgotten). delivered: at least one device took it. transient: something
// failed in a way worth retrying. sent: how many devices accepted it.
func Deliver(ctx context.Context, st *store.Store, sender Sender, subs []store.Subscription, payload []byte) (delivered, transient bool, sent int) {
	for _, sub := range subs {
		status, err := sender.Send(ctx, sub, payload)
		switch {
		case err != nil:
			transient = true
			slog.Warn("push send failed", "sub", sub.ID, "err", err)
		case status == 404 || status == 410: // the browser unsubscribed
			_ = st.DropSubscription(ctx, sub.Endpoint)
		case status >= 200 && status < 300:
			delivered = true
			sent++
			st.TouchSubscription(ctx, sub.Endpoint)
		case status == 429 || status >= 500:
			transient = true
			slog.Warn("push service busy", "sub", sub.ID, "status", status)
		case status == 401 || status == 403: // our keys are refused: the server's fault, so nothing is used up
			transient = true
			slog.Error("push service refused the server's key", "sub", sub.ID, "status", status)
		default:
			slog.Warn("push rejected", "sub", sub.ID, "status", status)
		}
	}
	return delivered, transient, sent
}
