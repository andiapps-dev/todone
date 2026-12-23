package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"todone-web-api/internal/merge"
	"todone-web-api/internal/recur"
)

// ---- subscriptions ----

type Subscription struct {
	ID       int64
	UserID   string
	Endpoint string
	P256dh   string
	Auth     string
	Label    string
}

// SaveSubscription registers a device for a user. Re-registering the same
// endpoint updates it, and moves it to the new user if a different person has
// signed in on that device.
func (s *Store) SaveSubscription(ctx context.Context, userID, endpoint, p256dh, auth, label, userAgent string) error {
	if len(userAgent) > 300 {
		userAgent = userAgent[:300]
	}
	if len(label) > 80 {
		label = label[:80]
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO push_subscriptions(user_id,endpoint,p256dh,auth,label,user_agent) VALUES($1,$2,$3,$4,$5,$6)
ON CONFLICT (endpoint) DO UPDATE SET user_id=EXCLUDED.user_id, p256dh=EXCLUDED.p256dh, auth=EXCLUDED.auth, label=EXCLUDED.label, user_agent=EXCLUDED.user_agent`,
		userID, endpoint, p256dh, auth, label, userAgent)
	return err
}

// DeleteSubscription removes one of the caller's own registrations.
func (s *Store) DeleteSubscription(ctx context.Context, userID, endpoint string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM push_subscriptions WHERE user_id=$1 AND endpoint=$2`, userID, endpoint)
	return err
}

