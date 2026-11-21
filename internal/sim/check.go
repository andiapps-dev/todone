package sim

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"todone-web-api/internal/merge"
	"todone-web-api/internal/store"
)

func compact(v json.RawMessage) string {
	var b bytes.Buffer
	if json.Compact(&b, v) != nil {
		return string(v)
	}
	return b.String()
}

type serverRow struct {
	listID string
	fields map[string]merge.FieldState
}

// Verify checks every invariant against the settled state. It returns all
// violations found (plus any raised during the run), empty if the system held.
func (w *World) Verify(ctx context.Context) []string {
	out := w.Violations()
	add := func(format string, a ...any) {
		if len(out) < 40 {
			out = append(out, fmt.Sprintf(format, a...))
		}
	}

	// What the server believes, per user, via the same pull a device uses.
	views := map[string]store.PullResult{}
	union := map[key]serverRow{}
	for _, u := range w.Users {
		pr, err := w.Store.Pull(ctx, u.ID, nil)
		if err != nil {
			add("verify: pull for %s failed: %v", u.Username, err)
			return out
		}
		views[u.ID] = pr
		for _, e := range pr.Entities {
			union[key{e.Type, e.ID}] = serverRow{e.ListID, e.Fields}
		}
	}

	// 1. Convergence + privacy: after healing, each device holds exactly what
	//    the server says its user may see: nothing missing, nothing extra,
	//    nothing stale, nothing from a list it cannot access.
	for _, c := range w.Clients {
		sv := views[c.User.ID]
		visible := map[string]string{}
		for _, l := range sv.Lists {
			visible[l.ID] = l.Role
		}
		for id, role := range c.roles {
			if visible[id] != role {
				add("%s: believes it is %q on list %s but the server says %q", c.Name, role, short(id), visible[id])
			}
		}
		for id, role := range visible {
			if c.roles[id] != role {
				add("%s: server says it is %q on list %s but it believes %q", c.Name, role, short(id), c.roles[id])
			}
		}
		want := map[key]store.EntityOut{}
		for _, e := range sv.Entities {
			want[key{e.Type, e.ID}] = e
		}
		for k, r := range c.rows {
			l := c.listOf[k]
			if visible[l] == "" {
				add("PRIVACY: %s holds %s %s from list %s which user %s cannot access", c.Name, k.typ, short(k.id), short(l), c.User.Username)
				continue
			}
			e, ok := want[k]
			if !ok {
				add("DIVERGED: %s has %s %s that the server does not", c.Name, k.typ, short(k.id))
				continue
			}
			if d := diffFields(r.Fields, e.Fields); d != "" {
				add("DIVERGED: %s differs from server on %s %s: %s", c.Name, k.typ, short(k.id), d)
			}
		}
		for k := range want {
			if c.rows[k] == nil {
				add("DIVERGED: %s is missing %s %s that the server has", c.Name, k.typ, short(k.id))
			}
		}
		if c.pending() != 0 {
			add("%s still has %d unsent changes after healing", c.Name, c.pending())
		}
	}

	// 2. Other people's reminders and list settings never reach a user.
	for _, u := range w.Users {
		for _, e := range views[u.ID].Entities {
			switch e.Type {
			case merge.TypeReminder:
				if e.ID != reminderID(u.ID, mustStr(e.Fields["task_id"].Value)) {
					add("PRIVACY: %s was sent reminder %s that is not theirs", u.Username, short(e.ID))
				}
			case merge.TypeListPref:
				if e.ID != merge.ListPrefID(u.ID, mustStr(e.Fields["list_id"].Value)) {
					add("PRIVACY: %s was sent list settings %s that are not theirs", u.Username, short(e.ID))
				}
			}
		}
	}

	// 3. Structure: nested at most merge.MaxTaskDepth levels, tasks live in their own list, and
	//    parents exist in the same list.
	for k, r := range union {
		if k.typ != merge.TypeTask {
			continue
		}
		if mustStr(r.fields["list_id"].Value) != r.listID {
			add("STRUCTURE: task %s says list %s but is stored in %s", short(k.id), short(mustStr(r.fields["list_id"].Value)), short(r.listID))
		}
		if p := parentID(r.fields); p != "" {
			parent, ok := union[key{merge.TypeTask, p}]
			switch {
			case !ok:
				add("STRUCTURE: subtask %s has a missing parent %s", short(k.id), short(p))
			case parent.listID != r.listID:
				add("STRUCTURE: subtask %s is in a different list from its parent", short(k.id))
			}
			if d := depthIn(union, k); d > merge.MaxTaskDepth {
				add("STRUCTURE: task %s is nested %d levels deep (the limit is %d)", short(k.id), d, merge.MaxTaskDepth)
			}
		}
	}

	// 4. Every acknowledged create exists exactly once on the server.
	w.mu.Lock()
	ledger := make([]*entry, 0, len(w.ledger))
	for _, e := range w.ledger {
		ledger = append(ledger, e)
	}
	w.mu.Unlock()
	seenLost := map[key]bool{}
	for _, e := range ledger {
		k := key{e.typ, e.id}
		if !e.acked || seenLost[k] {
			continue
		}
		if _, ok := union[k]; ok {
			continue
		}
		// Reminders are personal: once their owner loses access to the list,
		// nobody can see them, so "missing" only means something while the
		// owner can still see the task they belong to.
		if merge.Personal(e.typ) && !w.ownerCanStillSee(e, ledger, union, views) {
			continue
		}
		seenLost[k] = true
		add("LOST: acknowledged %s %s is not on the server", e.typ, short(e.id))
	}

	// 5. No edit is silently lost: every acknowledged write that did not
	//    survive was either superseded by a legitimate later write, or is
	//    recorded as a conflict for its author to see.
	recorded := map[string]bool{}
	for _, u := range w.Users {
		cs, err := w.Admin.Conflicts(ctx, u.ID)
		if err != nil {
			add("verify: conflicts for %s: %v", u.Username, err)
			continue
		}
		for _, cf := range cs {
			recorded[cf.EntityID+"/"+cf.Field+"@"+cf.LoserStamp] = true
		}
	}
	byField := map[string][]*entry{}
	for _, e := range ledger {
		if e.acked {
			byField[e.typ+"/"+e.id+"/"+e.field] = append(byField[e.typ+"/"+e.id+"/"+e.field], e)
		}
	}
	for fk, es := range byField {
		sort.Slice(es, func(i, j int) bool { return es[i].stamp < es[j].stamp })
		final := ""
		if row, ok := union[key{es[0].typ, es[0].id}]; ok {
			if f, ok := row.fields[es[0].field]; ok {
				final = compact(f.Value)
			}
		}
		for i, p := range es {
			if p.value == final || recorded[p.id+"/"+p.field+"@"+string(p.stamp)] {
				continue
			}
			// Someone who has since been removed from the list no longer has an
			// inbox for it (it would carry other people's data), so there is no
			// one left to tell.
			if row, ok := union[key{p.typ, p.id}]; ok && !canSeeList(views[p.user], row.listID) {
				continue
			}
			superseded := i == len(es)-1 // the winner needs no excuse
			for _, q := range es[i+1:] {
				if q.node == p.node || q.value == p.value || q.base >= p.stamp {
					superseded = true // replaced by the same device, an equal value, or someone who had seen it
					break
				}
			}
			if !superseded {
				var hist []string
				for _, e := range es {
					hist = append(hist, fmt.Sprintf("{%s=%s stamp=%s base=%s}", e.node, e.value, tail(string(e.stamp)), tail(string(e.base))))
				}
				add("SILENT LOSS: %s=%s written by %s was replaced by concurrent edits without being recorded as a conflict; final=%s; history: %v", fk, p.value, p.node, final, hist)
			}
		}
	}

	return out
}

