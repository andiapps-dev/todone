package sim

import (
	"context"
	"fmt"
	"math/rand"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"todone-web-api/internal/hlc"
	"todone-web-api/internal/merge"
	"todone-web-api/internal/recur"
	"todone-web-api/internal/store"
)

type Config struct {
	Seed  int64
	Users int // default 3; user 0 gets two devices
	Steps int // default 150

	Faults      bool // lossy network (lost requests and responses)
	Adversarial bool // devices that try forbidden things
	Share       bool // owners share/unshare/leave during the run (sequential mode only)
	Deep        bool // mostly nest tasks, so trees reach the nesting limit within a short run

	// Wrap lets a test interpose a broken server to prove the checks catch it.
	Wrap func(Server) Server
	// WrapAdmin does the same for the sharing/conflict surface.
	WrapAdmin func(Admin) Admin

	// NewServer / NewAdmin replace the in-process store with another transport
	// (the HTTP API). NewServer is called once per device's user; NewAdmin once
	// with every user.
	NewServer func(store.User) Server
	NewAdmin  func([]store.User) Admin
}

type listInfo struct {
	owner    string
	members  map[string]string // user id -> editor|viewer
	onServer bool
	tasks    []string
}

type entry struct {
	typ, id, field string
	stamp, base    hlc.Stamp
	value          string
	node, user     string
	acked          bool
}

// World owns the users, devices, and the authoritative record of who may do
// what (which the invariants compare the server against).
type World struct {
	Cfg     Config
	Store   *store.Store
	Admin   Admin
	Users   []store.User
	Clients []*Client

	rng  *rand.Rand
	base time.Time
	tick atomic.Int64

	mu         sync.Mutex
	lists      map[string]*listInfo
	ledger     map[string]*entry
	log        []string
	violations []string
	flaky      []*Flaky
	idSeq      int64
	onServer   map[key]bool // entities the server has acknowledged
}

func NewWorld(ctx context.Context, st *store.Store, cfg Config) (*World, error) {
	if cfg.Users == 0 {
		cfg.Users = 3
	}
	if cfg.Steps == 0 {
		cfg.Steps = 150
	}
	var admin Admin = st
	w := &World{
		Cfg: cfg, Store: st, Admin: admin,
		rng:      rand.New(rand.NewSource(cfg.Seed)),
		base:     time.Now(),
		lists:    map[string]*listInfo{},
		ledger:   map[string]*entry{},
		onServer: map[key]bool{},
	}
	names := []string{"sam", "kim", "lee", "ana", "raj"}
	for i := 0; i < cfg.Users; i++ {
		u, err := st.UpsertUser(ctx, fmt.Sprintf("sim-%d-%s", cfg.Seed, names[i%len(names)]), fmt.Sprintf("%s%d", names[i%len(names)], i), names[i%len(names)])
		if err != nil {
			return nil, err
		}
		w.Users = append(w.Users, u)
	}
	if cfg.NewAdmin != nil {
		w.Admin = cfg.NewAdmin(w.Users)
	}
	if cfg.WrapAdmin != nil {
		w.Admin = cfg.WrapAdmin(w.Admin)
	}
	var userIDs []string
	for _, u := range w.Users {
		userIDs = append(userIDs, u.ID)
	}
	for i, u := range w.Users {
		devices := 1
		if i == 0 {
			devices = 2
		}
		for d := 0; d < devices; d++ {
			var srv Server = st
			if cfg.NewServer != nil {
				srv = cfg.NewServer(u)
			}
			if cfg.Wrap != nil {
				srv = cfg.Wrap(srv)
			}
			if lk, ok := srv.(*Leaky); ok && lk.Users == nil {
				lk.Users = userIDs
			}
			if cfg.Faults {
				f := NewFlaky(srv, cfg.Seed*1000+int64(i*10+d), 0.12, 0.12)
				w.flaky = append(w.flaky, f)
				srv = f
			}
			// Each device gets its own clock skew of up to +-10 minutes.
			skew := time.Duration(w.rng.Intn(1200)-600) * time.Second
			name := fmt.Sprintf("%sd%d", u.Username, d) // also the clock node id: lower-case alphanumerics only
			w.Clients = append(w.Clients, newClient(w, name, u, srv, cfg.Seed*7919+int64(len(w.Clients)), skew))
		}
	}
	return w, nil
}