// DropSubscription removes a registration the push service says is gone.
func (s *Store) DropSubscription(ctx context.Context, endpoint string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM push_subscriptions WHERE endpoint=$1`, endpoint)
	return err
}

func (s *Store) TouchSubscription(ctx context.Context, endpoint string) {
	_, _ = s.db.ExecContext(ctx, `UPDATE push_subscriptions SET last_ok_at=now() WHERE endpoint=$1`, endpoint)
}

func (s *Store) Subscriptions(ctx context.Context, userID string) ([]Subscription, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,user_id,endpoint,p256dh,auth,label FROM push_subscriptions WHERE user_id=$1 ORDER BY id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Subscription
	for rows.Next() {
		var x Subscription
		if err := rows.Scan(&x.ID, &x.UserID, &x.Endpoint, &x.P256dh, &x.Auth, &x.Label); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// ---- due reminders ----

// recipientJoin adds rc.id: the person a reminder is delivered to. A reminder made for someone goes to them while they
// are still the task's assignee; if the task is given to anyone else (or to no one) it falls back to the person who set
// it, so a reminder is never lost because of a reassignment. Needs the reminder as e and its task as t.
func recipientJoin() string {
	return `CROSS JOIN LATERAL (SELECT CASE WHEN COALESCE(e.fields->'for_user'->>'value','') <> ''
  AND e.fields->'for_user'->>'value' = t.fields->'assignee'->>'value' THEN (e.fields->'for_user'->>'value')::uuid ELSE e.owner_id END AS id) rc
`
}

type DueReminder struct {
	ID      string // the reminder entity id
	OwnerID string // who set it (it is theirs to edit and advance)
	// RecipientID is who is told: the owner, or the person it was made for while they are the task's assignee.
	RecipientID string
	// FromName is who set it, when that is someone other than the person told ("" otherwise).
	FromName string
	TaskID   string
	ListID   string
	Title    string
	ListName string
	// For a subtask: the title of the task it belongs to.
	ParentTitle string
	DueDate     string
	At          string // the remind_at value exactly as stored (RFC 3339)
	Repeat      string // "", daily, weekly or monthly
	TZ          string // the person's zone when they set it
	Mode        string // "follow" (the owner's current zone), else fixed to TZ
	Wall        string // clock time a following reminder fires at
	Days        []int  // weekdays (weekly) or days of the month (monthly); empty = from the time itself
	// ReadOnly: the owner may only view this list, so the notification must not
	// offer Done (completing a task is an edit they are not allowed to make).
	ReadOnly bool
	// The owner's notification preferences.
	Prefs Settings
}

// DueReminders returns reminders whose time has come and that have not been
// announced for that time, whose task is still open, and whose owner can still
// see the list (a person removed from a list must not be notified about it).
// A reminder set offline and synced after its time is due the moment it exists.
func (s *Store) DueReminders(ctx context.Context, now time.Time) ([]DueReminder, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT e.id::text, e.owner_id::text, rc.id::text,
       COALESCE(CASE WHEN rc.id <> e.owner_id THEN (SELECT COALESCE(NULLIF(display_name,''), username) FROM users WHERE id = e.owner_id) END, ''),
       t.id::text, t.list_id::text,
       COALESCE(t.fields->'title'->>'value',''), COALESCE(l.fields->'name'->>'value',''), COALESCE(pt.fields->'title'->>'value',''),
       COALESCE(t.fields->'due_date'->>'value',''), e.fields->'remind_at'->>'value',
       COALESCE(e.fields->'repeat'->>'value',''), COALESCE(e.fields->'tz'->>'value',''), COALESCE(e.fields->'repeat_days'->>'value','[]'), COALESCE(e.fields->'tz_mode'->>'value',''), COALESCE(e.fields->'wall'->>'value',''),
       EXISTS (SELECT 1 FROM list_members rm WHERE rm.list_id = t.list_id AND rm.user_id = rc.id AND rm.role = 'viewer'),
       COALESCE(us.push_enabled, true), COALESCE(us.quiet_start,''), COALESCE(us.quiet_end,''), COALESCE(us.tz,''), COALESCE(us.snooze_minutes, 10), COALESCE(us.nag_off, false), COALESCE(us.nag_minutes, 60)
FROM entities e
JOIN entities t ON t.type='task' AND t.id = (e.fields->'task_id'->>'value')::uuid
LEFT JOIN entities l ON l.type='list' AND l.id = t.list_id
LEFT JOIN entities pt ON pt.type='task' AND pt.id = (t.fields->'parent_id'->>'value')::uuid
`+ancestorJoins()+recipientJoin()+`LEFT JOIN reminder_state st ON st.reminder_id = e.id
LEFT JOIN user_settings us ON us.user_id = rc.id
WHERE e.type='reminder'
  AND e.owner_id IS NOT NULL
  AND e.fields->'remind_at'->>'value' IS NOT NULL
  AND COALESCE((e.fields->'deleted'->>'value')::boolean, false) = false
  AND COALESCE((t.fields->'deleted'->>'value')::boolean, false) = false
  AND COALESCE((t.fields->'completed'->>'value')::boolean, false) = false
  AND COALESCE((l.fields->'deleted'->>'value')::boolean, false) = false
  -- A task is gone from view when any task above it is deleted, so its reminders must not fire either.
`+ancestorsLive()+`  -- The cast is guarded: one stored value the database cannot read must not fail the query for everyone.
  AND CASE WHEN e.fields->'remind_at'->>'value' ~ $2 THEN (e.fields->'remind_at'->>'value')::timestamptz <= $1 ELSE false END
  AND st.fired_for IS DISTINCT FROM (e.fields->'remind_at'->>'value')
  -- A send that failed waits for its next try; an edited time is due at once.
  AND (st.attempt_for IS DISTINCT FROM (e.fields->'remind_at'->>'value') OR st.retry_at IS NULL OR st.retry_at <= $1)
  AND (e.fields->'acked_for'->>'value') IS DISTINCT FROM (e.fields->'remind_at'->>'value')
  AND (EXISTS (SELECT 1 FROM lists li WHERE li.id = t.list_id AND li.owner_id = rc.id)
       OR EXISTS (SELECT 1 FROM list_members m WHERE m.list_id = t.list_id AND m.user_id = rc.id))
ORDER BY CASE WHEN e.fields->'remind_at'->>'value' ~ $2 THEN (e.fields->'remind_at'->>'value')::timestamptz END
LIMIT 200`, now, merge.TimestampPattern)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DueReminder
	for rows.Next() {
		var d DueReminder
		var days string
		if err := rows.Scan(&d.ID, &d.OwnerID, &d.RecipientID, &d.FromName, &d.TaskID, &d.ListID, &d.Title, &d.ListName, &d.ParentTitle, &d.DueDate, &d.At, &d.Repeat, &d.TZ, &days, &d.Mode, &d.Wall, &d.ReadOnly, &d.Prefs.PushEnabled, &d.Prefs.QuietStart, &d.Prefs.QuietEnd, &d.Prefs.TZ, &d.Prefs.SnoozeMinutes, &d.Prefs.NagOff, &d.Prefs.NagMinutes); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(days), &d.Days) // bad data just means "no named days"
		out = append(out, d)
	}
	return out, rows.Err()
}

