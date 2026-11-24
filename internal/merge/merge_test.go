package merge

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"
	"time"

	"todone-web-api/internal/hlc"
)

var (
	now    = time.UnixMilli(1_800_000_000_000)
	listID = "11111111-1111-4111-8111-111111111111"
	taskID = "22222222-2222-4222-8222-222222222222"
	subID  = "33333333-3333-4333-8333-333333333333"
)

type device struct{ clock *hlc.Clock }

func newDevice(t *testing.T, node string, offset time.Duration) *device {
	t.Helper()
	c, err := hlc.New(node)
	if err != nil {
		t.Fatal(err)
	}
	return &device{clock: c}
}

func jv(v any) json.RawMessage { b, _ := json.Marshal(v); return b }

func (d *device) change(typ, id string, kv ...any) Change {
	c := Change{Type: typ, ID: id, Fields: map[string]FieldState{}}
	for i := 0; i < len(kv); i += 2 {
		c.Fields[kv[i].(string)] = FieldState{Value: jv(kv[i+1]), Stamp: d.clock.Now()}
	}
	return c
}

func newTask(d *device) Change {
	return d.change(TypeTask, taskID, "list_id", listID, "parent_id", nil, "title", "Shoprite", "position", "V")
}

func mustApply(t *testing.T, existing *Row, c Change) Result {
	t.Helper()
	r, err := Apply(existing, c, now)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	return r
}

func val(r Row, f string) string { return string(r.Fields[f].Value) }

func TestCreate(t *testing.T) {
	d := newDevice(t, "a", 0)
	r := mustApply(t, nil, newTask(d))
	if !r.Created || !r.Changed || val(r.Row, "title") != `"Shoprite"` {
		t.Fatalf("bad create: %+v", r)
	}
}

func TestRejects(t *testing.T) {
	d := newDevice(t, "a", 0)
	exist := mustApply(t, nil, newTask(d)).Row
	cases := map[string]struct {
		existing *Row
		change   Change
		want     string
	}{
		"unknown type":      {nil, d.change("widget", taskID, "x", 1), "unknown entity type"},
		"bad id":            {nil, d.change(TypeTask, "not-a-uuid", "title", "x"), "invalid id"},
		"unknown field":     {&exist, d.change(TypeTask, taskID, "owner_id", "x"), "unknown field"},
		"empty":             {&exist, Change{Type: TypeTask, ID: taskID}, "no fields"},
		"empty title":       {&exist, d.change(TypeTask, taskID, "title", ""), "length"},
		"wrong type":        {&exist, d.change(TypeTask, taskID, "completed", "yes"), "true or false"},
		"bad date":          {&exist, d.change(TypeTask, taskID, "due_date", "tomorrow"), "date"},
		"bad position":      {&exist, d.change(TypeTask, taskID, "position", "has space"), "position"},
		"immutable list_id": {&exist, d.change(TypeTask, taskID, "list_id", "44444444-4444-4444-8444-444444444444"), "cannot be changed"},
		"missing required":  {nil, d.change(TypeTask, taskID, "title", "x"), "missing required"},
		"reminder bad time": {nil, d.change(TypeReminder, subID, "task_id", taskID, "remind_at", "5pm"), "RFC 3339"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Apply(c.existing, c.change, now)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("want error containing %q, got %v", c.want, err)
			}
		})
	}
}

func TestRejectedChangeAppliesNothing(t *testing.T) {
	d := newDevice(t, "a", 0)
	exist := mustApply(t, nil, newTask(d)).Row
	bad := d.change(TypeTask, taskID, "title", "Costco", "due_date", "garbage")
	if _, err := Apply(&exist, bad, now); err == nil {
		t.Fatal("expected rejection")
	}
	if val(exist, "title") != `"Shoprite"` {
		t.Fatal("rejected change leaked into the stored row")
	}
}

func TestImmutableSameValueAllowed(t *testing.T) {
	d := newDevice(t, "a", 0)
	exist := mustApply(t, nil, newTask(d)).Row
	mustApply(t, &exist, d.change(TypeTask, taskID, "list_id", listID, "title", "x"))
}

