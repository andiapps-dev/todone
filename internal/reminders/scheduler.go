package reminders

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"todone-web-api/internal/recur"
	"todone-web-api/internal/store"
)

// A reminder this long overdue is not announced (the in-app view still lists it):
// a notification about last week's errand would only confuse.
const staleAfter = 7 * 24 * time.Hour

type Scheduler struct {
	Store         *store.Store
	Sender        Sender
	Now           func() time.Time
	Interval      time.Duration
	SnoozeMinutes int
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
		if _, err := s.RunOnce(ctx); err != nil {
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
func (s *Scheduler) RunOnce(ctx context.Context) (int, error) {
	now := s.now()
	due, err := s.Store.DueReminders(ctx, now)
	if err != nil {
		return 0, err
	}
	sent := 0
	// finish records that this time has been dealt with and, for a repeating
	// reminder, moves it on to its next occurrence.
	finish := func(d store.DueReminder, announced bool) {
		if err := s.Store.MarkReminder(ctx, d.ID, d.At, announced); err != nil {
			slog.Warn("could not record reminder", "id", d.ID, "err", err)
			return
		}
		if announced && d.Repeat != "" {
			if err := s.Store.AdvanceReminder(ctx, d, now); err != nil {
				slog.Warn("could not move repeating reminder on", "id", d.ID, "err", err)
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
			finish(d, true)
			continue
		}
		// Notifications switched off: the reminder still shows in the app.
		if !d.Prefs.PushEnabled {
			finish(d, true)
			continue
		}
		subs, err := s.Store.Subscriptions(ctx, d.OwnerID)
		if err != nil {
			return sent, err
		}
		if len(subs) == 0 { // nowhere to send; the in-app reminders view covers it
			finish(d, true)
			continue
		}
		body := d.ListName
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
		// Announced if any device took it, or nothing is retryable (all gone or refused).
		finish(d, delivered || !transient)
	}
	n, err := s.digestPass(ctx)
	return sent + n, err
}

// deliver sends one payload to every device a person has registered (see Deliver).
func (s *Scheduler) deliver(ctx context.Context, subs []store.Subscription, payload []byte) (delivered, transient bool, sent int) {
	return Deliver(ctx, s.Store, s.Sender, subs, payload)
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
		default:
			slog.Warn("push rejected", "sub", sub.ID, "status", status)
		}
	}
	return delivered, transient, sent
}
