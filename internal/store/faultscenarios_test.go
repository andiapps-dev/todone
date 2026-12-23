package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"todone-web-api/internal/attach"
	"todone-web-api/internal/merge"
)

// Each scenario sets up real data, then runs one operation while the Nth database statement fails (see faultdb_test.go).

var faultUsers atomic.Int64

func faultUser(t *testing.T, s *Store, prefix string) User {
	t.Helper()
	return mkUser(t, s, fmt.Sprintf("%s%d", prefix, faultUsers.Add(1)))
}

// world: an owner with a list holding a task, a category and a subtask, shared with an editor and a helper.
type faultWorld struct {
	s             *Store
	owner, editor User
	helper        User
	list, task    string
	category, kid string
	d             *dev
}

func newFaultWorld(t *testing.T) *faultWorld {
	t.Helper()
	s := testStore
	w := &faultWorld{s: s, d: newDev(t, "fault")}
	w.owner, w.editor, w.helper = faultUser(t, s, "own"), faultUser(t, s, "edit"), faultUser(t, s, "help")
	w.list, w.task, w.category, w.kid = newID(), newID(), newID(), newID()
	mustOK(t, push(t, s, w.owner, w.d.list(w.list, "Groceries"), w.d.change(merge.TypeCategory, w.category, "list_id", w.list, "name", "Dairy", "color", "blue", "position", "V"),
		w.d.task(w.task, w.list, "milk", "V", nil), w.d.task(w.kid, w.list, "oat", "W", w.task)))
	if err := s.SetMember(ctx, w.owner.ID, w.list, w.editor.ID, "editor"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetMember(ctx, w.owner.ID, w.list, w.helper.ID, "helper"); err != nil {
		t.Fatal(err)
	}
	return w
}

func TestFaultsInPush(t *testing.T) {
	requireDB(t)
	sweepFaults(t, "Push", func() func(*Store) error {
		w := newFaultWorld(t)
		l2, t2, rem, pref := newID(), newID(), merge.ReminderID(w.editor.ID, w.task), merge.ListPrefID(w.editor.ID, w.list)
		return func(s *Store) error {
			_, err := s.Push(ctx, w.editor.ID, []merge.Change{
				w.d.list(l2, "Other"),
				w.d.task(t2, w.list, "eggs", "X", nil),
				w.d.change(merge.TypeTask, t2, "category_id", w.category, "assignee", w.owner.ID, "title", "eggs!"),
				w.d.change(merge.TypeTask, w.task, "title", "milk 2", "completed", true),
				w.d.change(merge.TypeReminder, rem, "task_id", w.task, "remind_at", time.Now().Add(time.Hour).UTC().Format(time.RFC3339)),
				w.d.change(merge.TypeListPref, pref, "list_id", w.list, "sort", "alpha"),
				w.d.change(merge.TypeTask, w.kid, "title", "oat 2"),
			})
			if err == nil { // a second, older edit by the owner: a conflict is recorded
				old := w.d.change(merge.TypeTask, w.task, "title", "milk 3")
				_, err = s.Push(ctx, w.owner.ID, []merge.Change{old})
			}
			return err
		}
	}, true)
}

func TestFaultsInPull(t *testing.T) {
	requireDB(t)
	sweepFaults(t, "Pull", func() func(*Store) error {
		w := newFaultWorld(t)
		soon := time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
		mustOK(t, push(t, w.s, w.owner,
			w.d.change(merge.TypeReminder, newID(), "task_id", w.task, "remind_at", soon, "for_user", w.editor.ID),
			w.d.change(merge.TypeReminder, newID(), "task_id", w.task, "remind_at", soon),
			w.d.change(merge.TypeTask, w.kid, "deleted", true)))
		return func(s *Store) error {
			for _, who := range []string{w.editor.ID, w.helper.ID, w.owner.ID} {
				if _, err := s.Pull(ctx, who, nil); err != nil {
					return err
				}
			}
			_, err := s.Pull(ctx, w.owner.ID, map[string]int64{w.list: 1})
			return err
		}
	}, true)
}

func TestFaultsInSharingAndAdmin(t *testing.T) {
	requireDB(t)
	sweepFaults(t, "sharing", func() func(*Store) error {
		w := newFaultWorld(t)
		extra := faultUser(t, w.s, "extra")
		return func(s *Store) error {
			if err := s.SetMember(ctx, w.owner.ID, w.list, extra.ID, "viewer"); err != nil {
				return err
			}
			if _, err := s.ListMembers(ctx, w.owner.ID, w.list); err != nil {
				return err
			}
			if _, err := s.SearchPeople(ctx, w.owner.ID, "ex", false); err != nil {
				return err
			}
			if _, err := s.Conflicts(ctx, w.owner.ID); err != nil {
				return err
			}
			if err := s.RemoveMember(ctx, w.owner.ID, w.list, extra.ID); err != nil {
				return err
			}
			if err := s.RevokeUser(ctx, extra.ID); err != nil {
				return err
			}
			if err := s.RestoreUser(ctx, extra.ID); err != nil {
				return err
			}
			if _, err := s.AdminUsers(ctx); err != nil {
				return err
			}
			if _, _, err := s.CreateToken(ctx, w.owner.ID, "watch", nil); err != nil {
				return err
			}
			ts, err := s.Tokens(ctx, w.owner.ID)
			if err != nil || len(ts) == 0 {
				return err
			}
			return s.DeleteToken(ctx, w.owner.ID, ts[0].ID)
		}
	}, true)
}

func TestFaultsInCaptureAndSay(t *testing.T) {
	requireDB(t)
	sayings := []string{
		"add milk to groceries",      // a list
		"add oat to milk groceries",  // a task in a list
		"add bread to dairy",         // a category of the Inbox
		"add paint to the garage",    // nothing matches: review note
		"buy stamps tomorrow at 9am", // no destination, with a date
	}
	for _, say := range sayings {
		sweepFaults(t, "say "+say, func() func(*Store) error {
			w := newFaultWorld(t)
			inbox := newID()
			mustOK(t, push(t, w.s, w.owner, w.d.list(inbox, "Inbox"), w.d.change(merge.TypeCategory, newID(), "list_id", inbox, "name", "Dairy", "color", "blue", "position", "V")))
			return func(s *Store) error {
				_, err := s.CaptureSay(ctx, w.owner.ID, SayReq{Text: say, ID: newID()})
				return err
			}
		}, false) // reading the person's time zone falls back to the server's on purpose
	}
	// A new default list and a named review list, both made on the spot, and a near-miss destination.
	for _, say := range []string{"add stamps", "add paint to the garage", "add oat to milk groseries", "add milk and eggs to groceries every friday at 5pm"} {
		sweepFaults(t, "say, new lists: "+say, func() func(*Store) error {
			w := newFaultWorld(t)
			return func(s *Store) error {
				_, err := s.CaptureSay(ctx, w.owner.ID, SayReq{Text: say, ID: newID(), DefaultList: "Errands", ReviewList: "Check these", TZ: "America/New_York"})
				return err
			}
		}, false)
	}
	sweepFaults(t, "capture", func() func(*Store) error {
		w := newFaultWorld(t)
		return func(s *Store) error {
			if _, err := s.CaptureTargets(ctx, w.editor.ID); err != nil {
				return err
			}
			_, err := s.Capture(ctx, w.editor.ID, CaptureReq{URL: "https://example.org/a", Title: "A", ListID: w.list, CategoryID: w.category, Due: "2030-01-02", ID: newID()})
			if err == nil {
				_, err = s.Capture(ctx, w.editor.ID, CaptureReq{URL: "https://example.org/b", Title: "B", NewList: "Later", ID: newID()})
			}
			return err
		}
	}, false) // the list's name is looked up after the save, and a failure there only leaves the name out of the reply
	sweepFaults(t, "undo say", func() func(*Store) error {
		w := newFaultWorld(t)
		id := newID()
		if _, err := w.s.CaptureSay(ctx, w.owner.ID, SayReq{Text: "add milk to groceries", ID: id}); err != nil {
			t.Fatal(err)
		}
		return func(s *Store) error {
			_, err := s.UndoSay(ctx, w.owner.ID, id)
			return err
		}
	}, true)
}

func TestFaultsInCompletingExportingAndTheTidyUp(t *testing.T) {
	requireDB(t)
	sweepFaults(t, "complete", func() func(*Store) error {
		w := newFaultWorld(t)
		return func(s *Store) error { return s.CompleteTask(ctx, w.owner.ID, w.list, w.task) }
	}, false) // reading the person's time zone falls back to the server's on purpose, so statement 1 is not an error
	sweepFaults(t, "export", func() func(*Store) error {
		w := newFaultWorld(t)
		return func(s *Store) error { _, err := s.ExportAll(ctx, w.owner.ID, "test"); return err }
	}, true)
	sweepFaults(t, "digest", func() func(*Store) error {
		newFaultWorld(t)
		return func(s *Store) error {
			cs, err := s.DigestCandidates(ctx)
			if err != nil {
				return err
			}
			for _, c := range cs {
				if _, err := s.DigestTasks(ctx, c.UserID, "2030-01-02"); err != nil {
					return err
				}
			}
			return nil
		}
	}, false)
	sweepFaults(t, "fold", func() func(*Store) error {
		requireDB(t) // the tidy-up visits everyone, so start from nobody each time
		w := newFaultWorld(t)
		l := newID()
		mustOK(t, push(t, w.s, w.owner, w.d.list(l, "Look at later"), w.d.task(newID(), l, "read", "V", nil)))
		if _, err := w.s.db.ExecContext(ctx, `DELETE FROM schema_migrations WHERE name=$1`, FoldMarker); err != nil {
			t.Fatal(err)
		}
		return func(s *Store) error { _, err := s.FoldIntoInbox(ctx); return err }
	}, false)
	sweepFaults(t, "trash", func() func(*Store) error {
		w := newFaultWorld(t)
		mustOK(t, push(t, w.s, w.owner, w.d.change(merge.TypeTask, w.task, "deleted", true)))
		return func(s *Store) error {
			s.now = func() time.Time { return time.Now().AddDate(1, 0, 0) }
			_, err := s.PurgeTrash(ctx)
			return err
		}
	}, false)
}

func TestFaultsInRicherPushesAndTheTrash(t *testing.T) {
	requireDB(t)
	sweepFaults(t, "Push, structure", func() func(*Store) error {
		w := newFaultWorld(t)
		cat2, sub, subsub, tooDeep := newID(), newID(), newID(), newID()
		return func(s *Store) error {
			_, err := s.Push(ctx, w.editor.ID, []merge.Change{
				w.d.change(merge.TypeCategory, cat2, "list_id", w.list, "name", "Fruit", "color", "rose", "position", "X"),
				w.d.task(sub, w.list, "sub", "V", w.task),
				w.d.task(subsub, w.list, "subsub", "V", sub),
				w.d.task(tooDeep, w.list, "too deep", "V", subsub), // refused, which is also a path worth walking
				w.d.change(merge.TypeTask, w.task, "assignee", w.helper.ID, "category_id", cat2),
			})
			if err == nil {
				_, err = s.Push(ctx, w.helper.ID, []merge.Change{w.d.change(merge.TypeTask, w.task, "completed", true)})
			}
			if err == nil {
				_, err = s.Push(ctx, w.owner.ID, []merge.Change{w.d.change(merge.TypeList, w.list, "name", "Shopping", "color", "teal"), w.d.change(merge.TypeCategory, w.category, "deleted", true)})
			}
			return err
		}
	}, true)

	sweepFaults(t, "trash, lists and categories", func() func(*Store) error {
		w := newFaultWorld(t)
		gone := newID()
		mustOK(t, push(t, w.s, w.owner, w.d.list(gone, "Old"), w.d.task(newID(), gone, "stale", "V", nil),
			w.d.change(merge.TypeCategory, newID(), "list_id", gone, "name", "Old", "color", "blue", "position", "V")))
		mustOK(t, push(t, w.s, w.owner, w.d.change(merge.TypeList, gone, "deleted", true, "trashed", true),
			w.d.change(merge.TypeTask, w.kid, "deleted", true, "trashed", true), w.d.change(merge.TypeTask, w.task, "deleted", true, "trashed", true)))
		return func(s *Store) error {
			s.now = func() time.Time { return time.Now().AddDate(1, 0, 0) }
			_, err := s.PurgeTrash(ctx)
			return err
		}
	}, false)

	sweepFaults(t, "migrate", func() func(*Store) error {
		return func(s *Store) error { return MigrateOnly(ctx, s.db, nil) }
	}, false) // releasing the advisory lock at the end is best effort
}

func TestFaultsInTickingAndReminders(t *testing.T) {
	requireDB(t)
	sweepFaults(t, "complete, repeating and nested", func() func(*Store) error {
		w := newFaultWorld(t)
		rep, remID := newID(), merge.ReminderID(w.owner.ID, w.kid)
		mustOK(t, push(t, w.s, w.owner,
			w.d.change(merge.TypeTask, rep, "list_id", w.list, "parent_id", nil, "title", "bins", "position", "Y", "repeat", "weekly", "repeat_every", 1, "due_date", "2026-11-25"),
			w.d.change(merge.TypeReminder, merge.ReminderID(w.owner.ID, rep), "task_id", rep, "remind_at", "2026-11-25T12:00:00Z"),
			w.d.change(merge.TypeReminder, remID, "task_id", w.kid, "remind_at", "2026-11-25T12:00:00Z")))
		return func(s *Store) error {
			if err := s.CompleteTask(ctx, w.owner.ID, w.list, rep); err != nil {
				return err
			}
			return s.CompleteTask(ctx, w.owner.ID, w.list, w.kid) // finishing the last child finishes the parent
		}
	}, false)

	sweepFaults(t, "reminders", func() func(*Store) error {
		w := newFaultWorld(t)
		at := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
		mustOK(t, push(t, w.s, w.owner, w.d.change(merge.TypeReminder, merge.ReminderID(w.owner.ID, w.task), "task_id", w.task, "remind_at", at, "repeat", "daily")))
		return func(s *Store) error {
			if err := s.SaveSubscription(ctx, w.owner.ID, "https://push.example/1", "p", "a", "phone", "ua"); err != nil {
				return err
			}
			s.TouchSubscription(ctx, "https://push.example/1")
			if _, err := s.Subscriptions(ctx, w.owner.ID); err != nil {
				return err
			}
			due, err := s.DueReminders(ctx, time.Now())
			if err != nil {
				return err
			}
			for _, d := range due {
				if err := s.RetryReminder(ctx, d.ID, d.At, time.Now()); err != nil {
					return err
				}
				if err := s.SnoozeReminder(ctx, d.OwnerID, d.ID, time.Now().Add(time.Hour)); err != nil {
					return err
				}
				if err := s.AdvanceReminder(ctx, d, time.Now()); err != nil {
					return err
				}
				if err := s.MarkReminder(ctx, d.ID, d.At); err != nil {
					return err
				}
				if err := s.CompleteReminderTask(ctx, d.OwnerID, d.ID); err != nil {
					return err
				}
			}
			if _, err := s.SetZone(ctx, w.owner.ID, "America/New_York", time.Now()); err != nil {
				return err
			}
			if err := s.DeleteSubscription(ctx, w.owner.ID, "https://push.example/1"); err != nil {
				return err
			}
			return s.DropSubscription(ctx, "https://push.example/1")
		}
	}, false)
}

func TestFaultsInTaskHistory(t *testing.T) {
	requireDB(t)
	// A move, a joined edit, an edit taken back and a tick: every statement that writes history.
	sweepFaults(t, "history, writing", func() func(*Store) error {
		w := newFaultWorld(t)
		moved := newID()
		return func(s *Store) error {
			c := w.d.task(moved, w.list, "milk", "X", nil)
			c.Fields["moved_from"] = merge.FieldState{Value: jv(w.task), Stamp: w.d.clock.Now()}
			for _, cs := range [][]merge.Change{
				{c, w.d.change(merge.TypeTask, w.task, "deleted", true)},
				{w.d.change(merge.TypeTask, moved, "description", "a")},
				{w.d.change(merge.TypeTask, moved, "description", "ab")},
				{w.d.change(merge.TypeTask, moved, "description", "")},
			} {
				if _, err := s.Push(ctx, w.editor.ID, cs); err != nil {
					return err
				}
			}
			return nil
		}
	}, true)

	// A file added to a moved task (which carries one from the old task), removed, and brought back: every statement that
	// writes a file's history.
	sweepFaults(t, "history, files", func() func(*Store) error {
		w := newFaultWorld(t)
		blobs, err := attach.Open(filepath.Join(t.TempDir(), "files"))
		if err != nil {
			t.Fatal(err)
		}
		w.s.SetAttachments(AttachmentSettings{Blobs: blobs, MaxBytes: 1 << 20, MaxPerTask: 5})
		t.Cleanup(func() { w.s.SetAttachments(AttachmentSettings{}) })
		sum := sha256.Sum256([]byte("receipt"))
		h := hex.EncodeToString(sum[:])
		if _, err := blobs.Put(h, strings.NewReader("receipt"), 1<<20); err != nil {
			t.Fatal(err)
		}
		if err := w.s.RecordBlobUpload(ctx, w.editor.ID, h); err != nil {
			t.Fatal(err)
		}
		file := func(id, task string) merge.Change {
			return w.d.change(merge.TypeAttachment, id, "list_id", w.list, "task_id", task, "sha256", h, "size", 7, "mime", "text/plain", "added_at", "2026-12-22T10:00:00Z", "name", "receipt.txt")
		}
		first, copied, onCopy := newID(), newID(), newID()
		mustOK(t, push(t, w.s, w.editor, file(first, w.task)))
		c := w.d.task(copied, w.list, "milk", "X", nil)
		c.Fields["moved_from"] = merge.FieldState{Value: jv(w.task), Stamp: w.d.clock.Now()}
		return func(s *Store) error {
			for _, cs := range [][]merge.Change{
				{c, file(onCopy, copied)},
				{w.d.change(merge.TypeAttachment, first, "deleted", true)},
				{w.d.change(merge.TypeAttachment, first, "deleted", false)},
			} {
				if _, err := s.Push(ctx, w.editor.ID, cs); err != nil {
					return err
				}
			}
			return nil
		}
	}, true)

	// Noting who sent a file, and the daily sweep of files and of those notes.
	sweepFaults(t, "files, sent and swept", func() func(*Store) error {
		w := newFaultWorld(t)
		blobs, err := attach.Open(filepath.Join(t.TempDir(), "files"))
		if err != nil {
			t.Fatal(err)
		}
		w.s.SetAttachments(AttachmentSettings{Blobs: blobs, MaxBytes: 1 << 20, MaxPerTask: 5})
		t.Cleanup(func() { w.s.SetAttachments(AttachmentSettings{}) })
		return func(s *Store) error {
			if err := s.RecordBlobUpload(ctx, w.editor.ID, strings.Repeat("a", 64)); err != nil {
				return err
			}
			_, _, err := s.SweepAttachments(ctx)
			return err
		}
	}, true)

	// A reminder on a moved task, removed and brought back: every statement that writes a reminder's history.
	sweepFaults(t, "history, reminders", func() func(*Store) error {
		w := newFaultWorld(t)
		copied, old, rem := newID(), merge.ReminderID(w.editor.ID, w.task), newID()
		c := w.d.task(copied, w.list, "milk", "X", nil)
		c.Fields["moved_from"] = merge.FieldState{Value: jv(w.task), Stamp: w.d.clock.Now()}
		mustOK(t, push(t, w.s, w.editor, w.d.change(merge.TypeReminder, old, "task_id", w.task, "remind_at", "2031-05-04T09:00:00Z"), c))
		return func(s *Store) error {
			for _, cs := range [][]merge.Change{
				{w.d.change(merge.TypeReminder, rem, "task_id", copied, "remind_at", "2031-05-05T09:00:00Z")},
				{w.d.change(merge.TypeReminder, rem, "deleted", true)},
				{w.d.change(merge.TypeReminder, rem, "deleted", false)},
			} {
				if _, err := s.Push(ctx, w.editor.ID, cs); err != nil {
					return err
				}
			}
			return nil
		}
	}, true)

	moved := func() (*faultWorld, string) {
		w := newFaultWorld(t)
		id := newID()
		c := w.d.task(id, w.list, "milk", "X", nil)
		c.Fields["moved_from"] = merge.FieldState{Value: jv(w.task), Stamp: w.d.clock.Now()}
		mustOK(t, push(t, w.s, w.owner, c, w.d.change(merge.TypeTask, w.task, "deleted", true), w.d.change(merge.TypeTask, id, "assignee", w.editor.ID)))
		return w, id
	}
	sweepFaults(t, "history, reading and tidying", func() func(*Store) error {
		w, id := moved()
		return func(s *Store) error {
			h, err := s.History(ctx, w.editor.ID, id, "")
			if err != nil {
				return err
			}
			if _, err := s.History(ctx, w.editor.ID, id, fmt.Sprintf("%d.%d", h.Entries[0].At.UnixMicro(), h.Entries[0].ID)); err != nil {
				return err
			}
			_, err = s.PurgeHistory(ctx)
			return err
		}
	}, true)

	// Subtasks nested two deep, one moved to another list, and a repeating one ticked: every statement that reading
	// what is under a task runs.
	sweepFaults(t, "history, reading what is under a task", func() func(*Store) error {
		w := newFaultWorld(t)
		sub, deep, other, away, moved := newID(), newID(), newID(), newID(), newID()
		mustOK(t, push(t, w.s, w.owner, w.d.list(other, "Other"),
			w.d.task(sub, w.list, "eggs", "X", w.task), w.d.task(deep, w.list, "shell", "X", sub),
			w.d.task(away, w.list, "salt", "Y", w.task)))
		c := w.d.task(moved, other, "salt", "V", nil)
		c.Fields["moved_from"] = merge.FieldState{Value: jv(away), Stamp: w.d.clock.Now()}
		mustOK(t, push(t, w.s, w.owner, c, w.d.change(merge.TypeTask, away, "deleted", true)))
		mustOK(t, push(t, w.s, w.owner, w.d.change(merge.TypeTask, w.task, "repeat", "daily", "due_date", "2031-05-05"),
			w.d.change(merge.TypeTask, deep, "completed", true)))
		mustOK(t, push(t, w.s, w.owner, w.d.change(merge.TypeTask, w.task, "due_date", "2031-05-06", "last_done", "2031-05-05"),
			w.d.change(merge.TypeTask, deep, "completed", false)))
		return func(s *Store) error {
			_, err := s.History(ctx, w.owner.ID, w.task, "")
			return err
		}
	}, true)

	sweepFaultsTo(t, "history, emptying the trash", func() func(*Store) error {
		w, id := moved()
		mustOK(t, push(t, w.s, w.owner, w.d.change(merge.TypeTask, id, "deleted", true, "trashed", true)))
		return func(s *Store) error {
			s.now = func() time.Time { return time.Now().AddDate(1, 0, 0) }
			_, err := s.PurgeTrash(ctx)
			return err
		}
	}, false, 150, false)
}

// A reminder made for someone, then followed to the next person when the task changes hands, announced, snoozed and
// repeated: every statement of those paths, failed in turn.
func TestFaultsInRemindersForSomeone(t *testing.T) {
	requireDB(t)
	sweepFaults(t, "reminders for someone", func() func(*Store) error {
		w := newFaultWorld(t)
		past := time.Now().UTC().Add(-time.Minute).Truncate(time.Second).Format(time.RFC3339)
		mine, theirs := newID(), newID()
		mustOK(t, push(t, w.s, w.owner,
			w.d.change(merge.TypeTask, w.task, "assignee", w.helper.ID),
			w.d.change(merge.TypeReminder, theirs, "task_id", w.task, "remind_at", past, "for_user", w.helper.ID, "tz", "UTC")))
		return func(s *Store) error {
			// made for someone (the checks on whom), and re-pointed when the task is given to the editor
			if _, err := s.Push(ctx, w.owner.ID, []merge.Change{
				w.d.change(merge.TypeReminder, mine, "task_id", w.task, "remind_at", past, "for_user", w.editor.ID, "tz", "UTC"),
				w.d.change(merge.TypeTask, w.task, "assignee", w.editor.ID),
			}); err != nil {
				return err
			}
			if _, err := s.Pull(ctx, w.editor.ID, nil); err != nil {
				return err
			}
			due, err := s.DueReminders(ctx, time.Now())
			if err != nil {
				return err
			}
			if _, err := s.DueNags(ctx, time.Now()); err != nil {
				return err
			}
			if len(due) > 0 {
				if err := s.SnoozeReminder(ctx, w.editor.ID, mine, time.Now().Add(time.Hour)); err != nil {
					return err
				}
			}
			_, err = s.Push(ctx, w.editor.ID, []merge.Change{w.d.change(merge.TypeReminder, mine, "acked_for", past)})
			return err
		}
	}, false)
}

func TestFaultsInThePointExistingRemindersMigration(t *testing.T) {
	requireDB(t)
	sweepFaults(t, "reminders follow assignee", func() func(*Store) error {
		w := newFaultWorld(t)
		soon := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Second).Format(time.RFC3339)
		mustOK(t, push(t, w.s, w.owner,
			w.d.change(merge.TypeTask, w.task, "assignee", w.editor.ID),
			w.d.change(merge.TypeReminder, newID(), "task_id", w.task, "remind_at", soon, "tz", "UTC")))
		if _, err := w.s.db.ExecContext(ctx, `DELETE FROM schema_migrations WHERE name=$1`, ReminderFollowMarker); err != nil {
			t.Fatal(err)
		}
		return func(s *Store) error {
			_, err := s.RemindersFollowAssignee(ctx)
			return err
		}
	}, true)
}