func (w *World) virtualNow() time.Time {
	return w.base.Add(time.Duration(w.tick.Load()) * time.Second)
}

func (w *World) newID() string {
	// Deterministic per seed (so a replay produces the same ids) but still a
	// valid lower-case UUID.
	n := atomic.AddInt64(&w.idSeq, 1)
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("%d-%d", w.Cfg.Seed, n))).String()
}

func (w *World) logf(format string, a ...any) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.log = append(w.log, fmt.Sprintf("[%4d] ", w.tick.Load())+fmt.Sprintf(format, a...))
	if len(w.log) > 20000 {
		w.log = w.log[len(w.log)-20000:]
	}
}

func (w *World) violate(format string, a ...any) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.violations) < 25 {
		w.violations = append(w.violations, fmt.Sprintf(format, a...))
	}
}

func (w *World) Violations() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.violations...)
}

// Log returns the last 80 operations; LogAll returns every one (for replay).
func (w *World) Log() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	l := w.log
	if len(l) > 80 {
		l = l[len(l)-80:]
	}
	return strings.Join(l, "\n")
}

func (w *World) LogAll() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return strings.Join(w.log, "\n")
}

// ---- the authoritative sharing record ----

func (w *World) registerList(id, owner string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.lists[id] = &listInfo{owner: owner, members: map[string]string{}}
}
func (w *World) listOnServer(id string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if l := w.lists[id]; l != nil {
		l.onServer = true
	}
}
func (w *World) noteTask(listID, id string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if l := w.lists[listID]; l != nil {
		l.tasks = append(l.tasks, id)
	}
}

// role is what the server must currently say for this user ("" = no access).
func (w *World) role(userID, listID string) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	l := w.lists[listID]
	if l == nil {
		return ""
	}
	if l.owner == userID {
		return "owner"
	}
	return l.members[userID]
}

// mustReject returns why the server must refuse this queued change right now
// ("" if it is allowed or its fate is not constrained).
func (w *World) mustReject(c *Client, q queued) string {
	switch q.adversary {
	case "":
		return ""
	case "viewer-write", "stranger-write":
		r := w.role(c.User.ID, q.list)
		if r == "owner" || r == "editor" {
			return "" // access was granted in the meantime
		}
		return q.adversary
	case "editor-renames-list":
		if w.role(c.User.ID, q.list) == "owner" {
			return ""
		}
		return q.adversary
	case "helper-write":
		// A helper may not add, rename, delete or move; only if they have since been made an editor is it legal.
		if r := w.role(c.User.ID, q.list); r == "owner" || r == "editor" {
			return ""
		}
		return q.adversary
	case "cross-claim":
		// Naming an id the server does not have yet is just a create. It is
		// only forbidden when that entity already lives in another list.
		w.mu.Lock()
		exists := w.onServer[key{q.ch.Type, q.ch.ID}]
		w.mu.Unlock()
		if !exists {
			return ""
		}
		return q.adversary
	default: // too-deep, future-stamp, garbage-field: never legal
		return q.adversary
	}
}

// mayWriteChange is mayWrite for one particular change: a helper may write only certain fields of tasks.
func (w *World) mayWriteChange(userID, listID string, ch merge.Change) bool {
	if ch.Type == merge.TypeTask && w.role(userID, listID) == "helper" {
		// Only fields a helper may write, and only on a task the server already has: one it never accepted (the
		// person was an editor when they added it, and no longer is) cannot be acted on, and that is not lost work.
		w.mu.Lock()
		known := w.onServer[key{merge.TypeTask, ch.ID}]
		w.mu.Unlock()
		return known && merge.HelperRefusal(ch) == ""
	}
	return w.mayWrite(userID, listID, ch.Type)
}

