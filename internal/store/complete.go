package store

// Ticking a task off from the server: the Done button on a reminder notification, where no app is running to do it.
// The app applies these rules itself when a person ticks (engine.complete in web/src/lib/engine.ts), and the two are
// held together by the same scenarios, web/testdata/complete-cases.json, run by both sides' tests.
//
//   - a repeating task is not finished: it moves to its next due date, its subtasks are unticked for the next round,
//     and the person's own reminders move with it
//   - any other task is ticked along with everything under it
//   - ticking the last open subtask finishes the task above it, and so on up; a repeating parent moves on instead,
//     and nothing above it changes

import (
	"context"
	"encoding/json"
	"math"
	"strconv"
	"time"

	"todone-web-api/internal/merge"
	"todone-web-api/internal/recur"
)

type tickTask struct {
	id, parent            string
	completed, deleted    bool
	repeat, due, lastDone string
	until                 string // the last day a repeat may fall on, "" for no end
	every                 int
	days                  []int
	fields                map[string]merge.FieldState
	changed               map[string]json.RawMessage
}

type tickPlan struct {
	s     *Store
	tasks map[string]*tickTask
	kids  map[string][]string
	loc   *time.Location
	today string
	moved []move // repeating tasks that moved on, whose reminders follow
}

type move struct{ taskID, was, next string }

func (p *tickPlan) set(t *tickTask, field string, v any) {
	raw, _ := json.Marshal(v)
	if t.changed == nil {
		t.changed = map[string]json.RawMessage{}
	}
	t.changed[field] = raw
}

// below is every live task nested under id, at any depth.
func (p *tickPlan) below(id string) []*tickTask {
	var out []*tickTask
	seen := map[string]bool{id: true}
	for queue := []string{id}; len(queue) > 0; queue = queue[1:] {
		for _, k := range p.kids[queue[0]] {
			if t := p.tasks[k]; t != nil && !t.deleted && !seen[k] {
				seen[k] = true
				out = append(out, t)
				queue = append(queue, k)
			}
		}
	}
	return out
}

func (p *tickPlan) hasOpenChild(id string) bool {
	for _, k := range p.kids[id] {
		if t := p.tasks[k]; t != nil && !t.deleted && !t.completed {
			return true
		}
	}
	return false
}

// finish ticks one task, or moves a repeating one on (reporting that it did).
func (p *tickPlan) finish(t *tickTask) (movedOn bool) {
	if t.repeat != "" && !t.completed {
		if next, ok := recur.NextDueUntil(t.due, t.repeat, t.every, t.days, t.until, p.today); ok {
			was := t.due
			if was == "" {
				was = p.today
			}
			t.due, t.lastDone = next, p.today
			p.set(t, "due_date", next)
			p.set(t, "last_done", p.today)
			p.set(t, "completed", false)
			for _, s := range p.below(t.id) {
				if s.completed {
					s.completed = false
					p.set(s, "completed", false)
				}
			}
			p.moved = append(p.moved, move{t.id, was, next})
			return true
		}
	}
	t.completed = true
	p.set(t, "completed", true)
	return false
}

// tick applies the rules to the task a person pressed Done for.
func (p *tickPlan) tick(id string) {
	t := p.tasks[id]
	if t == nil || t.deleted || t.completed {
		return
	}
	// A repeating task done today has already moved on: this is the same notification's button on another device,
	// and moving it again would skip a turn.
	if t.repeat != "" && t.lastDone == p.today {
		return
	}
	if p.finish(t) {
		return
	}
	for _, s := range p.below(id) {
		if !s.completed {
			s.completed = true
			p.set(s, "completed", true)
		}
	}
	for cur := t; cur.parent != ""; {
		parent := p.tasks[cur.parent]
		if parent == nil || parent.deleted {
			return
		}
		if !parent.completed {
			if p.hasOpenChild(parent.id) || p.finish(parent) {
				return
			}
		}
		cur = parent
	}
}