func TestFutureStampRejected(t *testing.T) {
	d := newDevice(t, "a", 0)
	exist := mustApply(t, nil, newTask(d)).Row
	d.clock.Observe(hlc.Stamp(fmt.Sprintf("%013x-0000-zz", now.Add(72*time.Hour).UnixMilli())))
	if _, err := Apply(&exist, d.change(TypeTask, taskID, "title", "x"), now); err == nil {
		t.Fatal("stamp 72h ahead accepted")
	}
}

func TestLaterWriteWinsEarlierLoses(t *testing.T) {
	a, b := newDevice(t, "a", 0), newDevice(t, "b", 0)
	row := mustApply(t, nil, newTask(a)).Row
	early := a.change(TypeTask, taskID, "title", "Early")
	b.clock.Observe(early.Fields["title"].Stamp)
	late := b.change(TypeTask, taskID, "title", "Late")

	r := mustApply(t, &row, late)
	r = mustApply(t, &r.Row, early) // arrives after the later one
	if val(r.Row, "title") != `"Late"` {
		t.Fatalf("title = %s", val(r.Row, "title"))
	}
}

func TestDifferentFieldsBothSurvive(t *testing.T) {
	a, b := newDevice(t, "a", 0), newDevice(t, "b", 0)
	row := mustApply(t, nil, newTask(a)).Row
	r1 := mustApply(t, &row, a.change(TypeTask, taskID, "title", "Costco"))
	r2 := mustApply(t, &r1.Row, b.change(TypeTask, taskID, "due_date", "2026-12-01"))
	if val(r2.Row, "title") != `"Costco"` || val(r2.Row, "due_date") != `"2026-12-01"` {
		t.Fatalf("lost an edit: %+v", r2.Row.Fields)
	}
	if len(r2.Conflicts) != 0 {
		t.Fatalf("edits to different fields are not a conflict: %+v", r2.Conflicts)
	}
}

func TestConcurrentSameFieldIsConflictAndKeepsLoser(t *testing.T) {
	a, b := newDevice(t, "a", 0), newDevice(t, "b", 0)
	row := mustApply(t, nil, newTask(a)).Row
	// Neither has seen the other: truly concurrent.
	fromA := a.change(TypeTask, taskID, "title", "Aldi")
	fromB := b.change(TypeTask, taskID, "title", "Costco")
	winner, loser := fromA, fromB
	if hlc.Compare(fromB.Fields["title"].Stamp, fromA.Fields["title"].Stamp) > 0 {
		winner, loser = fromB, fromA
	}

	r := mustApply(t, &row, winner)
	r = mustApply(t, &r.Row, loser)
	if len(r.Conflicts) != 1 {
		t.Fatalf("want 1 conflict, got %+v", r.Conflicts)
	}
	c := r.Conflicts[0]
	if c.Field != "title" || string(c.Loser.Value) != string(loser.Fields["title"].Value) || string(c.Winner.Value) != string(winner.Fields["title"].Value) {
		t.Fatalf("conflict did not preserve both sides: %+v", c)
	}
}

func TestOwnSupersededEditIsNotAConflict(t *testing.T) {
	a := newDevice(t, "a", 0)
	row := mustApply(t, nil, newTask(a)).Row
	first := a.change(TypeTask, taskID, "title", "One")
	second := a.change(TypeTask, taskID, "title", "Two")
	r := mustApply(t, &row, second)
	r = mustApply(t, &r.Row, first) // retried/late delivery of the same device's older edit
	if len(r.Conflicts) != 0 || val(r.Row, "title") != `"Two"` {
		t.Fatalf("conflicts=%+v title=%s", r.Conflicts, val(r.Row, "title"))
	}
}