// mayWrite reports whether the user is currently allowed to make this kind of
// change in the list, per the authoritative sharing record.
func (w *World) mayWrite(userID, listID, typ string) bool {
	switch r := w.role(userID, listID); {
	case r == "owner":
		return true
	case merge.Personal(typ):
		return r != "" // personal: any member may set their own
	case typ == merge.TypeTask:
		return r == "editor"
	}
	return false
}

// ---- ledger: every field write ever made, for the no-silent-loss check ----

func ledgerKey(typ, id, field string, s hlc.Stamp) string {
	return typ + "/" + id + "/" + field + "@" + string(s)
}

func (w *World) ledgerAdd(c *Client, typ, id, field string, f merge.FieldState) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ledger[ledgerKey(typ, id, field, f.Stamp)] = &entry{
		typ: typ, id: id, field: field, stamp: f.Stamp, base: f.Base,
		value: compact(f.Value), node: c.Node, user: c.User.ID,
	}
}

func (w *World) ledgerAck(ch merge.Change) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.onServer[key{ch.Type, ch.ID}] = true
	for name, f := range ch.Fields {
		if e := w.ledger[ledgerKey(ch.Type, ch.ID, name, f.Stamp)]; e != nil {
			e.acked = true
		}
	}
}

// ---- running ----

func (w *World) Run(ctx context.Context) {
	for step := 0; step < w.Cfg.Steps; step++ {
		w.tick.Add(1)
		c := w.Clients[w.rng.Intn(len(w.Clients))]
		w.step(ctx, c, step)
	}
}

func (w *World) step(ctx context.Context, c *Client, step int) {
	r := w.rng.Intn(100)
	switch {
	case r < 55:
		w.localOp(c)
	case r < 73:
		w.syncStep(ctx, c)
	case r < 80:
		c.Online = !c.Online
		w.logf("%s goes %s", c.Name, map[bool]string{true: "ONLINE", false: "OFFLINE"}[c.Online])
	case r < 87 && w.Cfg.Share:
		w.shareOp(ctx, c)
	case r < 93 && w.Cfg.Adversarial:
		w.adversary(c)
	default:
		w.syncStep(ctx, c)
	}
}

func (w *World) syncStep(ctx context.Context, c *Client) {
	if !c.Online {
		return
	}
	err := c.Sync(ctx)
	w.logf("%s syncs (queue left %d) err=%v", c.Name, c.pending(), err)
}

var titles = []string{"Milk", "Eggs", "Bread", "Rice", "Soap", "Apples", "Tape", "Batteries", "Call mom", "Pay bill"}

func (w *World) localOp(c *Client) { RandomOp(c, c.rng, w) }

