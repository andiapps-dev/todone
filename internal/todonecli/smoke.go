package todonecli

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// smoke tries every kind of call the API offers a key, on a list of its own that it deletes at the end, and checks
// the operations it used are all in the server's published description. It is what release.sh runs after a deploy.
func (t *tool) smoke() (result error) {
	c, ctx := t.c, t.ctx
	var steps, failed int
	step := func(name string, f func() error) bool {
		steps++
		if err := f(); err != nil {
			failed++
			fmt.Fprintf(t.out, "✗ %s: %v\n", name, err)
			return false
		}
		fmt.Fprintf(t.out, "✓ %s\n", name)
		return true
	}
	need := func(ok bool, format string, a ...any) error {
		if ok {
			return nil
		}
		return fmt.Errorf(format, a...)
	}

	var listID string
	defer func() { // whatever happened, leave nothing behind
		if listID != "" {
			if _, err := c.Do(ctx, "DELETE", "/api/v1/lists/{id}", []string{listID}, nil, nil); err != nil {
				fmt.Fprintf(t.out, "✗ the scratch list %s could not be deleted: %v\n", listID, err)
				if result == nil {
					result = fmt.Errorf("smoke test: the scratch list was left behind")
				}
			}
		}
	}()

	var spec struct {
		Paths map[string]map[string]any `json:"paths"`
	}
	ok := step("the key works and may write", func() error {
		m, err := c.Me(ctx)
		if err != nil {
			return err
		}
		return need(contains(m.Scopes, "write"), "this key may only %v; the smoke test needs a key that can read and change", m.Scopes)
	})
	ok = ok && step("the server publishes its API description", func() error {
		_, err := c.Do(ctx, "GET", "/api/v1/openapi.json", nil, nil, &spec)
		if err != nil {
			return err
		}
		return need(len(spec.Paths) > 10, "only %d paths in the description", len(spec.Paths))
	})
	if !ok {
		return fmt.Errorf("smoke test stopped: nothing else was tried")
	}

	name := fmt.Sprintf("todone smoke %d", now().Unix())
	key := fmt.Sprintf("smoke-%d", now().UnixNano())
	var task, sub Task
	step("make a scratch list, and a retry makes no second one", func() error {
		var l, again List
		if _, err := c.Do(ctx, "POST", "/api/v1/lists", nil, map[string]any{"name": name}, &l, "Idempotency-Key", key); err != nil {
			return err
		}
		listID = l.ID
		h, err := c.Do(ctx, "POST", "/api/v1/lists", nil, map[string]any{"name": name}, &again, "Idempotency-Key", key)
		if err != nil {
			return err
		}
		return need(again.ID == l.ID && h.Get("Idempotent-Replay") == "true", "the retry gave %q (replay %q), want the same list", again.ID, h.Get("Idempotent-Replay"))
	})
	if listID == "" {
		return fmt.Errorf("smoke test stopped: no list to work in")
	}

	step("add a task with a date, and a retry adds no second one", func() error {
		var err error
		if task, err = c.AddTask(ctx, listID, map[string]any{"title": "Smoke task", "notes": "made by todone smoke", "due": "2999-01-02"}, key); err != nil {
			return err
		}
		h, err := c.Do(ctx, "POST", "/api/v1/lists/{id}/tasks", []string{listID}, map[string]any{"title": "Smoke task", "notes": "made by todone smoke", "due": "2999-01-02"}, &Task{}, "Idempotency-Key", key)
		if err != nil {
			return err
		}
		if err := need(h.Get("Idempotent-Replay") == "true", "a retry was not recognised"); err != nil {
			return err
		}
		// the same key for a different request is refused, not answered with the first one
		_, err = c.Do(ctx, "POST", "/api/v1/lists/{id}/tasks", []string{listID}, map[string]any{"title": "A different task"}, &Task{}, "Idempotency-Key", key)
		if !IsCode(err, "idempotency_mismatch") {
			return fmt.Errorf("the same Idempotency-Key with a different request was not refused: %v", err)
		}
		return need(task.Due != nil && *task.Due == "2999-01-02" && task.Notes != "", "the task came back as %+v", task)
	})
	step("add a subtask", func() error {
		var err error
		sub, err = c.AddSubtask(ctx, task.ID, map[string]any{"title": "Smoke subtask"}, "")
		if err != nil {
			return err
		}
		return need(sub.ParentID != nil && *sub.ParentID == task.ID, "the subtask is not under the task")
	})
	step("read them back, with filters and paging", func() error {
		all, err := c.Tasks(ctx, listID, TaskQuery{})
		if err != nil {
			return err
		}
		if err := need(len(all) == 2, "%d tasks in the list, want 2", len(all)); err != nil {
			return err
		}
		top, err := c.Tasks(ctx, listID, TaskQuery{Parent: "top", Q: "SMOKE"})
		if err != nil {
			return err
		}
		if err := need(len(top) == 1 && top[0].ID == task.ID, "top-level search gave %d", len(top)); err != nil {
			return err
		}
		var page struct {
			Tasks []Task  `json:"tasks"`
			Next  *string `json:"next"`
		}
		if _, err := c.Do(ctx, "GET", "/api/v1/lists/{id}/tasks?limit=1", []string{listID}, nil, &page); err != nil {
			return err
		}
		if err := need(len(page.Tasks) == 1 && page.Next != nil, "a page of 1 gave %d with next=%v", len(page.Tasks), page.Next != nil); err != nil {
			return err
		}
		subs, err := c.Subtasks(ctx, task.ID)
		if err != nil {
			return err
		}
		return need(len(subs) == 1 && subs[0].ID == sub.ID, "subtasks: %d", len(subs))
	})
	step("change it, and a stale If-Match is refused", func() error {
		t1, err := c.Task(ctx, task.ID)
		if err != nil {
			return err
		}
		t2, err := c.Patch(ctx, task.ID, map[string]any{"title": "Smoke task, renamed"}, t1.ETag)
		if err != nil {
			return err
		}
		if err := need(t2.Title == "Smoke task, renamed" && t2.Notes == t1.Notes, "the change was %+v", t2); err != nil {
			return err
		}
		_, err = c.Patch(ctx, task.ID, map[string]any{"title": "too late"}, t1.ETag)
		return need(IsCode(err, "precondition_failed"), "a stale If-Match gave %v", err)
	})
	step("tick it and untick it", func() error {
		d, err := c.Complete(ctx, task.ID)
		if err != nil {
			return err
		}
		u, err := c.Reopen(ctx, task.ID)
		if err != nil {
			return err
		}
		return need(d.Completed && !u.Completed, "completed=%v then %v", d.Completed, u.Completed)
	})
	step("add, read and remove a reminder", func() error {
		var r Reminder
		if _, err := c.Do(ctx, "POST", "/api/v1/tasks/{id}/reminders", []string{task.ID}, map[string]any{"remindAt": "2999-01-02T09:00:00Z"}, &r); err != nil {
			return err
		}
		var list struct {
			Reminders []Reminder `json:"reminders"`
		}
		if _, err := c.Do(ctx, "GET", "/api/v1/tasks/{id}/reminders", []string{task.ID}, nil, &list); err != nil {
			return err
		}
		if err := need(len(list.Reminders) == 1 && list.Reminders[0].ID == r.ID, "%d reminders", len(list.Reminders)); err != nil {
			return err
		}
		if _, err := c.Do(ctx, "DELETE", "/api/v1/reminders/{id}", []string{r.ID}, nil, nil); err != nil {
			return err
		}
		if _, err := c.Do(ctx, "GET", "/api/v1/tasks/{id}/reminders", []string{task.ID}, nil, &list); err != nil {
			return err
		}
		return need(len(list.Reminders) == 0, "the reminder is still there")
	})
	step("history says what happened", func() error {
		var h struct {
			Entries []map[string]any `json:"entries"`
		}
		if _, err := c.Do(ctx, "GET", "/api/v1/tasks/{id}/history", []string{task.ID}, nil, &h); err != nil {
			return err
		}
		return need(len(h.Entries) > 0, "no history for a task that was made, renamed and ticked")
	})
	step("the changes feed follows along", func() error {
		first, err := c.Changes(ctx, "")
		if err != nil {
			return err
		}
		seen := false
		for _, tk := range first.Tasks {
			seen = seen || tk.ID == task.ID
		}
		if err := need(seen && first.Cursor != "", "the new task is not in the changes (seen=%v)", seen); err != nil {
			return err
		}
		if _, err := c.Patch(ctx, task.ID, map[string]any{"important": true}, ""); err != nil {
			return err
		}
		next, err := c.Changes(ctx, first.Cursor)
		if err != nil {
			return err
		}
		return need(len(next.Tasks) == 1 && next.Tasks[0].ID == task.ID && next.Tasks[0].Important, "after one change the feed gave %d tasks", len(next.Tasks))
	})
	step("members, categories, and tasks across lists", func() error {
		var m struct {
			Members []json.RawMessage `json:"members"`
		}
		if _, err := c.Do(ctx, "GET", "/api/v1/lists/{id}/members", []string{listID}, nil, &m); err != nil {
			return err
		}
		var cat struct {
			ID string `json:"id"`
		}
		if _, err := c.Do(ctx, "POST", "/api/v1/lists/{id}/categories", []string{listID}, map[string]any{"name": "Smoke category"}, &cat); err != nil {
			return err
		}
		if _, err := c.Do(ctx, "PATCH", "/api/v1/categories/{id}", []string{cat.ID}, map[string]any{"name": "Renamed"}, &cat); err != nil {
			return err
		}
		if _, err := c.Do(ctx, "DELETE", "/api/v1/categories/{id}", []string{cat.ID}, nil, nil); err != nil {
			return err
		}
		all, err := c.AllTasks(ctx, TaskQuery{Q: "Smoke task"})
		if err != nil {
			return err
		}
		for _, tk := range all {
			if tk.ID == task.ID {
				return nil
			}
		}
		return fmt.Errorf("the task is not among the tasks of every list")
	})
	step("the Trash lists a deleted task and brings it back", func() error {
		if err := c.DeleteTask(ctx, sub.ID); err != nil {
			return err
		}
		tr, err := c.Trash(ctx)
		if err != nil {
			return err
		}
		found := false
		for _, tk := range tr.Tasks {
			found = found || tk.ID == sub.ID
		}
		if err := need(found, "the deleted subtask is not in the Trash"); err != nil {
			return err
		}
		back, err := c.RestoreTask(ctx, sub.ID)
		if err != nil {
			return err
		}
		return need(back.ID == sub.ID, "restored %q, want %q", back.ID, sub.ID)
	})
	step("a key cannot manage keys", func() error {
		_, err := c.Do(ctx, "GET", "/api/v1/keys", nil, nil, nil)
		return need(IsCode(err, "unauthorized"), "listing keys with a key gave %v, want unauthorized", err)
	})
	step("delete, and it is gone", func() error {
		if err := c.DeleteTask(ctx, sub.ID); err != nil {
			return err
		}
		if err := c.DeleteTask(ctx, task.ID); err != nil {
			return err
		}
		_, err := c.Task(ctx, task.ID)
		if err := need(IsCode(err, "not_found"), "a deleted task gave %v, want not_found", err); err != nil {
			return err
		}
		left, err := c.Tasks(ctx, listID, TaskQuery{})
		if err != nil {
			return err
		}
		return need(len(left) == 0, "%d tasks left after deleting both", len(left))
	})
	step("every call made is in the published description", func() error {
		var missing []string
		for op := range c.Used {
			method, path, _ := strings.Cut(op, " ")
			if _, ok := spec.Paths[path][strings.ToLower(method)]; !ok {
				missing = append(missing, op)
			}
		}
		sort.Strings(missing)
		return need(len(missing) == 0, "not described by the server: %s", strings.Join(missing, ", "))
	})

	if failed > 0 {
		return fmt.Errorf("smoke test: %d of %d steps failed", failed, steps)
	}
	fmt.Fprintf(t.out, "all %d steps passed\n", steps)
	return nil
}

func contains(a []string, s string) bool {
	for _, x := range a {
		if x == s {
			return true
		}
	}
	return false
}