func TestConcurrentSameValueIsNotAConflict(t *testing.T) {
	a, b := newDevice(t, "a", 0), newDevice(t, "b", 0)
	row := mustApply(t, nil, newTask(a)).Row
	r := mustApply(t, &row, a.change(TypeTask, taskID, "completed", true))
	r = mustApply(t, &r.Row, b.change(TypeTask, taskID, "completed", true))
	if len(r.Conflicts) != 0 {
		t.Fatalf("both ticked it done; nothing was lost: %+v", r.Conflicts)
	}
}

func TestRetryIsIdempotent(t *testing.T) {
	a := newDevice(t, "a", 0)
	ch := newTask(a)
	r1 := mustApply(t, nil, ch)
	r2 := mustApply(t, &r1.Row, ch)
	if r2.Changed || r2.Created || len(r2.Conflicts) != 0 || !reflect.DeepEqual(r1.Row, r2.Row) {
		t.Fatalf("re-delivery changed state: %+v", r2)
	}
}

func TestApplyDoesNotMutateInput(t *testing.T) {
	a := newDevice(t, "a", 0)
	row := mustApply(t, nil, newTask(a)).Row
	before := val(row, "title")
	mustApply(t, &row, a.change(TypeTask, taskID, "title", "Changed"))
	if val(row, "title") != before {
		t.Fatal("Apply mutated the stored row it was given")
	}
}

func TestDeleteIsARegisterAndCanBeUndone(t *testing.T) {
	a, b := newDevice(t, "a", 0), newDevice(t, "b", 0)
	row := mustApply(t, nil, newTask(a)).Row
	del := a.change(TypeTask, taskID, "deleted", true)
	b.clock.Observe(del.Fields["deleted"].Stamp)
	undo := b.change(TypeTask, taskID, "deleted", false)
	r := mustApply(t, &row, del)
	r = mustApply(t, &r.Row, undo)
	if val(r.Row, "deleted") != "false" {
		t.Fatalf("undelete lost: %s", val(r.Row, "deleted"))
	}
}

func TestReminderIsSchemaValid(t *testing.T) {
	a := newDevice(t, "a", 0)
	r := mustApply(t, nil, a.change(TypeReminder, subID, "task_id", taskID, "remind_at", "2026-12-01T09:00:00-05:00"))
	mustApply(t, &r.Row, a.change(TypeReminder, subID, "remind_at", nil)) // removing a reminder
}

// "On the due day": on_due is a clock time, empty means off, and remind_at is null while the task has no date.
func TestDueDayReminderIsSchemaValid(t *testing.T) {
	a := newDevice(t, "a", 0)
	r := mustApply(t, nil, a.change(TypeReminder, subID, "task_id", taskID, "remind_at", "2026-12-01T12:00:00Z", "on_due", "07:00"))
	r = mustApply(t, &r.Row, a.change(TypeReminder, subID, "remind_at", nil)) // the task lost its date: it waits
	r = mustApply(t, &r.Row, a.change(TypeReminder, subID, "remind_at", "2026-12-02T12:00:00Z"))
	mustApply(t, &r.Row, a.change(TypeReminder, subID, "on_due", "")) // turned back into an ordinary reminder
	for _, bad := range []any{"7am", "25:00", "07:60", "7:00", 700, true} {
		if _, err := Apply(nil, a.change(TypeReminder, subID, "task_id", taskID, "on_due", bad), now); err == nil {
			t.Errorf("on_due %v was accepted", bad)
		}
	}
	if _, err := Apply(nil, a.change(TypeTask, taskID, "list_id", listID, "title", "x", "position", "V", "on_due", "07:00"), now); err == nil {
		t.Error("a task accepted on_due")
	}
}