// RandomOp performs one plausible user action on a device, using only what
// that device can see locally (so it works offline).
func RandomOp(c *Client, rng *rand.Rand, w *World) {
	lists := c.Lists()
	var editable, operated []string
	for _, l := range lists {
		if c.editable(l) {
			editable = append(editable, l)
		} else if c.operates(l) {
			operated = append(operated, l)
		}
	}
	// A helper acts on what is already there: tick, date, notes, assign. Never add, rename, move or delete.
	if len(operated) > 0 && rng.Intn(3) == 0 {
		helperWork(c, rng, w, operated)
		return
	}
	if len(editable) == 0 || (len(editable) < 3 && rng.Intn(12) == 0) {
		id := c.NewList(fmt.Sprintf("List %s", titles[rng.Intn(len(titles))]))
		w.logf("%s creates list %s", c.Name, short(id))
		return
	}
	l := editable[rng.Intn(len(editable))]
	top := c.Tasks(l, "")
	pick := func(rows []*rowT) *rowT { return rows[rng.Intn(len(rows))] }

	n := rng.Intn(100)
	if w.Cfg.Deep && n < 28 && len(top) > 0 {
		n = 30 // a plain add becomes "add under something"
	}
	switch {
	case n < 28 || len(top) == 0:
		id, ok := c.AddTask(l, "", titles[rng.Intn(len(titles))], rng.Intn(len(top)+1))
		w.logf("%s adds task %s ok=%v", c.Name, short(id), ok)
	case n < 43:
		// Any task with room beneath it. Half the time prefer one that is already nested, so the deeper levels
		// (up to merge.MaxTaskDepth) are really built, not just reached by luck.
		var room, nested, deepest []*rowT
		bottom := 0 // the deepest level that still has room under it, among the tasks here
		for _, t := range c.AllTasks(l) {
			if d := c.Depth(t); d < merge.MaxTaskDepth {
				room = append(room, t)
				if d > 1 {
					nested = append(nested, t)
				}
				if d > bottom {
					bottom, deepest = d, nil
				}
				if d == bottom {
					deepest = append(deepest, t) // extending the longest chain is how a tree reaches the limit
				}
			}
		}
		switch {
		case len(deepest) > 0 && rng.Intn(4) != 0:
			room = deepest
		case len(nested) > 0 && rng.Intn(2) == 0:
			room = nested
		}
		p := pick(room)
		id, ok := c.AddTask(l, p.ID, titles[rng.Intn(len(titles))], rng.Intn(len(c.Tasks(l, p.ID))+1))
		w.logf("%s adds subtask %s (depth %d) ok=%v", c.Name, short(id), c.Depth(p)+1, ok)
	case n < 58:
		t := anyTask(c, l, rng)
		c.Set("task", t.ID, l, "title", titles[rng.Intn(len(titles))])
		w.logf("%s retitles %s", c.Name, short(t.ID))
	case n < 70:
		t := anyTask(c, l, rng)
		c.Set("task", t.ID, l, "completed", !flag(t, "completed"))
		w.logf("%s toggles %s", c.Name, short(t.ID))
	case n < 76:
		p := anyTask(c, l, rng)
		undo := c.SetAll(l, p.ID, rng.Intn(2) == 0)
		if rng.Intn(100) < 40 {
			undo()
			w.logf("%s bulk-toggles %s then UNDOES", c.Name, short(p.ID))
		} else {
			w.logf("%s bulk-toggles %s", c.Name, short(p.ID))
		}
	case n < 84:
		t := anyTask(c, l, rng)
		sib := len(c.Tasks(l, parentOf(t)))
		ok := c.Reorder(l, t, rng.Intn(sib))
		w.logf("%s reorders %s ok=%v", c.Name, short(t.ID), ok)
	case n < 90:
		t := anyTask(c, l, rng)
		var v any
		if rng.Intn(4) != 0 {
			v = fmt.Sprintf("2026-12-%02d", 1+rng.Intn(28))
		}
		c.Set("task", t.ID, l, "due_date", v)
		w.logf("%s sets due date on %s", c.Name, short(t.ID))
	case n < 93:
		t := anyTask(c, l, rng)
		var v any
		if rng.Intn(4) != 0 {
			v = fmt.Sprintf("2026-12-%02dT09:00:00Z", 1+rng.Intn(28))
		}
		// One reminder per task per user: the id is derived from both.
		rid := reminderID(c.User.ID, t.ID)
		kv := []any{"remind_at", v}
		// Every kind of reminder the apps can make, not only a one-off time: repeating ones (with the zone and
		// clock time the server keeps them on), "follow me" ones, and "on the due day" ones that wait with no
		// time while the task has no date. All are personal, so none may reach another member or be lost on sync.
		switch rng.Intn(4) {
		case 1:
			kv = append(kv, "repeat", recur.Repeats[rng.Intn(len(recur.Repeats))], "tz", "America/New_York", "tz_mode", "fixed")
		case 2:
			kv = append(kv, "tz_mode", "follow", "wall", fmt.Sprintf("%02d:%02d", rng.Intn(24), rng.Intn(60)))
		case 3:
			kv = append(kv, "on_due", fmt.Sprintf("%02d:00", rng.Intn(24)))
		}
		if c.rows[key{"reminder", rid}] == nil {
			kv = append([]any{"task_id", t.ID}, kv...)
		}
		c.Set("reminder", rid, l, kv...)
		w.logf("%s sets reminder on %s", c.Name, short(t.ID))
	case n < 95:
		// Personal list settings: one record per person per list, derived id.
		pid := merge.ListPrefID(c.User.ID, l)
		kv := []any{"pinned", rng.Intn(2) == 0, "color", merge.ListColors[rng.Intn(len(merge.ListColors))],
			"archived", rng.Intn(4) == 0, "done_mode", merge.DoneModes[rng.Intn(len(merge.DoneModes))],
			"hide_done_subtasks", rng.Intn(2) == 0, "add_bottom", rng.Intn(2) == 0, "sort", merge.SortModes[rng.Intn(len(merge.SortModes))]}
		if c.rows[key{merge.TypeListPref, pid}] == nil {
			kv = append([]any{"list_id", l}, kv...)
		}
		c.Set(merge.TypeListPref, pid, l, kv...)
		w.logf("%s changes their settings for list %s", c.Name, short(l))
	case n < 98:
		t := anyTask(c, l, rng)
		c.Set("task", t.ID, l, "deleted", true)
		w.logf("%s deletes %s", c.Name, short(t.ID))
	default:
		if c.roles[l] == "owner" {
			c.Set("list", l, l, "name", "Renamed "+titles[rng.Intn(len(titles))])
			w.logf("%s renames list %s", c.Name, short(l))
		}
	}
}