func diffFields(local, server map[string]merge.FieldState) string {
	var d []string
	for n, s := range server {
		l, ok := local[n]
		switch {
		case !ok:
			d = append(d, fmt.Sprintf("%s missing locally", n))
		case l.Stamp != s.Stamp || compact(l.Value) != compact(s.Value):
			d = append(d, fmt.Sprintf("%s local=%s@%s server=%s@%s", n, compact(l.Value), l.Stamp, compact(s.Value), s.Stamp))
		}
	}
	for n := range local {
		if _, ok := server[n]; !ok {
			d = append(d, fmt.Sprintf("%s only exists locally", n))
		}
	}
	if len(d) == 0 {
		return ""
	}
	sort.Strings(d)
	if len(d) > 3 {
		d = append(d[:3], "...")
	}
	return fmt.Sprint(d)
}

func mustStr(v json.RawMessage) string {
	var s string
	_ = json.Unmarshal(v, &s)
	return s
}

func parentID(f map[string]merge.FieldState) string {
	if p, ok := f["parent_id"]; ok && string(p.Value) != "null" {
		return mustStr(p.Value)
	}
	return ""
}

func tail(s string) string {
	if len(s) > 14 {
		return s[len(s)-14:]
	}
	return s
}

// ownerCanStillSee reports whether the user who wrote a reminder still has
// access to the list its task lives in.
func (w *World) ownerCanStillSee(rem *entry, ledger []*entry, union map[key]serverRow, views map[string]store.PullResult) bool {
	if rem.typ == merge.TypeListPref {
		// List settings name their list directly.
		for _, e := range ledger {
			if e.typ == merge.TypeListPref && e.id == rem.id && e.field == "list_id" {
				listID := mustStr(json.RawMessage(e.value))
				for _, l := range views[rem.user].Lists {
					if l.ID == listID {
						return true
					}
				}
			}
		}
		return false
	}
	var taskID string
	for _, e := range ledger {
		if e.typ == merge.TypeReminder && e.id == rem.id && e.field == "task_id" {
			taskID = mustStr(json.RawMessage(e.value))
			break
		}
	}
	task, ok := union[key{merge.TypeTask, taskID}]
	if !ok {
		return false
	}
	for _, l := range views[rem.user].Lists {
		if l.ID == task.listID {
			return true
		}
	}
	return false
}

func canSeeList(v store.PullResult, listID string) bool {
	for _, l := range v.Lists {
		if l.ID == listID {
			return true
		}
	}
	return false
}

// depthIn is how many levels down a task sits in the server's data: 1 directly in a list, 2 for its subtask.
// A chain that loops, or runs far past any legal depth, stops counting so the check always ends.
func depthIn(union map[key]serverRow, k key) int {
	d := 1
	for r, ok := union[k]; ok && d <= merge.MaxTaskDepth+2; d++ {
		p := parentID(r.fields)
		if p == "" {
			return d
		}
		r, ok = union[key{merge.TypeTask, p}]
	}
	return d
}
