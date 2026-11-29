package reminders

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"todone-web-api/internal/recur"
	"todone-web-api/internal/store"
)

// A morning summary this much later than its time is not sent: if the server was down at 07:00, a notice about
// "today" at 11am would only be noise (the Today view in the app is there all day).
const digestWindow = 3 * time.Hour

// digestPass sends each person's morning summary of what is due today, once a day, at the time they chose in their
// own time zone (the one their device last reported). It returns how many devices accepted a summary.
func (s *Scheduler) digestPass(ctx context.Context) (int, error) {
	now := s.now()
	people, err := s.Store.DigestCandidates(ctx)
	if err != nil {
		return 0, err
	}
	sent := 0
	var failed []error
	for _, c := range people {
		if !c.Prefs.DigestEnabled || !c.Prefs.PushEnabled {
			continue
		}
		local := now.In(recur.Location(c.Prefs.TZ))
		day := local.Format("2006-01-02")
		if c.SentFor == day {
			continue
		}
		at, err := recur.ParseClock(c.Prefs.DigestTime)
		if err != nil {
			at, _ = recur.ParseClock(store.DefaultDigestTime)
		}
		cur := local.Hour()*60 + local.Minute()
		if cur < at {
			continue // not yet
		}
		handled := func() {
			if err := s.Store.MarkDigest(ctx, c.UserID, day); err != nil {
				slog.Warn("could not record the daily summary", "user", c.UserID, "err", err)
			}
		}
		if time.Duration(cur-at)*time.Minute >= digestWindow {
			handled() // missed it (the server was down); today's is skipped, tomorrow's will go out
			continue
		}
		// Quiet hours hold it until they end; the window above still applies.
		if recur.InQuiet(now, c.Prefs.QuietStart, c.Prefs.QuietEnd, c.Prefs.TZ) {
			continue
		}
		tasks, err := s.Store.DigestTasks(ctx, c.UserID, day)
		if err != nil {
			failed = append(failed, fmt.Errorf("daily summary for %s: %w", c.UserID, err))
			continue
		}
		if len(tasks) == 0 {
			handled() // nothing due: a notification saying so would only be noise
			continue
		}
		subs, err := s.Store.Subscriptions(ctx, c.UserID)
		if err != nil {
			failed = append(failed, fmt.Errorf("devices for %s: %w", c.UserID, err))
			continue
		}
		if len(subs) == 0 {
			handled()
			continue
		}
		delivered, transient, n := s.deliver(ctx, subs, Marshal(DigestPayload(tasks, day)))
		sent += n
		if delivered || !transient {
			handled()
		}
	}
	return sent, errors.Join(failed...)
}

// DigestPayload words a morning summary: what is due today first, then what is overdue, a few titles and a count
// of the rest. Tapping it opens Today. It has no id, so it has no Done or Snooze buttons and does not stay on screen.
func DigestPayload(tasks []store.DigestTask, today string) Payload {
	var due, late []string
	for _, t := range tasks {
		if t.Due == today {
			due = append(due, t.Title)
		} else {
			late = append(late, t.Title)
		}
	}
	var title string
	switch {
	case len(due) == 1:
		title = "1 task due today"
	case len(due) > 1:
		title = fmt.Sprintf("%d tasks due today", len(due))
	case len(late) == 1:
		title = "1 task overdue"
	default:
		title = fmt.Sprintf("%d tasks overdue", len(late))
	}
	titles := append(append([]string{}, due...), late...)
	const show = 3
	shown := titles
	if len(shown) > show {
		shown = shown[:show]
	}
	body := strings.Join(shown, " · ")
	if more := len(titles) - len(shown); more > 0 {
		body += fmt.Sprintf(" and %d more", more)
	}
	if len(due) > 0 && len(late) > 0 {
		body += fmt.Sprintf(" (%d overdue)", len(late))
	}
	return Payload{Title: title, Body: body, URL: "/#/today", Tag: "daily-summary"}
}
