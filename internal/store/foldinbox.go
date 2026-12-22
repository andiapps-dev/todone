package store

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"todone-web-api/internal/fracindex"
	"todone-web-api/internal/merge"
)

// FoldMarker is the name this one-off data migration is recorded under in schema_migrations once it has finished.
const FoldMarker = "data-fold-into-inbox-1.20.0"

// foldedLists are the lists folded into the Inbox, by lower-case name, and the category their tasks get there.
var foldedLists = map[string]string{"look at later": "Look at later", "needs review": "To review"}

// foldCategories are the categories every Inbox gets, in the order they are listed.
var foldCategories = []string{"To review", "Look at later"}

// FoldReport says what FoldIntoInbox did.
type FoldReport struct {
	Done    bool // false when it had already been done
	People  int  // people whose lists were looked at
	Tasks   int  // tasks moved into an Inbox
	Lists   int  // lists emptied and put in the Trash
	Failed  int  // people it could not finish (it runs again at the next start)
	Message string
}

// FoldIntoInbox is the one-off 1.20 tidy-up, done by the server for everyone so that no device has to do it: each
// person's own, unshared "Look at later" and "Needs review" lists are emptied into their Inbox (created if they have
// none), the tasks put in a category of the same name, and the emptied lists go to the Trash. Both categories exist in
// every Inbox afterwards, and where shared links go follows the lists that were folded.
//
// It writes through Push as the list's owner, exactly like a person's own edits, so every rule applies and every
// device pulls the result as ordinary changes. It is safe to stop and run again: the new tasks have ids derived from
// the old ones, so a second run rewrites the same rows instead of duplicating them, and it is only recorded as done
// once every person was finished.
func (s *Store) FoldIntoInbox(ctx context.Context) (FoldReport, error) {
	var done bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE name=$1)`, FoldMarker).Scan(&done); err != nil {
		return FoldReport{}, err
	}
	if done {
		return FoldReport{}, nil
	}
	rep := FoldReport{Done: true}
	owners, err := s.foldCandidates(ctx)
	if err != nil {
		return rep, err
	}
	var firstErr error
	for _, o := range owners {
		rep.People++
		moved, lists, err := s.foldOwner(ctx, o)
		rep.Tasks += moved
		rep.Lists += lists
		if err != nil {
			rep.Failed++
			if firstErr == nil {
				firstErr = fmt.Errorf("user %s: %w", o.userID, err)
			}
			slog.Error("fold into inbox failed", "user", o.userID, "err", err)
		}
	}
	if firstErr != nil {
		return rep, firstErr
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO schema_migrations(name) VALUES($1) ON CONFLICT DO NOTHING`, FoldMarker); err != nil {
		return rep, err
	}
	return rep, nil
}

// InboxMarker is the name the one-off "everyone has an Inbox" step is recorded under once it has finished.
const InboxMarker = "data-inbox-for-everyone-1.30.1"

// hasInbox is true when the person owns a list called Inbox that is not in the Trash.
func (s *Store) hasInbox(ctx context.Context, userID string) (bool, error) {
	var has bool
	err := s.db.QueryRowContext(ctx, `
SELECT EXISTS(SELECT 1 FROM lists l JOIN entities e ON e.type='list' AND e.id=l.id
WHERE l.owner_id=$1 AND lower(btrim(e.fields->'name'->>'value')) = 'inbox'
  AND COALESCE((e.fields->'deleted'->>'value')::boolean, false) = false)`, userID).Scan(&has)
	return has, err
}

// EnsureInbox gives one person an Inbox, with its two default categories, unless they already have one. It writes
// through Push as the person, like their own edits, so every device pulls it as an ordinary change. Calling it twice
// does nothing the second time. It is for new accounts and for the one-off below: it must not run on every start, or a
// person who deleted their Inbox on purpose would get it back.
func (s *Store) EnsureInbox(ctx context.Context, userID string) error {
	if has, err := s.hasInbox(ctx, userID); err != nil || has {
		return err
	}
	inbox := foldID("inbox", userID)
	if err := s.foldPush(ctx, userID, s.foldCreate(merge.TypeList, inbox, map[string]any{"name": "Inbox"})); err != nil {
		return err
	}
	_, err := s.foldCategoriesIn(ctx, userID, inbox)
	return err
}

