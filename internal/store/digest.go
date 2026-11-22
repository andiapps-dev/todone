package store

import (
	"context"
)

// DigestCandidate is a person who may be due their morning summary: they have at least one device to send it to.
type DigestCandidate struct {
	UserID  string
	Prefs   Settings
	SentFor string // the local day ("YYYY-MM-DD") the summary was last handled for, or ""
}

// DigestCandidates lists everyone with a registered device and their notification settings (the defaults for
// someone who never changed any). The scheduler decides, in each person's own time zone, who is due.
func (s *Store) DigestCandidates(ctx context.Context) ([]DigestCandidate, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT u.id::text, COALESCE(us.push_enabled, true), COALESCE(us.quiet_start,''), COALESCE(us.quiet_end,''), COALESCE(us.tz,''),
       COALESCE(us.snooze_minutes, 10), COALESCE(us.digest_enabled, true), COALESCE(us.digest_time, '07:00'), COALESCE(ds.sent_for, '')
FROM users u
LEFT JOIN user_settings us ON us.user_id = u.id
LEFT JOIN digest_state ds ON ds.user_id = u.id
WHERE EXISTS (SELECT 1 FROM push_subscriptions ps WHERE ps.user_id = u.id)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DigestCandidate
	for rows.Next() {
		var c DigestCandidate
		p := &c.Prefs
		if err := rows.Scan(&c.UserID, &p.PushEnabled, &p.QuietStart, &p.QuietEnd, &p.TZ, &p.SnoozeMinutes, &p.DigestEnabled, &p.DigestTime, &c.SentFor); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// MarkDigest records that the summary for a local day has been dealt with (sent, or nothing to say), so it is not
// attempted again that day.
func (s *Store) MarkDigest(ctx context.Context, userID, day string) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO digest_state(user_id, sent_for) VALUES($1,$2)
ON CONFLICT (user_id) DO UPDATE SET sent_for=$2`, userID, day)
	return err
}

// DigestTask is one task in a morning summary.
type DigestTask struct {
	ID       string
	ListID   string
	Title    string
	ListName string
	Due      string // "YYYY-MM-DD"
}

// DigestTasks returns what a person should hear about on `today` (their local day): their open tasks due that day
// or earlier, oldest first. Only tasks they can see count (owner or member of a live list, and no deleted task above
// it), and a task given to someone else on a shared list is not theirs to be reminded of.
func (s *Store) DigestTasks(ctx context.Context, userID, today string) ([]DigestTask, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT t.id::text, t.list_id::text, COALESCE(t.fields->'title'->>'value',''), COALESCE(l.fields->'name'->>'value',''), t.fields->'due_date'->>'value'
FROM entities t
JOIN entities l ON l.type='list' AND l.id = t.list_id
LEFT JOIN entities pt ON pt.type='task' AND pt.id = (t.fields->'parent_id'->>'value')::uuid
LEFT JOIN entities pt2 ON pt2.type='task' AND pt2.id = (pt.fields->'parent_id'->>'value')::uuid
LEFT JOIN entities pt3 ON pt3.type='task' AND pt3.id = (pt2.fields->'parent_id'->>'value')::uuid
WHERE t.type='task'
  AND t.fields->'due_date'->>'value' IS NOT NULL
  AND t.fields->'due_date'->>'value' <= $2
  AND COALESCE((t.fields->'deleted'->>'value')::boolean, false) = false
  AND COALESCE((t.fields->'completed'->>'value')::boolean, false) = false
  AND COALESCE((l.fields->'deleted'->>'value')::boolean, false) = false
  AND COALESCE((pt.fields->'deleted'->>'value')::boolean, false) = false
  AND COALESCE((pt2.fields->'deleted'->>'value')::boolean, false) = false
  AND COALESCE((pt3.fields->'deleted'->>'value')::boolean, false) = false
  AND (t.fields->'assignee'->>'value' IS NULL OR t.fields->'assignee'->>'value' = $1)
  AND (EXISTS (SELECT 1 FROM lists li WHERE li.id = t.list_id AND li.owner_id = $1::uuid)
       OR EXISTS (SELECT 1 FROM list_members m WHERE m.list_id = t.list_id AND m.user_id = $1::uuid))
ORDER BY t.fields->'due_date'->>'value', t.id
LIMIT 200`, userID, today)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DigestTask
	for rows.Next() {
		var d DigestTask
		if err := rows.Scan(&d.ID, &d.ListID, &d.Title, &d.ListName, &d.Due); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