func TestFaultsInTheRESTAPI(t *testing.T) {
	requireDB(t)
	sweepFaults(t, "the REST API, reading", func() func(*Store) error {
		w := newFaultWorld(t)
		rem := newID()
		mustOK(t, push(t, w.s, w.owner, w.d.change(merge.TypeReminder, rem, "task_id", w.task, "remind_at", time.Now().UTC().Add(time.Hour).Format(time.RFC3339), "tz", "UTC")))
		return func(s *Store) error {
			u := w.owner.ID
			if _, err := s.APILists(ctx, u); err != nil {
				return err
			}
			if _, err := s.APIList(ctx, u, w.list); err != nil {
				return err
			}
			done := false
			if _, _, err := s.APITasks(ctx, u, w.list, TaskFilter{Done: &done, Q: "a", Parent: "top"}, "", 10); err != nil {
				return err
			}
			if _, err := s.APITask(ctx, u, w.task); err != nil {
				return err
			}
			if _, err := s.APICategories(ctx, u, w.list); err != nil {
				return err
			}
			if _, err := s.APIReminders(ctx, u, w.task); err != nil {
				return err
			}
			_, err := s.APIChanges(ctx, u, "")
			return err
		}
	}, true)

	sweepFaultsTo(t, "the REST API, writing", func() func(*Store) error {
		w := newFaultWorld(t)
		return func(s *Store) error {
			u := w.owner.ID
			l, _, err := s.APICreateList(ctx, u, NewListIn{ID: newID(), Name: "Via API"})
			if err != nil {
				return err
			}
			if _, err := s.APIPatchList(ctx, u, l.ID, map[string]json.RawMessage{"name": jv("Renamed")}); err != nil {
				return err
			}
			tk, _, err := s.APICreateTask(ctx, u, l.ID, NewTaskIn{ID: newID(), Fields: map[string]json.RawMessage{"title": jv("milk")}})
			if err != nil {
				return err
			}
			if _, err := s.APIPatchTask(ctx, u, tk.ID, "", map[string]json.RawMessage{"description": jv("2%")}); err != nil {
				return err
			}
			r, err := s.APICreateReminder(ctx, u, tk.ID, newID(), map[string]json.RawMessage{"remind_at": jv(time.Now().UTC().Add(time.Hour).Format(time.RFC3339))})
			if err != nil {
				return err
			}
			if err := s.APIDeleteReminder(ctx, u, r.ID); err != nil {
				return err
			}
			if err := s.APIDeleteTask(ctx, u, tk.ID); err != nil {
				return err
			}
			return s.APIDeleteList(ctx, u, l.ID)
		}
	}, false, 300, true)
}