// EnsureInboxes is the one-off that gives everyone who has no Inbox one (1.30.1: it used to appear only once something
// was captured). It is recorded once every person was finished, and retried at the next start if one failed.
func (s *Store) EnsureInboxes(ctx context.Context) (made int, err error) {
	var done bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE name=$1)`, InboxMarker).Scan(&done); err != nil || done {
		return 0, err
	}
	ids, err := queryStrings(ctx, s.db, `SELECT id::text FROM users ORDER BY created_at, id`)
	if err != nil {
		return 0, err
	}
	return s.ensureInboxesFor(ctx, ids)
}

// ensureInboxesFor gives each of these people an Inbox if they have none, and records the step as done when all of
// them were finished.
func (s *Store) ensureInboxesFor(ctx context.Context, ids []string) (made int, err error) {
	var firstErr error
	for _, id := range ids {
		had, err := s.hasInbox(ctx, id)
		if err == nil && !had {
			err = s.EnsureInbox(ctx, id)
			if err == nil {
				made++
			}
		}
		if err != nil {
			slog.Error("ensure inbox failed", "user", id, "err", err)
			if firstErr == nil {
				firstErr = fmt.Errorf("user %s: %w", id, err)
			}
		}
	}
	if firstErr != nil {
		return made, firstErr
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO schema_migrations(name) VALUES($1) ON CONFLICT DO NOTHING`, InboxMarker)
	return made, err
}

type foldList struct {
	id       string
	category string // for a list being folded: the category its tasks get
}

type foldOwner_ struct {
	userID  string
	inbox   string // "" when they have none
	sources []foldList
}

// foldCandidates finds, for every person, the unshared lists they own that are named like an Inbox or one of the lists
// to fold, so that only people with something to do are touched. A shared list is left alone: moving things out of it
// would be doing it to the people on it.
func (s *Store) foldCandidates(ctx context.Context) ([]foldOwner_, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT l.owner_id, l.id, lower(btrim(e.fields->'name'->>'value'))
FROM lists l JOIN entities e ON e.type='list' AND e.id=l.id
WHERE COALESCE((e.fields->'deleted'->>'value')::boolean, false) = false
  AND lower(btrim(e.fields->'name'->>'value')) IN ('inbox', 'look at later', 'needs review')
  AND NOT EXISTS (SELECT 1 FROM list_members m WHERE m.list_id = l.id)
ORDER BY l.owner_id, l.created_at, l.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byUser := map[string]*foldOwner_{}
	var order []string
	for rows.Next() {
		var user, id, name string
		if err := rows.Scan(&user, &id, &name); err != nil {
			return nil, err
		}
		o := byUser[user]
		if o == nil {
			o = &foldOwner_{userID: user}
			byUser[user] = o
			order = append(order, user)
		}
		if name == "inbox" {
			if o.inbox == "" { // the oldest one
				o.inbox = id
			}
		} else {
			o.sources = append(o.sources, foldList{id: id, category: foldedLists[name]})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]foldOwner_, 0, len(order))
	for _, u := range order {
		o := byUser[u]
		if o.inbox != "" || len(o.sources) > 0 {
			out = append(out, *o)
		}
	}
	return out, nil
}

func foldID(kind string, parts ...string) string {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte("fold|"+kind+"|"+strings.Join(parts, "|"))).String()
}

// foldOwner does the tidy-up for one person. It returns the tasks moved and the lists emptied.
func (s *Store) foldOwner(ctx context.Context, o foldOwner_) (int, int, error) {
	inbox := o.inbox
	if inbox == "" {
		inbox = foldID("inbox", o.userID)
		if err := s.foldPush(ctx, o.userID, s.foldCreate(merge.TypeList, inbox, map[string]any{"name": "Inbox"})); err != nil {
			return 0, 0, err
		}
	}
	cats, err := s.foldCategoriesIn(ctx, o.userID, inbox)
	if err != nil {
		return 0, 0, err
	}
	moved, emptied := 0, 0
	var removed []string
	for _, src := range o.sources {
		n, err := s.foldMoveList(ctx, o.userID, src, inbox, cats[strings.ToLower(src.category)])
		moved += n
		if err != nil {
			return moved, emptied, err
		}
		emptied++
		removed = append(removed, src.id)
	}
	if len(removed) > 0 {
		// Where shared links go may have been one of the lists just deleted: it is the Inbox now (the person's choice of
		// whether to be asked is kept).
		if _, err := s.db.ExecContext(ctx, `UPDATE user_settings SET share_list=$2 WHERE user_id=$1 AND share_list::text = ANY($3)`,
			o.userID, inbox, pqStrings(removed)); err != nil {
			return moved, emptied, err
		}
	}
	return moved, emptied, nil
}