// helperWork is one thing a helper may do: act on a task that already exists, within what the role allows.
func helperWork(c *Client, rng *rand.Rand, w *World, lists []string) {
	l := lists[rng.Intn(len(lists))]
	tasks := c.AllTasks(l)
	if len(tasks) == 0 {
		return
	}
	t := tasks[rng.Intn(len(tasks))]
	switch rng.Intn(5) {
	case 0, 1:
		c.Set("task", t.ID, l, "completed", !flag(t, "completed"))
		w.logf("%s (helper) toggles %s", c.Name, short(t.ID))
	case 2:
		var v any
		if rng.Intn(4) != 0 {
			v = fmt.Sprintf("2026-12-%02d", 1+rng.Intn(28))
		}
		c.Set("task", t.ID, l, "due_date", v)
		w.logf("%s (helper) sets the date on %s", c.Name, short(t.ID))
	case 3:
		c.Set("task", t.ID, l, "description", "note "+titles[rng.Intn(len(titles))])
		w.logf("%s (helper) edits the notes on %s", c.Name, short(t.ID))
	default:
		// Anyone who can work on the list: the owner is always one, and so is the helper themselves.
		var v any
		switch rng.Intn(3) {
		case 1:
			v = c.User.ID
		case 2:
			w.mu.Lock()
			if li := w.lists[l]; li != nil {
				v = li.owner
			}
			w.mu.Unlock()
		}
		c.Set("task", t.ID, l, "assignee", v)
		w.logf("%s (helper) gives %s to someone", c.Name, short(t.ID))
	}
}

type rowT = merge.Row

func anyTask(c *Client, l string, rng *rand.Rand) *rowT {
	all := c.AllTasks(l)
	return all[rng.Intn(len(all))]
}

func reminderID(userID, taskID string) string { return merge.ReminderID(userID, taskID) }

