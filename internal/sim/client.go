package sim

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"sort"
	"time"

	"todone-web-api/internal/fracindex"
	"todone-web-api/internal/hlc"
	"todone-web-api/internal/merge"
	"todone-web-api/internal/store"
)

type key struct{ typ, id string }

// queued is one pending change in a device's outbox.
type queued struct {
	ch   merge.Change
	list string
	// adversary is non-empty for a deliberately illegal change; the world then
	// expects the server to reject it.
	adversary string
}

// Client models one device: what the PWA must do. Everything it does locally
// works offline; Sync is the only thing that touches the network.
type Client struct {
	W      *World
	Name   string
	User   store.User
	Node   string
	Online bool

	srv   Server
	clock *hlc.Clock
	skew  time.Duration
	rng   *rand.Rand

	rows    map[key]*merge.Row
	listOf  map[key]string
	roles   map[string]string
	cursors map[string]int64
	queue   []queued
	dirty   map[string]bool

	Pushes, Pulls, Rejected, Failed int
}

func newClient(w *World, name string, u store.User, srv Server, seed int64, skew time.Duration) *Client {
	c := &Client{
		W: w, Name: name, User: u, Node: name, Online: true, srv: srv,
		skew: skew, rng: rand.New(rand.NewSource(seed)),
		rows: map[key]*merge.Row{}, listOf: map[key]string{}, roles: map[string]string{},
		cursors: map[string]int64{}, dirty: map[string]bool{},
	}
	clk, err := hlc.NewWithNow(name, func() time.Time { return w.virtualNow().Add(skew) })
	if err != nil {
		panic(err)
	}
	c.clock = clk
	return c
}

func jv(v any) json.RawMessage { b, _ := json.Marshal(v); return b }

func (c *Client) now() time.Time { return c.W.virtualNow().Add(c.skew) }

// ---- local reads (what the UI would show) ----

func str(r *merge.Row, f string) string {
	var s string
	if fs, ok := r.Fields[f]; ok {
		_ = json.Unmarshal(fs.Value, &s)
	}
	return s
}
func flag(r *merge.Row, f string) bool {
	var b bool
	if fs, ok := r.Fields[f]; ok {
		_ = json.Unmarshal(fs.Value, &b)
	}
	return b
}
func parentOf(r *merge.Row) string {
	if fs, ok := r.Fields["parent_id"]; ok && string(fs.Value) != "null" {
		return str(r, "parent_id")
	}
	return ""
}