// retryDelays is how long to wait after the first, second, ... failed send of one reminder time; the last one
// repeats. A push service or the internet can be unreachable for hours, so the scheduler keeps trying until the
// reminder is too old to be worth announcing (see reminders.staleAfter) rather than giving up after a few tries.
var retryDelays = []time.Duration{15 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 15 * time.Minute}

// MarkReminder records that a reminder time has been dealt with, so it is never announced again.
func (s *Store) MarkReminder(ctx context.Context, reminderID, at string) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO reminder_state(reminder_id,fired_for,fired_at,attempt_for,attempts) VALUES($1,$2,now(),$2,0)
ON CONFLICT (reminder_id) DO UPDATE SET fired_for=$2, fired_at=now(), attempt_for=$2, attempts=0, retry_at=NULL`, reminderID, at)
	return err
}

// RetryReminder records a failed send and when to try that time again.
func (s *Store) RetryReminder(ctx context.Context, reminderID, at string, now time.Time) error {
	var attempts int
	err := s.db.QueryRowContext(ctx, `
INSERT INTO reminder_state(reminder_id,attempt_for,attempts) VALUES($1,$2,1)
ON CONFLICT (reminder_id) DO UPDATE SET
  attempts = CASE WHEN reminder_state.attempt_for = $2 THEN reminder_state.attempts + 1 ELSE 1 END,
  attempt_for = $2