func TestFaultsInTheInboxTidyUp(t *testing.T) {
	requireDB(t)
	sweepFaultsTo(t, "fold into the inbox", func() func(*Store) error {
		w := foldSetup(t)
		a, done := newID(), newID()
		mustOK(t, push(t, w.s, w.u,
			w.d.list(w.inbox, "Inbox"),
			w.d.list(w.later, "Look at Later"),
			w.d.task(a, w.later, "Read this", "V", nil),
			w.d.change(merge.TypeTask, done, "list_id", w.later, "parent_id", nil, "title", "Finished one", "position", "W", "completed", true),
			w.d.list(w.review, "needs review"), w.d.task(newID(), w.review, "Check the thing", "V", nil),
		))
		return func(s *Store) error {
			_, err := s.FoldIntoInbox(ctx)
			return err
		}
	}, false, 400, false)
}

func TestFaultsInKeysHistoryAndMembers(t *testing.T) {
	requireDB(t)
	sweepFaultsTo(t, "access keys", func() func(*Store) error {
		w := newFaultWorld(t)
		return func(s *Store) error {
			u := w.owner.ID
			tok, k, err := s.CreateKey(ctx, u, KeyIn{Label: "script", Scopes: []string{"read", "write"}, Lists: []string{w.list}})
			if err != nil {
				return err
			}
			if _, _, err := s.KeyUser(ctx, tok); err != nil {
				return err
			}
			if _, err := s.Tokens(ctx, u); err != nil {
				return err
			}
			if _, err := s.RenameToken(ctx, u, k.ID, "renamed"); err != nil {
				return err
			}
			_, _, err = s.RotateToken(ctx, u, k.ID)
			return err
		}
	}, false, 200, true)

	sweepFaultsTo(t, "history, reading, members and conflicts", func() func(*Store) error {
		w := newFaultWorld(t)
		mustOK(t, push(t, w.s, w.owner, w.d.change(merge.TypeTask, w.task, "title", "renamed"), w.d.change(merge.TypeTask, w.task, "description", "x")))
		mustOK(t, push(t, w.s, w.editor, w.d.change(merge.TypeTask, w.task, "completed", true)))
		return func(s *Store) error {
			if _, err := s.History(ctx, w.owner.ID, w.task, ""); err != nil {
				return err
			}
			if _, err := s.ListMembers(ctx, w.owner.ID, w.list); err != nil {
				return err
			}
			_, err := s.Conflicts(ctx, w.owner.ID)
			return err
		}
	}, false, 200, true)
}