// Convergence: whatever order changes arrive in, however many times, every
// replica ends in the same state. This is the property the whole sync design
// rests on.
func TestReplicasConverge(t *testing.T) {
	for seed := int64(1); seed <= 200; seed++ {
		r := rand.New(rand.NewSource(seed))
		devs := []*device{newDevice(t, "a", 0), newDevice(t, "b", 0), newDevice(t, "c", 0)}

		var all []Change
		all = append(all, newTask(devs[0]))
		titles := []string{"Milk", "Eggs", "Bread", "Rice"}
		for i := 0; i < 40; i++ {
			d := devs[r.Intn(len(devs))]
			// Sometimes a device first "syncs" and sees what others wrote.
			if r.Intn(3) == 0 && len(all) > 0 {
				for _, f := range all[r.Intn(len(all))].Fields {
					d.clock.Observe(f.Stamp)
				}
			}
			switch r.Intn(4) {
			case 0:
				all = append(all, d.change(TypeTask, taskID, "title", titles[r.Intn(len(titles))]))
			case 1:
				all = append(all, d.change(TypeTask, taskID, "completed", r.Intn(2) == 0))
			case 2:
				all = append(all, d.change(TypeTask, taskID, "due_date", fmt.Sprintf("2026-12-%02d", 1+r.Intn(28))))
			default:
				all = append(all, d.change(TypeTask, taskID, "position", string("ABCDEF"[r.Intn(6)])))
			}
		}

		// Three replicas, each receiving every change, in a different random
		// order, with random duplicate deliveries mixed in.
		// The create always reaches a replica first: other devices only learn
		// a task exists from the server, and a device's own queue sends the
		// create before its edits. Everything after it arrives in any order.
		final := make([]*Row, 3)
		for i := range final {
			res, err := Apply(nil, all[0], now)
			if err != nil {
				t.Fatalf("seed %d: create: %v", seed, err)
			}
			row := res.Row
			final[i] = &row
			order := r.Perm(len(all) - 1)
			for _, idx := range order {
				idx++
				n := 1 + r.Intn(2)
				for ; n > 0; n-- {
					res, err := Apply(final[i], all[idx], now)
					if err != nil {
						t.Fatalf("seed %d: %v", seed, err)
					}
					row := res.Row
					final[i] = &row
				}
			}
		}
		for i := 1; i < len(final); i++ {
			if !reflect.DeepEqual(final[0].Fields, final[i].Fields) {
				t.Fatalf("seed %d: replicas diverged\n  0: %+v\n  %d: %+v", seed, final[0].Fields, i, final[i].Fields)
			}
		}
	}
}

// changeWithBase is a change whose author was looking at `base` when editing.
func changeWithBase(d *device, base hlc.Stamp, field string, v any) Change {
	c := d.change(TypeTask, taskID, field, v)
	f := c.Fields[field]
	f.Base = base
	c.Fields[field] = f
	return c
}

// The bug the multi-user simulation motivated: a stale write arrives FIRST,
// then a concurrent write from a device that never saw it replaces it. The
// replaced value must be recorded as a conflict, not silently lost.
func TestOverwritingAnUnseenValueIsAConflict(t *testing.T) {
	a, b := newDevice(t, "a", 0), newDevice(t, "b", 0)
	row := mustApply(t, nil, newTask(a)).Row
	seen := row.Fields["title"].Stamp // both devices pulled this version...
	a.clock.Observe(seen)
	b.clock.Observe(seen) // ...so their next edits sort after it

	pizza := changeWithBase(a, seen, "title", "Pizza")
	tacos := changeWithBase(b, seen, "title", "Tacos") // neither saw the other's edit
	// Deliver the lower-stamped one first so the second REPLACES it.
	lower, higher := pizza, tacos
	if hlc.Compare(tacos.Fields["title"].Stamp, pizza.Fields["title"].Stamp) < 0 {
		lower, higher = tacos, pizza
	}
	r := mustApply(t, &row, lower)
	if len(r.Conflicts) != 0 {
		t.Fatalf("first edit is not a conflict: %+v", r.Conflicts)
	}
	r = mustApply(t, &r.Row, higher)

	if len(r.Conflicts) != 1 {
		t.Fatalf("want 1 conflict, got %+v", r.Conflicts)
	}
	c := r.Conflicts[0]
	if string(c.Loser.Value) != string(lower.Fields["title"].Value) || string(c.Winner.Value) != string(higher.Fields["title"].Value) {
		t.Fatalf("wrong sides recorded: %+v", c)
	}
}