RETURNING attempts`, reminderID, at).Scan(&attempts)
	if err != nil {
		return err
	}
	wait := retryDelays[min(attempts, len(retryDelays))-1]
	_, err = s.db.ExecContext(ctx, `UPDATE reminder_state SET retry_at=$2 WHERE reminder_id=$1`, reminderID, now.Add(wait))
	return err
}

// ---- server-side edits (notification buttons) ----

var ErrBadRequest = errors.New("bad request")

type fieldInfo struct {
	stamp  string
	listID string
	taskID string
}

// ownReminder loads a reminder owned by the user, or made for them: its list, task and the stamp
// of the field about to be replaced.
func (s *Store) ownReminder(ctx context.Context, userID, reminderID string, field string) (fieldInfo, error) {
	var raw []byte
	var listID string
	err := s.db.QueryRowContext(ctx, `SELECT list_id::text, fields FROM entities WHERE type='reminder' AND id=$1 AND (owner_id=$2 OR fields->'for_user'->>'value' = $2::text)`, reminderID, userID).Scan(&listID, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return fieldInfo{}, ErrNotFound
	}
	if err != nil {
		return fieldInfo{}, err
	}
	if !inScope(ctx, listID) {
		return fieldInfo{}, ErrNotFound
	}
	fields := map[string]merge.FieldState{}
	if err := json.Unmarshal(raw, &fields); err != nil {
		return fieldInfo{}, err
	}
	var task string
	_ = json.Unmarshal(fields["task_id"].Value, &task)
	return fieldInfo{stamp: string(fields[field].Stamp), listID: listID, taskID: task}, nil
}

// serverWrite applies changes as the user, stamped by the server's own clock
// (always later than the value being replaced, so it wins), through the normal
// push path so permissions, versioning and live updates all apply.
func (s *Store) serverWrite(ctx context.Context, userID string, changes []merge.Change) error {
	res, err := s.Push(ctx, userID, changes)
	if err != nil {
		return err
	}
	for _, r := range res {
		if !r.OK {
			if strings.Contains(r.Error, "read-only") || strings.Contains(r.Error, "only the list owner") || strings.Contains(r.Error, "a helper cannot") || strings.Contains(r.Error, "a helper can only") {
				return ErrForbidden
			}
			return fmt.Errorf("%w: %s", ErrBadRequest, r.Error)
		}
	}
	return nil
}

func (s *Store) stampAfter(prev string) string {
	if prev != "" {
		s.srv.Observe(merge.Stamp(prev))
	}
	return string(s.srv.Now())
}

// serverEdit writes fields of an entity as the user, each stamped by the
// server clock after the value it replaces (so it wins), with the replaced
// stamp as its base so no false conflict is recorded.
func (s *Store) serverEdit(ctx context.Context, userID, typ, id string, kv map[string]json.RawMessage) error {
	var raw []byte
	err := s.db.QueryRowContext(ctx, `SELECT fields FROM entities WHERE type=$1 AND id=$2`, typ, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	fields := map[string]merge.FieldState{}
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	out := map[string]merge.FieldState{}
	for name, v := range kv {
		prev := string(fields[name].Stamp)
		out[name] = merge.FieldState{Value: v, Stamp: merge.Stamp(s.stampAfter(prev)), Base: merge.Stamp(prev)}
	}
	return s.serverWrite(ctx, userID, []merge.Change{{Type: typ, ID: id, Fields: out}})
}

func jsonString(v string) json.RawMessage { b, _ := json.Marshal(v); return b }

// SnoozeReminder is the notification's Snooze button. A one-off reminder simply
// moves to `until`. A repeating one has already moved on to its next occurrence
// (so the series keeps its schedule), so the snooze becomes a new one-off
// reminder on the same task instead. Either way it is an ordinary edit that
// syncs to every device.
func (s *Store) SnoozeReminder(ctx context.Context, userID, reminderID string, until time.Time) error {
	info, err := s.ownReminder(ctx, userID, reminderID, "remind_at")
	if err != nil {
		return err
	}
	at := jsonString(until.UTC().Format(time.RFC3339))
	var repeat string
	var raw []byte
	if err := s.db.QueryRowContext(ctx, `SELECT fields FROM entities WHERE type='reminder' AND id=$1`, reminderID).Scan(&raw); err != nil {
		return err
	}
	fields := map[string]merge.FieldState{}
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	_ = json.Unmarshal(fields["repeat"].Value, &repeat)
	// Snoozing answers the reminder: the repeats that would have followed it are not wanted any more.
	if err := s.StopNag(ctx, reminderID); err != nil {
		return err
	}
	if repeat == "" {
		return s.serverEdit(ctx, userID, merge.TypeReminder, reminderID, map[string]json.RawMessage{"remind_at": at})
	}
	st := string(s.srv.Now())
	return s.serverWrite(ctx, userID, []merge.Change{{
		Type: merge.TypeReminder, ID: uuid.NewString(),
		Fields: map[string]merge.FieldState{
			"task_id":   {Value: jsonString(info.taskID), Stamp: merge.Stamp(st)},
			"remind_at": {Value: at, Stamp: merge.Stamp(st)},
		},
	}})
}

// AdvanceReminder moves a repeating reminder that has just been announced (or
// silenced) on to its next occurrence after `now`, remembering the one that
// fired in last_due so the in-app view can still show it until acknowledged.
func (s *Store) AdvanceReminder(ctx context.Context, d DueReminder, now time.Time) error {
	at, err := time.Parse(time.RFC3339, d.At)
	if err != nil {
		return nil
	}
	if d.Mode == "follow" {
		// Reads the days and clock time in the owner's current zone.
		tz := d.Prefs.TZ
		if tz == "" {
			tz = d.TZ
		}
		next, ok := recur.NextFloating(d.Repeat, d.Days, d.Wall, tz, now, at)
		if !ok {
			return nil
		}
		return s.serverEdit(unsaid(ctx), d.OwnerID, merge.TypeReminder, d.ID, map[string]json.RawMessage{
			"remind_at": jsonString(next.UTC().Format(time.RFC3339)),
			"last_due":  jsonString(d.At),
		})
	}
	var anchor int
	var advanced sql.NullString
	err = s.db.QueryRowContext(ctx, `SELECT anchor_day, advanced_to FROM reminder_state WHERE reminder_id=$1`, d.ID).Scan(&anchor, &advanced)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if !advanced.Valid || advanced.String != d.At {
		anchor = 0 // the person set or edited this time: anchor on its day
	}
	next, anchor, ok := recur.NextOn(at, d.Repeat, d.TZ, now, anchor, d.Days)
	if !ok {
		return nil
	}
	nextS := next.UTC().Format(time.RFC3339)
	if err := s.serverEdit(unsaid(ctx), d.OwnerID, merge.TypeReminder, d.ID, map[string]json.RawMessage{
		"remind_at": jsonString(nextS),
		"last_due":  jsonString(d.At),
	}); err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO reminder_state(reminder_id,anchor_day,advanced_to) VALUES($1,$2,$3)
ON CONFLICT (reminder_id) DO UPDATE SET anchor_day=$2, advanced_to=$3`, d.ID, anchor, nextS)
	return err
}