// Tasks returns a list's live tasks under parent ("" = top level), in
// display order: position, then id (the deterministic tiebreak).
func (c *Client) Tasks(listID, parent string) []*merge.Row {
	var out []*merge.Row
	for k, r := range c.rows {
		if k.typ != merge.TypeTask || c.listOf[k] != listID || flag(r, "deleted") || parentOf(r) != parent {
			continue
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		pi, pj := str(out[i], "position"), str(out[j], "position")
		if pi != pj {
			return pi < pj
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// AllTasks returns every task of a list this device can see, at any depth, parents before their children. A
// deleted task hides everything nested under it, as in the app.
func (c *Client) AllTasks(listID string) []*merge.Row {
	var out []*merge.Row
	var walk func(parent string)
	walk = func(parent string) {
		for _, r := range c.Tasks(listID, parent) {
			out = append(out, r)
			walk(r.ID)
		}
	}
	walk("")
	return out
}

// Depth is how deep a task sits: 1 directly in its list, 2 for its subtask, and so on (from the rows this
// device holds; a missing parent ends the count).
func (c *Client) Depth(r *merge.Row) int {
	d := 1
	for p := parentOf(r); p != "" && d <= merge.MaxTaskDepth+1; p = parentOf(r) {
		next := c.rows[key{merge.TypeTask, p}]
		if next == nil {
			break
		}
		r = next
		d++
	}
	return d
}

// Lists returns ids of lists this device can see and that are not deleted.
func (c *Client) Lists() []string {
	var out []string
	for id := range c.roles {
		if r := c.rows[key{merge.TypeList, id}]; r != nil && !flag(r, "deleted") {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

func (c *Client) editable(listID string) bool {
	r := c.roles[listID]
	return r == "owner" || r == "editor"
}

// operates reports whether this person is an operator of the list: they act on its tasks but cannot add or restructure.
func (c *Client) operates(listID string) bool { return c.roles[listID] == "operator" }

// ---- local writes (work offline) ----

// mk builds a change, stamping each field and recording which version of the
// field the user was looking at (Base), exactly as the real client must.
func (c *Client) mk(typ, id string, kv ...any) merge.Change {
	row := c.rows[key{typ, id}]
	ch := merge.Change{Type: typ, ID: id, Fields: map[string]merge.FieldState{}}
	for i := 0; i < len(kv); i += 2 {
		name := kv[i].(string)
		fs := merge.FieldState{Value: jv(kv[i+1]), Stamp: c.clock.Now()}
		if row != nil {
			if cur, ok := row.Fields[name]; ok {
				fs.Base = cur.Stamp
			}
		}
		ch.Fields[name] = fs
		c.W.ledgerAdd(c, typ, id, name, fs)
	}
	return ch
}

// commit applies a change to the local database immediately (optimistic) and
// queues it for the server.
func (c *Client) commit(ch merge.Change, list string) {
	if !c.applyLocal(ch, list) {
		return
	}
	c.queue = append(c.queue, queued{ch: ch, list: list})
}

func (c *Client) applyLocal(ch merge.Change, list string) bool {
	k := key{ch.Type, ch.ID}
	res, err := merge.Apply(c.rows[k], ch, c.now())
	if err != nil {
		c.W.violate("%s: client built an invalid change %s %s: %v", c.Name, ch.Type, ch.ID, err)
		return false
	}
	row := res.Row
	c.rows[k] = &row
	c.listOf[k] = list
	return true
}

func (c *Client) NewList(name string) string {
	id := c.W.newID()
	c.W.registerList(id, c.User.ID)
	c.roles[id] = "owner"
	c.commit(c.mk(merge.TypeList, id, "name", name), id)
	return id
}

func (c *Client) positionAt(listID, parent string, idx int, exclude string) (string, bool) {
	var sib []*merge.Row
	for _, r := range c.Tasks(listID, parent) {
		if r.ID != exclude {
			sib = append(sib, r)
		}
	}
	if idx < 0 || idx > len(sib) {
		idx = len(sib)
	}
	a, b := "", ""
	if idx > 0 {
		a = str(sib[idx-1], "position")
	}
	if idx < len(sib) {
		b = str(sib[idx], "position")
	}
	p, err := fracindex.Between(a, b)
	if err != nil { // duplicate positions from a collision: no room to insert here
		return "", false
	}
	return p, true
}

func (c *Client) AddTask(listID, parent, title string, idx int) (string, bool) {
	pos, ok := c.positionAt(listID, parent, idx, "")
	if !ok {
		return "", false
	}
	id := c.W.newID()
	var p any
	if parent != "" {
		p = parent
	}
	c.W.noteTask(listID, id)
	c.commit(c.mk(merge.TypeTask, id, "list_id", listID, "parent_id", p, "title", title, "position", pos), listID)
	return id, true
}

func (c *Client) Set(typ, id, listID string, kv ...any) {
	c.commit(c.mk(typ, id, kv...), listID)
}

func (c *Client) Reorder(listID string, r *merge.Row, idx int) bool {
	pos, ok := c.positionAt(listID, parentOf(r), idx, r.ID)
	if !ok {
		return false
	}
	c.Set(merge.TypeTask, r.ID, listID, "position", pos)
	return true
}

// SetAll sets completed on every subtask of a parent (bulk check/uncheck) and
// returns an undo that restores each one's previous value.
func (c *Client) SetAll(listID, parent string, done bool) (undo func()) {
	prev := map[string]bool{}
	for _, r := range c.Tasks(listID, parent) {
		if flag(r, "completed") != done {
			prev[r.ID] = flag(r, "completed")
			c.Set(merge.TypeTask, r.ID, listID, "completed", done)
		}
	}
	return func() {
		for id, was := range prev {
			if r := c.rows[key{merge.TypeTask, id}]; r != nil {
				c.Set(merge.TypeTask, id, listID, "completed", was)
			}
		}
	}
}

// ---- sync ----

func (c *Client) pending() int { return len(c.queue) }

// Sync pushes the outbox then pulls. A network error leaves the outbox
// intact; the retry is safe because every change is idempotent.
func (c *Client) Sync(ctx context.Context) error {
	if !c.Online {
		return errNetwork
	}
	if len(c.queue) > 0 {
		batch := append([]queued(nil), c.queue...)
		changes := make([]merge.Change, len(batch))
		forbidden := make([]string, len(batch))
		for i, q := range batch {
			changes[i] = q.ch
			forbidden[i] = c.W.mustReject(c, q)
		}
		c.Pushes++
		res, err := c.srv.Push(ctx, c.User.ID, changes)
		if err != nil {
			c.Failed++
			return err
		}
		if len(res) != len(batch) {
			c.W.violate("%s: push returned %d results for %d changes", c.Name, len(res), len(batch))
			return nil
		}
		for i, q := range batch {
			if res[i].OK {
				c.W.ledgerAck(q.ch)
				if q.ch.Type == merge.TypeList {
					c.W.listOnServer(q.ch.ID)
				}
				if forbidden[i] != "" {
					c.W.violate("%s: server ACCEPTED a forbidden change (%s): %s %s", c.Name, forbidden[i], q.ch.Type, q.ch.ID)
				}
			} else {
				c.Rejected++
				c.W.logf("%s: server rejected %s %s: %s", c.Name, q.ch.Type, q.ch.ID, res[i].Error)
				// A legitimate change by someone who has the right to make it
				// must never be refused; refusing it silently discards work.
				if q.adversary == "" && c.W.mayWriteChange(c.User.ID, q.list, q.ch) && !c.reminderOfUnsavedTask(q.ch) {
					c.W.violate("%s: a LEGITIMATE change was rejected: %s %s: %s", c.Name, q.ch.Type, q.ch.ID, res[i].Error)
				}
				if q.list != "" {
					c.dirty[q.list] = true
				}
			}
		}
		c.queue = c.queue[len(batch):]
	}

	// A rejected change means the local copy of that list may hold edits the
	// server refused. Drop it and refetch; unsent edits are re-applied below.
	// Reset the cursor to 0 (refetch the whole list) but never delete it: the
	// server announces "you lost access" only for lists the client reports
	// holding, so omitting a held list means never hearing it was unshared.
	for l := range c.dirty {
		c.dropRows(l)
		c.cursors[l] = 0
	}

	c.Pulls++
	cur := make(map[string]int64, len(c.cursors))
	for k, v := range c.cursors {
		cur[k] = v
	}
	pr, err := c.srv.Pull(ctx, c.User.ID, cur)
	if err != nil {
		c.Failed++
		return err
	}
	c.ingest(pr)

	for l := range c.dirty {
		for _, q := range c.queue {
			if q.list == l && q.adversary == "" {
				c.applyLocal(q.ch, l)
			}
		}
		delete(c.dirty, l)
	}
	return nil
}

func (c *Client) dropRows(listID string) {
	for k, l := range c.listOf {
		if l == listID {
			delete(c.rows, k)
			delete(c.listOf, k)
		}
	}
}

func (c *Client) ingest(pr store.PullResult) {
	// Privacy is checked live, on every response, against the authoritative
	// sharing record, so a leak is caught even if the devices never settle.
	visible := map[string]bool{}
	for _, l := range pr.Lists {
		visible[l.ID] = true
		if want := c.W.role(c.User.ID, l.ID); want != l.Role {
			c.W.violate("PRIVACY: %s was sent list %s as %q but its user's role is %q", c.Name, short(l.ID), l.Role, want)
		}
	}
	for _, e := range pr.Entities {
		if !visible[e.ListID] {
			c.W.violate("PRIVACY: %s was sent %s %s from list %s it has no access to", c.Name, e.Type, short(e.ID), short(e.ListID))
		}
	}
	for _, e := range pr.Entities {
		for _, f := range e.Fields {
			c.clock.Observe(f.Stamp) // anything we write next sorts after what we've seen
		}
		k := key{e.Type, e.ID}
		res, err := merge.Apply(c.rows[k], merge.Change{Type: e.Type, ID: e.ID, Fields: e.Fields}, c.now())
		if err != nil {
			c.W.violate("%s: could not merge server row %s %s: %v", c.Name, e.Type, e.ID, err)
			continue
		}
		row := res.Row
		c.rows[k] = &row
		c.listOf[k] = e.ListID
	}
	for _, l := range pr.Lists {
		c.roles[l.ID] = l.Role
		c.cursors[l.ID] = l.Version
	}
	for _, id := range pr.Removed {
		c.dropRows(id)
		delete(c.roles, id)
		delete(c.cursors, id)
		var kept []queued
		for _, q := range c.queue {
			if q.list != id {
				kept = append(kept, q)
			}
		}
		c.queue = kept
	}
}

// Snapshot is a stable fingerprint of local state, used to detect quiescence.
func (c *Client) Snapshot() string {
	keys := make([]string, 0, len(c.rows))
	for k, r := range c.rows {
		var fs []string
		for n, f := range r.Fields {
			fs = append(fs, fmt.Sprintf("%s=%s@%s", n, f.Value, f.Stamp))
		}
		sort.Strings(fs)
		keys = append(keys, fmt.Sprintf("%s/%s:%v", k.typ, k.id, fs))
	}
	sort.Strings(keys)
	return fmt.Sprint(keys, c.queue)
}

// reminderOfUnsavedTask reports whether ch is a reminder for a task the server never accepted (it was refused, say
// because the person lost their write access before it synced). Refusing that reminder is right: there is nothing
// for it to remind about, and it is not lost work.
func (c *Client) reminderOfUnsavedTask(ch merge.Change) bool {
	if ch.Type != merge.TypeReminder {
		return false
	}
	r := c.rows[key{merge.TypeReminder, ch.ID}]
	if r == nil {
		return false
	}
	var task string
	_ = json.Unmarshal(r.Fields["task_id"].Value, &task)
	c.W.mu.Lock()
	defer c.W.mu.Unlock()
	return task != "" && !c.W.onServer[key{merge.TypeTask, task}]
}