// foldCategoriesIn makes sure the Inbox has the default categories, and returns its categories by lower-case name.
func (s *Store) foldCategoriesIn(ctx context.Context, userID, inbox string) (map[string]string, error) {
	existing, err := s.entityFields(ctx, `SELECT id, fields FROM entities WHERE type='category' AND list_id=$1 AND COALESCE((fields->'deleted'->>'value')::boolean, false) = false`, inbox)
	if err != nil {
		return nil, err
	}
	have := map[string]string{}
	last := ""
	for _, c := range existing {
		var name, pos string
		_ = json.Unmarshal(c.fields["name"].Value, &name)
		_ = json.Unmarshal(c.fields["position"].Value, &pos)
		name = strings.ToLower(strings.TrimSpace(name))
		if _, dup := have[name]; !dup {
			have[name] = c.id
		}
		last = max(last, pos)
	}
	used := len(have)
	var creates []merge.Change
	for _, name := range foldCategories {
		key := strings.ToLower(name)
		if _, ok := have[key]; ok {
			continue
		}
		pos, err := fracindex.Between(last, "")
		if err != nil {
			return nil, err
		}
		last = pos
		id := foldID("category", inbox, key)
		creates = append(creates, s.foldCreate(merge.TypeCategory, id, map[string]any{
			"list_id": inbox, "name": name, "color": merge.CategoryColors[used%len(merge.CategoryColors)], "position": pos,
		}))
		have[key] = id
		used++
	}
	if len(creates) > 0 {
		if err := s.foldPush(ctx, userID, creates...); err != nil {
			return nil, err
		}
	}
	return have, nil
}

// foldTask is one live task of a list being folded, with what its copy needs.
type foldTask struct {
	id     string
	parent string // "" for a task at the top
	fields map[string]merge.FieldState
	depth  int
}

// taskCopyFields are the fields of a task that come along to its copy (where it lives, its parent and its category are
// set separately). It is the same set a person's own move carries.
var taskCopyFields = []string{"title", "description", "completed", "important", "on_top", "url", "due_date", "repeat", "repeat_every", "repeat_days", "repeat_until", "last_done", "position"}

// attachmentCopyFields are the fields of a file on a task that come along to its copy.
var attachmentCopyFields = []string{"sha256", "size", "mime", "has_thumb", "added_at", "name", "rotation"}

// reminderCopyFields are the fields of a reminder that come along (what has been acknowledged does not).
var reminderCopyFields = []string{"remind_at", "on_due", "repeat", "tz", "tz_mode", "repeat_days", "wall"}