// CompleteReminderTask ticks off the task a reminder is for (the notification's
// Done button), with everything that follows (see complete.go).
func (s *Store) CompleteReminderTask(ctx context.Context, userID, reminderID string) error {
	info, err := s.ownReminder(ctx, userID, reminderID, "task_id")
	if err != nil {
		return err
	}
	if info.taskID == "" {
		return ErrNotFound
	}
	return s.CompleteTask(ctx, userID, info.listID, info.taskID)
}

// SetZone records the time zone the person's device is in now. If it changed,
// reminders that follow them are moved so they fire at the same clock time in
// the new zone (a daily 9:00 becomes 9:00 where they are now). Quiet hours use
// the same zone. It reports whether the zone changed.
func (s *Store) SetZone(ctx context.Context, userID, tz string, now time.Time) (bool, error) {
	if !recur.ValidZone(tz) {
		return false, fmt.Errorf("%w: unknown time zone", ErrBadRequest)
	}
	var old string
	err := s.db.QueryRowContext(ctx, `SELECT tz FROM user_settings WHERE user_id=$1`, userID).Scan(&old)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if old == tz {
		return false, nil
	}
	if _, err := s.db.ExecContext(ctx, `
INSERT INTO user_settings(user_id,tz) VALUES($1,$2)
ON CONFLICT (user_id) DO UPDATE SET tz=$2`, userID, tz); err != nil {
		return false, err
	}
	return true, s.rebaseFollowing(ctx, userID, tz, now)
}

// rebaseFollowing re-times the person's pending following reminders for a new zone.
func (s *Store) rebaseFollowing(ctx context.Context, userID, tz string, now time.Time) error {
	rows, err := s.db.QueryContext(ctx, `
SELECT id::text, fields FROM entities
WHERE type='reminder' AND owner_id=$1
  AND COALESCE((fields->'deleted'->>'value')::boolean, false) = false
  AND fields->'tz_mode'->>'value' = 'follow'
  AND COALESCE(fields->'repeat'->>'value','') <> ''`, userID)
	if err != nil {
		return err
	}
	type item struct {
		id     string
		fields map[string]merge.FieldState
	}
	var items []item
	for rows.Next() {
		var it item
		var raw []byte
		if err := rows.Scan(&it.id, &raw); err != nil {
			rows.Close()
			return err
		}
		if err := json.Unmarshal(raw, &it.fields); err != nil {
			rows.Close()
			return err
		}
		items = append(items, it)
	}
	rows.Close()
	for _, it := range items {
		var cur, repeat, wall string
		var days []int
		_ = json.Unmarshal(it.fields["remind_at"].Value, &cur)
		_ = json.Unmarshal(it.fields["repeat"].Value, &repeat)
		_ = json.Unmarshal(it.fields["wall"].Value, &wall)
		_ = json.Unmarshal(it.fields["repeat_days"].Value, &days)
		at, err := time.Parse(time.RFC3339, cur)
		if err != nil || !at.After(now) {
			continue // not pending: the scheduler handles anything already due
		}
		next, ok := recur.NextFloating(repeat, days, wall, tz, now, time.Time{})
		if !ok || next.Equal(at) {
			continue
		}
		if err := s.serverEdit(unsaid(ctx), userID, merge.TypeReminder, it.id, map[string]json.RawMessage{
			"remind_at": jsonString(next.UTC().Format(time.RFC3339)),
		}); err != nil {
			return err
		}
	}
	return nil
}