// CompleteTask ticks a task off for a person, with everything that follows from it.
func (s *Store) CompleteTask(ctx context.Context, userID, listID, taskID string) error {
	loc := s.zoneFor(ctx, userID, "")
	p := &tickPlan{s: s, tasks: map[string]*tickTask{}, kids: map[string][]string{}, loc: loc, today: s.now().In(loc).Format("2006-01-02")}
	rows, err := s.db.QueryContext(ctx, `SELECT id::text, fields FROM entities WHERE type='task' AND list_id=$1`, listID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		t := &tickTask{}
		var raw []byte
		if err := rows.Scan(&t.id, &raw); err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &t.fields); err != nil {
			return err
		}
		read := func(name string, into any) { _ = json.Unmarshal(t.fields[name].Value, into) } // absent or null: the zero value
		read("parent_id", &t.parent)
		read("completed", &t.completed)
		read("deleted", &t.deleted)
		read("repeat", &t.repeat)
		read("repeat_every", &t.every)
		read("repeat_days", &t.days)
		read("repeat_until", &t.until)
		read("due_date", &t.due)
		read("last_done", &t.lastDone)
		p.tasks[t.id] = t
		p.kids[t.parent] = append(p.kids[t.parent], t.id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if p.tasks[taskID] == nil {
		return ErrNotFound
	}
	p.tick(taskID)

	var changes []merge.Change
	for _, t := range p.tasks {
		if len(t.changed) == 0 {
			continue
		}
		changes = append(changes, merge.Change{Type: merge.TypeTask, ID: t.id, Fields: s.over(t.fields, t.changed)})
	}
	if len(changes) == 0 {
		return nil
	}
	// The tasks first: someone who may not tick them must not have their reminders moved either.
	if err := s.serverWrite(ctx, userID, changes); err != nil {
		return err
	}
	var reminders []merge.Change
	for _, m := range p.moved {
		cs, err := s.moveReminders(ctx, userID, m, loc)
		if err != nil {
			return err
		}
		reminders = append(reminders, cs...)
	}
	if len(reminders) == 0 {
		return nil
	}
	return s.serverWrite(ctx, userID, reminders)
}

// over stamps new values to win over the ones they replace, naming those as their base so no conflict is recorded.
func (s *Store) over(old map[string]merge.FieldState, kv map[string]json.RawMessage) map[string]merge.FieldState {
	out := map[string]merge.FieldState{}
	for name, v := range kv {
		prev := string(old[name].Stamp)
		out[name] = merge.FieldState{Value: v, Stamp: merge.Stamp(s.stampAfter(prev)), Base: merge.Stamp(prev)}
	}
	return out
}

// moveReminders carries a person's own reminders (those they set for themselves, and those set for them) on a repeating task to its next turn: one set for "the due day"
// follows the new date; another one-off moves on by as many days as the due date did. A repeating reminder keeps its
// own schedule.
func (s *Store) moveReminders(ctx context.Context, userID string, m move, loc *time.Location) ([]merge.Change, error) {
	was, err1 := time.Parse("2006-01-02", m.was)
	next, err2 := time.Parse("2006-01-02", m.next)
	if err1 != nil || err2 != nil {
		return nil, nil
	}
	shift := int(math.Round(next.Sub(was).Hours() / 24))
	rows, err := s.db.QueryContext(ctx, `SELECT id::text, fields FROM entities
WHERE type='reminder' AND fields->'task_id'->>'value' = $2
  AND ((owner_id=$1 AND COALESCE(fields->'for_user'->>'value','') = '') OR fields->'for_user'->>'value' = $1::text)
  AND COALESCE((fields->'deleted'->>'value')::boolean, false) = false`, userID, m.taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []merge.Change
	for rows.Next() {
		var id string
		var raw []byte
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		fields := map[string]merge.FieldState{}
		if err := json.Unmarshal(raw, &fields); err != nil {
			return nil, err
		}
		var at, repeat, onDue string
		_ = json.Unmarshal(fields["remind_at"].Value, &at)
		_ = json.Unmarshal(fields["repeat"].Value, &repeat)
		_ = json.Unmarshal(fields["on_due"].Value, &onDue)
		var to time.Time
		switch {
		case onDue != "":
			if len(onDue) != 5 {
				continue
			}
			h, e1 := strconv.Atoi(onDue[:2])
			min, e2 := strconv.Atoi(onDue[3:])
			if e1 != nil || e2 != nil {
				continue
			}
			to = time.Date(next.Year(), next.Month(), next.Day(), h, min, 0, 0, loc)
		case repeat == "" && shift > 0:
			old, err := time.Parse(time.RFC3339, at)
			if err != nil {
				continue
			}
			to = old.In(loc).AddDate(0, 0, shift) // calendar days where the person is, so 7 pm stays 7 pm
		default:
			continue
		}
		value := to.UTC().Format(time.RFC3339)
		if value == at {
			continue
		}
		out = append(out, merge.Change{Type: merge.TypeReminder, ID: id, Fields: s.over(fields, map[string]json.RawMessage{"remind_at": jsonString(value)})})
	}
	return out, rows.Err()
}