func short(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// ---- sharing (online-only owner actions) ----

func (w *World) shareOp(ctx context.Context, c *Client) {
	var mine []string
	w.mu.Lock()
	for id, l := range w.lists {
		if l.owner == c.User.ID && l.onServer {
			mine = append(mine, id)
		}
	}
	w.mu.Unlock()
	sort.Strings(mine)
	if len(mine) == 0 {
		return
	}
	lid := mine[w.rng.Intn(len(mine))]
	target := w.Users[w.rng.Intn(len(w.Users))]
	if target.ID == c.User.ID {
		return
	}
	cur := w.role(target.ID, lid)
	switch {
	case cur == "" || w.rng.Intn(3) == 0:
		role := []string{"editor", "helper", "viewer"}[w.rng.Intn(3)]
		if err := w.Admin.SetMember(ctx, c.User.ID, lid, target.ID, role); err != nil {
			w.violate("SetMember failed: %v", err)
			return
		}
		w.mu.Lock()
		w.lists[lid].members[target.ID] = role
		w.mu.Unlock()
		w.logf("%s shares %s with %s as %s", c.Name, short(lid), target.Username, role)
	default:
		if err := w.Admin.RemoveMember(ctx, c.User.ID, lid, target.ID); err != nil {
			w.violate("RemoveMember failed: %v", err)
			return
		}
		w.mu.Lock()
		delete(w.lists[lid].members, target.ID)
		w.mu.Unlock()
		w.logf("%s unshares %s from %s", c.Name, short(lid), target.Username)
	}
}

// ---- misbehaving devices ----

func (w *World) adversary(c *Client) {
	w.mu.Lock()
	var viewer, stranger, mineL, editorL, helperL []string
	type foreign struct{ task, list string }
	var foreigns []foreign
	for id, l := range w.lists {
		if !l.onServer {
			continue
		}
		switch w.roleLocked(l, c.User.ID) {
		case "viewer":
			viewer = append(viewer, id)
		case "helper":
			helperL = append(helperL, id)
		case "editor":
			editorL = append(editorL, id)
			mineL = append(mineL, id)
		case "owner":
			mineL = append(mineL, id)
		case "":
			stranger = append(stranger, id)
			// An attacker can only name ids the server has already shown
			// somebody; ids that exist only on an offline device are
			// unguessable random UUIDs.
			for _, tid := range l.tasks {
				if w.onServer[key{merge.TypeTask, tid}] {
					foreigns = append(foreigns, foreign{tid, id})
					break
				}
			}
		}
	}
	w.mu.Unlock()
	sort.Strings(viewer)
	sort.Strings(stranger)
	sort.Strings(mineL)
	sort.Slice(foreigns, func(i, j int) bool { return foreigns[i].task < foreigns[j].task })
	sort.Strings(editorL)
	sort.Strings(helperL)

	enqueue := func(kind, list string, ch merge.Change) {
		c.queue = append(c.queue, queued{ch: ch, list: list, adversary: kind})
		w.logf("%s tries a forbidden change: %s", c.Name, kind)
	}
	rawTitle := func(id, title string) merge.Change {
		return merge.Change{Type: "task", ID: id, Fields: map[string]merge.FieldState{
			"title": {Value: jv(title), Stamp: c.clock.Now()}}}
	}

	switch c.rng.Intn(9) {
	case 0: // a read-only member edits a task
		for _, l := range viewer {
			if rows := c.Tasks(l, ""); len(rows) > 0 {
				enqueue("viewer-write", l, rawTitle(rows[0].ID, "HACKED by viewer"))
				return
			}
		}
	case 1: // someone with no access guesses a task id
		if len(foreigns) > 0 {
			f := foreigns[c.rng.Intn(len(foreigns))]
			enqueue("stranger-write", f.list, rawTitle(f.task, "HACKED by stranger"))
		}
	case 2: // claim your own list while naming someone else's task
		if len(mineL) > 0 && len(foreigns) > 0 {
			ch := merge.Change{Type: "task", ID: foreigns[0].task, Fields: map[string]merge.FieldState{
				"list_id":   {Value: jv(mineL[0]), Stamp: c.clock.Now()},
				"parent_id": {Value: jv(nil), Stamp: c.clock.Now()},
				"title":     {Value: jv("HACKED via claim"), Stamp: c.clock.Now()},
				"position":  {Value: jv("V"), Stamp: c.clock.Now()},
			}}
			enqueue("cross-claim", mineL[0], ch)
		}
	case 3: // one level too deep: hang a task under one that is already at the limit
		for _, l := range mineL {
			if !c.editable(l) {
				continue
			}
			for _, t := range c.AllTasks(l) {
				if c.Depth(t) == merge.MaxTaskDepth {
					ch := merge.Change{Type: "task", ID: w.newID(), Fields: map[string]merge.FieldState{
						"list_id":   {Value: jv(l), Stamp: c.clock.Now()},
						"parent_id": {Value: jv(t.ID), Stamp: c.clock.Now()},
						"title":     {Value: jv("too deep"), Stamp: c.clock.Now()},
						"position":  {Value: jv("V"), Stamp: c.clock.Now()},
					}}
					enqueue("too-deep", l, ch)
					return
				}
			}
		}
	case 4: // a clock set years into the future
		for _, l := range mineL {
			if rows := c.Tasks(l, ""); len(rows) > 0 {
				future := hlc.Stamp(fmt.Sprintf("%013x-0000-%s", w.virtualNow().Add(90*24*time.Hour).UnixMilli(), "evil"))
				ch := merge.Change{Type: "task", ID: rows[0].ID, Fields: map[string]merge.FieldState{
					"title": {Value: jv("from the future"), Stamp: future}}}
				enqueue("future-stamp", l, ch)
				return
			}
		}
	case 5: // a field that does not exist (e.g. trying to set the owner)
		for _, l := range mineL {
			if rows := c.Tasks(l, ""); len(rows) > 0 {
				ch := merge.Change{Type: "task", ID: rows[0].ID, Fields: map[string]merge.FieldState{
					"owner_id": {Value: jv(c.User.ID), Stamp: c.clock.Now()}}}
				enqueue("garbage-field", l, ch)
				return
			}
		}
	case 7: // a helper changes what only an editor may: rename, delete, move, star, add a link or a repeat to a task
		for _, l := range helperL {
			if rows := c.Tasks(l, ""); len(rows) > 0 {
				forbidden := []struct {
					field string
					value any
				}{{"title", "HACKED by helper"}, {"deleted", true}, {"position", "A"}, {"important", true}, {"url", "https://example.com/x"}, {"repeat", "daily"}}
				f := forbidden[c.rng.Intn(len(forbidden))]
				ch := merge.Change{Type: "task", ID: rows[0].ID, Fields: map[string]merge.FieldState{
					f.field: {Value: jv(f.value), Stamp: c.clock.Now()}}}
				enqueue("helper-write", l, ch)
				return
			}
		}
	case 8: // a helper adds a task
		if len(helperL) > 0 {
			l := helperL[0]
			ch := merge.Change{Type: "task", ID: w.newID(), Fields: map[string]merge.FieldState{
				"list_id":   {Value: jv(l), Stamp: c.clock.Now()},
				"parent_id": {Value: jv(nil), Stamp: c.clock.Now()},
				"title":     {Value: jv("added by a helper"), Stamp: c.clock.Now()},
				"position":  {Value: jv("V"), Stamp: c.clock.Now()},
			}}
			enqueue("helper-write", l, ch)
		}
	case 6: // an editor renames a list they do not own
		if len(editorL) > 0 {
			ch := merge.Change{Type: "list", ID: editorL[0], Fields: map[string]merge.FieldState{
				"name": {Value: jv("Hijacked"), Stamp: c.clock.Now()}}}
			enqueue("editor-renames-list", editorL[0], ch)
		}
	}
}

func (w *World) roleLocked(l *listInfo, userID string) string {
	if l.owner == userID {
		return "owner"
	}
	return l.members[userID]
}

// ---- healing ----

// Heal restores the network, brings every device online, and syncs until
// nothing changes: the state every device must now agree on.
func (w *World) Heal(ctx context.Context) error {
	for _, f := range w.flaky {
		f.On = false
	}
	for _, c := range w.Clients {
		c.Online = true
	}
	prev := ""
	for round := 0; round < 30; round++ {
		w.tick.Add(1)
		for _, c := range w.Clients {
			if err := c.Sync(ctx); err != nil {
				return fmt.Errorf("heal sync (%s): %w", c.Name, err)
			}
		}
		var sb strings.Builder
		pending := 0
		for _, c := range w.Clients {
			sb.WriteString(c.Snapshot())
			pending += c.pending()
		}
		if round >= 2 && pending == 0 && sb.String() == prev {
			return nil
		}
		prev = sb.String()
	}
	return fmt.Errorf("devices did not settle after 30 rounds of syncing")
}

// Setup gives every user a shared list to fight over, then syncs everyone, so
// concurrent mode can start from a fixed sharing arrangement.
func (w *World) Setup(ctx context.Context) error {
	// Build the starting state on a clean network; faults begin afterwards.
	for _, f := range w.flaky {
		f.On = false
	}
	defer func() {
		for _, f := range w.flaky {
			f.On = true
		}
	}()
	owners := map[int]*Client{}
	for _, c := range w.Clients {
		for i, u := range w.Users {
			if u.ID == c.User.ID && owners[i] == nil {
				owners[i] = c
			}
		}
	}
	for i, c := range owners {
		id := c.NewList(fmt.Sprintf("Shared list %d", i))
		for j := 0; j < 4; j++ {
			c.AddTask(id, "", titles[(i+j)%len(titles)], j)
		}
		if tasks := c.Tasks(id, ""); len(tasks) > 0 {
			c.AddTask(id, tasks[0].ID, "Sub A", 0)
			c.AddTask(id, tasks[0].ID, "Sub B", 1)
		}
	}
	for _, c := range owners {
		if err := c.Sync(ctx); err != nil {
			return err
		}
	}
	// Everyone shares their list with everyone else: the first other user is
	// a viewer, the rest editors.
	for i, owner := range owners {
		var lid string
		w.mu.Lock()
		for id, l := range w.lists {
			if l.owner == w.Users[i].ID {
				lid = id
			}
		}
		w.mu.Unlock()
		k := 0
		for j, u := range w.Users {
			if j == i {
				continue
			}
			role := "editor"
			switch k {
			case 0:
				role = "viewer"
			case 1:
				role = "helper"
			}
			k++
			if err := w.Admin.SetMember(ctx, owner.User.ID, lid, u.ID, role); err != nil {
				return err
			}
			w.mu.Lock()
			w.lists[lid].members[u.ID] = role
			w.mu.Unlock()
		}
	}
	for _, c := range w.Clients {
		if err := c.Sync(ctx); err != nil {
			return err
		}
	}
	return nil
}

// RunConcurrent has every device act at the same time on its own goroutine:
// real parallel pushes and pulls against the real database. Sharing is fixed
// (see Setup), so the authorization expectations stay exact.
func (w *World) RunConcurrent(ctx context.Context, stepsPerClient int) {
	var wg sync.WaitGroup
	for _, c := range w.Clients {
		wg.Add(1)
		go func(c *Client) {
			defer wg.Done()
			for i := 0; i < stepsPerClient; i++ {
				w.tick.Add(1)
				switch r := c.rng.Intn(100); {
				case r < 55:
					RandomOp(c, c.rng, w)
				case r < 80:
					if c.Online {
						_ = c.Sync(ctx)
					}
				case r < 88:
					c.Online = !c.Online
				case r < 94 && w.Cfg.Adversarial:
					w.adversary(c)
				default:
					if c.Online {
						_ = c.Sync(ctx)
					}
				}
			}
		}(c)
	}
	wg.Wait()
}
