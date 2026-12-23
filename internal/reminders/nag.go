package reminders

import (
	"context"
	"errors"
	"fmt"

	"todone-web-api/internal/recur"
	"todone-web-api/internal/store"
)

// nagPass sends the repeats that are due (see store/nag.go for when a series starts and ends). It returns how many
// pushes a push service accepted. A problem with one repeat is reported at the end, after the others were tried.
func (s *Scheduler) nagPass(ctx context.Context) (int, error) {
	now := s.now()
	due, err := s.Store.DueNags(ctx, now)
	if err != nil {
		return 0, err
	}
	sent := 0
	var failed []error
	stop := func(d store.DueNag) {
		if err := s.Store.StopNag(ctx, d.ID); err != nil {
			failed = append(failed, fmt.Errorf("end repeats of reminder %s: %w", d.ID, err))
		}
	}
	for _, d := range due {
		// The person changed their mind since the series began, or it has run too long (held up by quiet hours or an
		// outage): end it rather than announce something long stale.
		if d.Prefs.NagOff || !d.Prefs.PushEnabled || d.Sent >= store.MaxNags || (!d.Started.IsZero() && now.Sub(d.Started) > store.NagWindow) {
			stop(d)
			continue
		}
		// Quiet hours hold it, as they hold a reminder; it goes out when they end (nothing is recorded).
		if recur.InQuiet(now, d.Prefs.QuietStart, d.Prefs.QuietEnd, d.Prefs.TZ) {
			continue
		}
		subs, err := s.Store.Subscriptions(ctx, d.RecipientID)
		if err != nil {
			failed = append(failed, fmt.Errorf("devices for repeat of reminder %s: %w", d.ID, err))
			continue
		}
		if len(subs) == 0 {
			stop(d)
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
		body += " · not done yet"
		payload := Marshal(Payload{
			Title: d.Title, Body: body, URL: "/#/l/" + d.ListID + "/t/" + d.TaskID,
			// Same tag as the first announcement: this one replaces it instead of piling up beside it.
			Tag: "reminder-" + d.ID, ID: d.ID, SnoozeLabel: s.snoozeLabel(d.Prefs.SnoozeMinutes), NoDone: d.ReadOnly, Renotify: true,
		})
		delivered, transient, n := s.deliver(ctx, subs, payload)
		sent += n
		switch {
		case delivered:
			if err := s.Store.NagSent(ctx, d.ID, d.At, now, store.NagEvery(d.Prefs.NagMinutes)); err != nil {
				failed = append(failed, fmt.Errorf("record repeat of reminder %s: %w", d.ID, err))
			}
		case transient: // the push service is unwell: try again soon, and do not count it
			if err := s.Store.NagLater(ctx, d.ID, d.At, now); err != nil {
				failed = append(failed, fmt.Errorf("schedule retry of repeat of reminder %s: %w", d.ID, err))
			}
		default: // every device is gone or refused for good
			stop(d)
		}
	}
	return sent, errors.Join(failed...)
}