func TestOverwritingAValueYouHadSeenIsNotAConflict(t *testing.T) {
	a, b := newDevice(t, "a", 0), newDevice(t, "b", 0)
	row := mustApply(t, nil, newTask(a)).Row
	pizza := changeWithBase(a, row.Fields["title"].Stamp, "title", "Pizza")
	r := mustApply(t, &row, pizza)
	b.clock.Observe(pizza.Fields["title"].Stamp)
	// b pulled Pizza, then edited it: a normal sequential change.
	tacos := changeWithBase(b, pizza.Fields["title"].Stamp, "title", "Tacos")
	r = mustApply(t, &r.Row, tacos)
	if len(r.Conflicts) != 0 || val(r.Row, "title") != `"Tacos"` {
		t.Fatalf("sequential edit flagged: %+v", r.Conflicts)
	}
}

func TestBaseIsNeverStored(t *testing.T) {
	a := newDevice(t, "a", 0)
	row := mustApply(t, nil, newTask(a)).Row
	r := mustApply(t, &row, changeWithBase(a, row.Fields["title"].Stamp, "title", "X"))
	if r.Row.Fields["title"].Base != "" {
		t.Fatal("base leaked into stored state")
	}
	if _, err := Apply(&row, changeWithBase(a, "garbage", "title", "Y"), now); err == nil {
		t.Fatal("malformed base accepted")
	}
}

// Two devices each set a field that had no value yet. Neither had seen
// anything, so the second to arrive replaces the first unseen: a conflict.
func TestTwoDevicesFillingAnEmptyFieldConflict(t *testing.T) {
	a, b := newDevice(t, "a", 0), newDevice(t, "b", 0)
	row := mustApply(t, nil, newTask(a)).Row // no due_date yet
	first := a.change(TypeTask, taskID, "due_date", "2026-12-03")
	second := b.change(TypeTask, taskID, "due_date", nil)
	if hlc.Compare(second.Fields["due_date"].Stamp, first.Fields["due_date"].Stamp) < 0 {
		first, second = second, first
	}
	r := mustApply(t, &row, first)
	r = mustApply(t, &r.Row, second)
	if len(r.Conflicts) != 1 || string(r.Conflicts[0].Loser.Value) != string(first.Fields["due_date"].Value) {
		t.Fatalf("want the first value recorded as the loser, got %+v", r.Conflicts)
	}
}

func TestCreatingAFieldOnceIsNotAConflict(t *testing.T) {
	a := newDevice(t, "a", 0)
	row := mustApply(t, nil, newTask(a)).Row
	r := mustApply(t, &row, a.change(TypeTask, taskID, "due_date", "2026-12-03"))
	if len(r.Conflicts) != 0 {
		t.Fatalf("first write to an empty field flagged: %+v", r.Conflicts)
	}
}

// encoding/json accepts null for a plain string or bool, so without care the
// server would store `completed: null`, `deleted: null` or `description: null`
// (found by the TypeScript conformance vectors). Only genuinely nullable
// fields may be null.
func TestNullIsRejectedWhereNotAllowed(t *testing.T) {
	d := newDevice(t, "a", 0)
	exist := mustApply(t, nil, newTask(d)).Row
	for _, f := range []string{"completed", "deleted", "description", "title", "position"} {
		if _, err := Apply(&exist, d.change(TypeTask, taskID, f, nil), now); err == nil {
			t.Errorf("%s: null accepted", f)
		}
	}
	if _, err := Apply(nil, d.change(TypeList, listID, "name", nil), now); err == nil {
		t.Error("list name: null accepted")
	}
	// Nullable fields still accept it.
	for _, f := range []string{"due_date"} {
		if _, err := Apply(&exist, d.change(TypeTask, taskID, f, nil), now); err != nil {
			t.Errorf("%s: null rejected: %v", f, err)
		}
	}
	if _, err := Apply(nil, d.change(TypeReminder, subID, "task_id", taskID, "remind_at", nil), now); err != nil {
		t.Errorf("remind_at: null rejected: %v", err)
	}
}
