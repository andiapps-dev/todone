package store

import (
	"context"
	"fmt"
	"log/slog"
	"time"
)

// ReminderFollowMarker is the name this one-off data migration is recorded under in schema_migrations once finished.
const ReminderFollowMarker = "data-reminders-follow-assignee-1.35.0"

// ReminderFollowReport says what RemindersFollowAssignee did.
type ReminderFollowReport struct {
	Done    bool // false when it had already been done
	Found   int  // reminders that matched
	Changed int  // reminders now naming the person who has the task
	Failed  int  // reminders it could not change (it runs again at the next start)
}

// RemindersFollowAssignee is the one-off that goes with 1.35.0, when a reminder began to mean "whoever has this task".
// Before that a reminder set on a shared list was always its setter's, so a reminder on a task given to someone else
// reached the setter and not the person doing the task. Each reminder that is still to fire (it repeats, follows a due
// date, or is in the future) on an open task that is given to someone other than its setter is now made for that person,
// exactly as if the setter had chosen them: they are told on their own devices, it says who it is from, and it goes on
// following the task. Reminders that cannot fire again (a one-off whose time has passed), deleted ones, ones on finished
// or deleted tasks, and ones where the setter or the assignee can no longer work on the list are left alone.
//
// It writes through Push as the person who set each reminder, with the server's clock, so every rule applies and devices
// pull an ordinary change. Finding the work by state, not by a flag, makes it safe to run again, and it is recorded as
// done only once every reminder was changed.
func (s *Store) RemindersFollowAssignee(ctx context.Context) (ReminderFollowReport, error) {
	var done bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE name=$1)`, ReminderFollowMarker).Scan(&done); err != nil {
		return ReminderFollowReport{}, err
	}
	if done {
		return ReminderFollowReport{}, nil
	}
	rep := ReminderFollowReport{Done: true}
	rows, err := s.db.QueryContext(ctx, `
SELECT r.id::text, r.owner_id::text, t.fields->'assignee'->>'value',
       COALESCE(r.fields->'repeat'->>'value',''), COALESCE(r.fields->'on_due'->>'value',''), COALESCE(r.fields->'remind_at'->>'value','')
FROM entities r
JOIN entities t ON t.type='task' AND t.list_id=r.list_id AND t.id::text = r.fields->'task_id'->>'value'
JOIN lists l ON l.id=r.list_id
WHERE r.type='reminder'
  AND COALESCE(r.fields->'deleted'->>'value','') <> 'true'
  AND COALESCE(r.fields->'for_user'->>'value','') = ''
  AND COALESCE(t.fields->'deleted'->>'value','') <> 'true'
  AND COALESCE(t.fields->'completed'->>'value','') <> 'true'
  AND COALESCE(t.fields->'assignee'->>'value','') <> ''
  AND t.fields->'assignee'->>'value' <> r.owner_id::text
  AND (l.owner_id::text = t.fields->'assignee'->>'value'
       OR EXISTS(SELECT 1 FROM list_members m WHERE m.list_id=l.id AND m.user_id::text = t.fields->'assignee'->>'value' AND m.role IN ('editor','helper')))
  AND (l.owner_id = r.owner_id
       OR EXISTS(SELECT 1 FROM list_members m WHERE m.list_id=l.id AND m.user_id = r.owner_id AND m.role IN ('editor','helper')))
ORDER BY r.id`)
	if err != nil {
		return rep, err
	}
	type item struct{ id, owner, assignee string }
	var todo []item
	now := s.now()
	for rows.Next() {
		var it item
		var repeat, onDue, at string
		if err := rows.Scan(&it.id, &it.owner, &it.assignee, &repeat, &onDue, &at); err != nil {
			rows.Close()
			return rep, err
		}
		if repeat == "" && onDue == "" {
			when, perr := time.Parse(time.RFC3339, at)
			if perr != nil || !when.After(now) {
				continue // a one-off that has gone off (or has no usable time): nothing left to deliver
			}
		}
		todo = append(todo, it)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return rep, err
	}
	rep.Found = len(todo)
	var firstErr error
	for _, it := range todo {
		if err := s.foldPush(ctx, it.owner, s.foldEdit("reminder", it.id, map[string]any{"for_user": it.assignee})); err != nil {
			rep.Failed++
			if firstErr == nil {
				firstErr = fmt.Errorf("reminder %s: %w", it.id, err)
			}
			slog.Error("reminders follow assignee failed", "reminder", it.id, "err", err)
			continue
		}
		rep.Changed++
	}
	if firstErr != nil {
		return rep, firstErr
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO schema_migrations(name) VALUES($1) ON CONFLICT DO NOTHING`, ReminderFollowMarker); err != nil {
		return rep, err
	}
	return rep, nil
}
