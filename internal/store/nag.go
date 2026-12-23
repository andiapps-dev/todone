package store

import (
	"context"
	"time"
)

// Nagging: when a reminder has been announced and its task is still open, it is announced again after a while, a few
// times, until the task is done. A person who does not act on a reminder is the one who needs the second one.
//
// A series belongs to one occurrence of one reminder (reminder_state.nag_for). It ends when
//   - the task is done, deleted, or its list or any task above it is deleted (the reminder stops being due),
//   - the person acknowledges the reminder, snoozes it, or moves it to another time,
//   - the person turns nagging or notifications off,
//   - MaxNags repeats have been sent, or NagWindow has passed since the first announcement,
//   - or the reminder's next occurrence is announced (that starts a fresh series for the same reminder).
const (
	// DefaultNagMinutes is how long after an announcement the next repeat goes out, unless the person picks another.
	DefaultNagMinutes = 60
	// MinNagMinutes keeps a repeat from becoming a buzzer.
	MinNagMinutes = 5
	// MaxNags is how many repeats follow the first announcement. More only teaches people to mute the app.
	MaxNags = 3
	// NagWindow is the longest a series runs, however long quiet hours or an outage held it up.
	NagWindow = 24 * time.Hour
	// nagRetryAfter is how long to wait after a repeat that could not be sent. It does not use up one of the repeats.
	nagRetryAfter = 5 * time.Minute
)

// NagEvery is the gap between repeats for a person's setting.
func NagEvery(minutes int) time.Duration {
	if minutes < MinNagMinutes {
		minutes = DefaultNagMinutes
	}
	return time.Duration(minutes) * time.Minute
}

// DueNag is a repeat that is ready to go out. DueReminder.At is the occurrence being nagged about.
type DueNag struct {
	DueReminder
	Sent    int       // repeats already sent in this series
	Started time.Time // when the first announcement went out
}

// StartNag begins a series for the occurrence `at` of a reminder that has just been announced. It replaces any series
// the reminder had, so the next occurrence of a repeating reminder starts afresh.
func (s *Store) StartNag(ctx context.Context, reminderID, at string, now time.Time, every time.Duration) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO reminder_state(reminder_id, nag_for, nag_count, nag_started_at, nag_next_at) VALUES($1,$2,0,$3,$4)
ON CONFLICT (reminder_id) DO UPDATE SET nag_for=$2, nag_count=0, nag_started_at=$3, nag_next_at=$4`,
		reminderID, at, now, now.Add(every))
	return err
}

// StopNag ends a reminder's series, if it has one.
func (s *Store) StopNag(ctx context.Context, reminderID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE reminder_state SET nag_next_at=NULL WHERE reminder_id=$1`, reminderID)
	return err
}

// NagSent records a repeat that went out: the next one is `every` later, unless that was the last.
func (s *Store) NagSent(ctx context.Context, reminderID, nagFor string, now time.Time, every time.Duration) error {
	_, err := s.db.ExecContext(ctx, `
UPDATE reminder_state SET nag_count = nag_count + 1,
  nag_next_at = CASE WHEN nag_count + 1 >= $4 THEN NULL ELSE $3::timestamptz END
WHERE reminder_id=$1 AND nag_for=$2`, reminderID, nagFor, now.Add(every), MaxNags)
	return err
}

// NagLater postpones a repeat that could not be sent, without using up one of the repeats.
func (s *Store) NagLater(ctx context.Context, reminderID, nagFor string, now time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE reminder_state SET nag_next_at=$3 WHERE reminder_id=$1 AND nag_for=$2`,
		reminderID, nagFor, now.Add(nagRetryAfter))
	return err
}

// DueNags returns the repeats whose time has come and that still make sense: the reminder and its task are open and
// visible, the person still has access, and they have not acknowledged or moved the reminder since.
func (s *Store) DueNags(ctx context.Context, now time.Time) ([]DueNag, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT e.id::text, e.owner_id::text, rc.id::text,
       COALESCE(CASE WHEN rc.id <> e.owner_id THEN (SELECT COALESCE(NULLIF(display_name,''), username) FROM users WHERE id = e.owner_id) END, ''),
       t.id::text, t.list_id::text,
       COALESCE(t.fields->'title'->>'value',''), COALESCE(l.fields->'name'->>'value',''), COALESCE(pt.fields->'title'->>'value',''),
       COALESCE(t.fields->'due_date'->>'value',''), st.nag_for, st.nag_count, st.nag_started_at,
       EXISTS (SELECT 1 FROM list_members rm WHERE rm.list_id = t.list_id AND rm.user_id = rc.id AND rm.role = 'viewer'),
       COALESCE(us.push_enabled, true), COALESCE(us.quiet_start,''), COALESCE(us.quiet_end,''), COALESCE(us.tz,''), COALESCE(us.snooze_minutes, 10), COALESCE(us.nag_off, false), COALESCE(us.nag_minutes, 60)
FROM reminder_state st
JOIN entities e ON e.type='reminder' AND e.id = st.reminder_id
JOIN entities t ON t.type='task' AND t.id = (e.fields->'task_id'->>'value')::uuid
LEFT JOIN entities l ON l.type='list' AND l.id = t.list_id
LEFT JOIN entities pt ON pt.type='task' AND pt.id = (t.fields->'parent_id'->>'value')::uuid
`+ancestorJoins()+recipientJoin()+`LEFT JOIN user_settings us ON us.user_id = rc.id
WHERE st.nag_next_at IS NOT NULL AND st.nag_next_at <= $1 AND st.nag_for IS NOT NULL
  AND e.owner_id IS NOT NULL
  AND COALESCE((e.fields->'deleted'->>'value')::boolean, false) = false
  AND COALESCE((t.fields->'deleted'->>'value')::boolean, false) = false
  AND COALESCE((t.fields->'completed'->>'value')::boolean, false) = false
  AND COALESCE((l.fields->'deleted'->>'value')::boolean, false) = false
`+ancestorsLive()+`  -- Still the occurrence that was announced: a one-off reminder moved to another time (edited, snoozed) is a new
  -- occurrence, and a repeating one that has moved on remembers the one that fired in last_due.
  AND (e.fields->'remind_at'->>'value' = st.nag_for OR e.fields->'last_due'->>'value' = st.nag_for)
  AND (e.fields->'acked_for'->>'value') IS DISTINCT FROM st.nag_for
  AND (EXISTS (SELECT 1 FROM lists li WHERE li.id = t.list_id AND li.owner_id = rc.id)
       OR EXISTS (SELECT 1 FROM list_members m WHERE m.list_id = t.list_id AND m.user_id = rc.id))
ORDER BY st.nag_next_at
LIMIT 200`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DueNag
	for rows.Next() {
		var d DueNag
		var started *time.Time
		if err := rows.Scan(&d.ID, &d.OwnerID, &d.RecipientID, &d.FromName, &d.TaskID, &d.ListID, &d.Title, &d.ListName, &d.ParentTitle, &d.DueDate, &d.At, &d.Sent, &started,
			&d.ReadOnly, &d.Prefs.PushEnabled, &d.Prefs.QuietStart, &d.Prefs.QuietEnd, &d.Prefs.TZ, &d.Prefs.SnoozeMinutes, &d.Prefs.NagOff, &d.Prefs.NagMinutes); err != nil {
			return nil, err
		}
		if started != nil {
			d.Started = *started
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