// foldMoveList copies every live task of one list (with its subtasks and what is left to fire of the person's
// reminders) into the Inbox, then deletes the originals and the list. Returns the tasks moved.
func (s *Store) foldMoveList(ctx context.Context, userID string, src foldList, inbox, category string) (int, error) {
	stored, err := s.entityFields(ctx, `SELECT id, fields FROM entities WHERE type='task' AND list_id=$1`, src.id)
	if err != nil {
		return 0, err
	}
	all := map[string]*foldTask{}
	for _, e := range stored {
		t := &foldTask{id: e.id, fields: e.fields}
		_ = json.Unmarshal(e.fields["parent_id"].Value, &t.parent)
		all[e.id] = t
	}

	// Live tasks only: not deleted, and not under a deleted task (a deleted branch stays behind with the old list).
	var live []*foldTask
	var depthOf func(t *foldTask) int // -1 when it or an ancestor is deleted
	depthOf = func(t *foldTask) int {
		if isTrue(t.fields["deleted"]) {
			return -1
		}
		if t.parent == "" {
			return 1
		}
		p := all[t.parent]
		if p == nil {
			return -1
		}
		d := depthOf(p)
		if d < 0 {
			return -1
		}
		return d + 1
	}
	for _, t := range all {
		if d := depthOf(t); d > 0 {
			t.depth = d
			live = append(live, t)
		}
	}
	// Parents before their children, and in a fixed order, so a retry writes the same rows the same way.
	sort.Slice(live, func(i, j int) bool {
		if live[i].depth != live[j].depth {
			return live[i].depth < live[j].depth
		}
		return live[i].id < live[j].id
	})

	var creates, removes []merge.Change
	newID := func(old string) string { return foldID("task", old) }
	for _, t := range live {
		kv := map[string]any{"list_id": inbox, "parent_id": nil}
		for _, name := range taskCopyFields {
			if f, ok := t.fields[name]; ok {
				kv[name] = f.Value
			}
		}
		if t.parent != "" {
			kv["parent_id"] = newID(t.parent)
		} else if category != "" {
			kv["category_id"] = category
		}
		// Someone is only kept as the assignee if they are on the Inbox, which is only its owner.
		if a, ok := t.fields["assignee"]; ok {
			var who string
			if json.Unmarshal(a.Value, &who) == nil && who == userID {
				kv["assignee"] = who
			}
		}
		creates = append(creates, s.foldCreate(merge.TypeTask, newID(t.id), kv))
		removes = append(removes, s.foldEdit(merge.TypeTask, t.id, map[string]any{"deleted": true}))
	}

	// The person's own reminders on those tasks come along (what is left to fire, not what was acknowledged).
	ids := make([]string, 0, len(live))
	for _, t := range live {
		ids = append(ids, t.id)
	}
	rems, err := s.entityFields(ctx, `SELECT id, fields FROM entities WHERE type='reminder' AND owner_id=$1 AND fields->'task_id'->>'value' = ANY($2)`, userID, pqStrings(ids))
	if err != nil {
		return 0, err
	}
	sort.Slice(rems, func(i, j int) bool { return rems[i].id < rems[j].id })
	for _, r := range rems {
		if isTrue(r.fields["deleted"]) {
			continue
		}
		var old, at, acked, onDue, repeat string
		_ = json.Unmarshal(r.fields["task_id"].Value, &old)
		_ = json.Unmarshal(r.fields["remind_at"].Value, &at)
		_ = json.Unmarshal(r.fields["acked_for"].Value, &acked)
		_ = json.Unmarshal(r.fields["on_due"].Value, &onDue)
		_ = json.Unmarshal(r.fields["repeat"].Value, &repeat)
		removes = append(removes, s.foldEdit(merge.TypeReminder, r.id, map[string]any{"deleted": true}))
		if onDue == "" && (at == "" || (acked == at && repeat == "")) {
			continue // nothing left to fire
		}
		kv := map[string]any{"task_id": newID(old)}
		for _, name := range reminderCopyFields {
			if f, ok := r.fields[name]; ok {
				kv[name] = f.Value
			}
		}
		creates = append(creates, s.foldCreate(merge.TypeReminder, merge.ReminderID(userID, newID(old)), kv))
	}

	// The files on those tasks come along too: the same file (kept by its content) under the copy, as it was turned.
	files, err := s.entityFields(ctx, `SELECT id, fields FROM entities WHERE type='attachment' AND list_id=$1`, src.id)
	if err != nil {
		return 0, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].id < files[j].id })
	for _, f := range files {
		if isTrue(f.fields["deleted"]) {
			continue
		}
		var old string
		_ = json.Unmarshal(f.fields["task_id"].Value, &old)
		if all[old] == nil || all[old].depth == 0 { // not on a task that is being moved
			continue
		}
		kv := map[string]any{"list_id": inbox, "task_id": newID(old)}
		for _, name := range attachmentCopyFields {
			if v, ok := f.fields[name]; ok {
				kv[name] = v.Value
			}
		}
		creates = append(creates, s.foldCreate(merge.TypeAttachment, foldID("attachment", f.id), kv))
		removes = append(removes, s.foldEdit(merge.TypeAttachment, f.id, map[string]any{"deleted": true}))
	}

	// New copies first, then the originals go, then the emptied list.
	if len(creates) > 0 {
		if err := s.foldPush(ctx, userID, creates...); err != nil {
			return 0, err
		}
	}
	removes = append(removes, s.foldEdit(merge.TypeList, src.id, map[string]any{"deleted": true, "trashed": true}))
	if err := s.foldPush(ctx, userID, removes...); err != nil {
		return 0, err
	}
	n := 0
	for _, t := range live {
		if t.parent == "" {
			n++
		}
	}
	return n, nil
}

// storedEntity is one row of the entities table with its fields decoded.
type storedEntity struct {
	id     string
	fields map[string]merge.FieldState
}

// entityFields runs a query that returns (id, fields) rows.
func (s *Store) entityFields(ctx context.Context, query string, args ...any) ([]storedEntity, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []storedEntity
	for rows.Next() {
		var e storedEntity
		var raw []byte
		if err := rows.Scan(&e.id, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &e.fields); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// foldCreate builds a change that creates an entity, each field stamped by the server clock.
func (s *Store) foldCreate(typ, id string, kv map[string]any) merge.Change {
	return s.foldEdit(typ, id, kv)
}

// foldEdit builds a change with each field stamped by the server clock, so it is newer than anything stored.
func (s *Store) foldEdit(typ, id string, kv map[string]any) merge.Change {
	names := make([]string, 0, len(kv))
	for k := range kv {
		names = append(names, k)
	}
	sort.Strings(names)
	fields := map[string]merge.FieldState{}
	for _, k := range names {
		var raw json.RawMessage
		if r, ok := kv[k].(json.RawMessage); ok {
			raw = r
		} else {
			raw, _ = json.Marshal(kv[k])
		}
		fields[k] = merge.FieldState{Value: raw, Stamp: merge.Stamp(s.srv.Now())}
	}
	return merge.Change{Type: typ, ID: id, Fields: fields}
}

func (s *Store) foldPush(ctx context.Context, userID string, changes ...merge.Change) error {
	return s.serverWrite(ctx, userID, changes)
}

func pqStrings(v []string) any { return pq.Array(v) }
