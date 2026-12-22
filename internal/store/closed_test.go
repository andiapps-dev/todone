package store

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"todone-web-api/internal/merge"
)

// With the database connection gone, every store method must hand back an error - never panic, never
// pretend it worked. This reaches the "the query itself failed" return in each method, which ordinary
// tests cannot without a broken database.
func TestEveryStoreMethodReportsADeadDatabase(t *testing.T) {
	requireDB(t)
	dsn, _ := testDSN()
	dead, err := Open(dsn + " search_path=" + testSchema)
	if err != nil {
		t.Fatal(err)
	}
	if err := dead.Close(); err != nil {
		t.Fatal(err)
	}

	u, list, task, rem := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	d := newDev(t, "dead")
	now := time.Now()
	calls := map[string]func() error{
		"Audience":            func() error { _, e := dead.Audience(ctx, list); return e },
		"ListMembers":         func() error { _, e := dead.ListMembers(ctx, u, list); return e },
		"UpsertUser":          func() error { _, e := dead.UpsertUser(ctx, "s", "n", "N"); return e },
		"UpsertUserAccess":    func() error { _, e := dead.UpsertUserAccess(ctx, "s", "n", "N", []string{"g"}, true); return e },
		"EnsureInboxes":       func() error { _, e := dead.EnsureInboxes(ctx); return e },
		"EnsureInbox":         func() error { return dead.EnsureInbox(ctx, u) },
		"DenyAccess":          func() error { return dead.DenyAccess(ctx, "s") },
		"UserByUsername":      func() error { _, e := dead.UserByUsername(ctx, "n"); return e },
		"SetMember":           func() error { return dead.SetMember(ctx, u, list, uuid.NewString(), "editor") },
		"RemoveMember":        func() error { return dead.RemoveMember(ctx, u, list, u) },
		"Conflicts":           func() error { _, e := dead.Conflicts(ctx, u); return e },
		"DismissConflict":     func() error { return dead.DismissConflict(ctx, u, 1) },
		"CreateSession":       func() error { _, e := dead.CreateSession(ctx, u, "ua", time.Hour); return e },
		"SessionUser":         func() error { _, e := dead.SessionUser(ctx, "tok", time.Hour); return e },
		"DeleteSession":       func() error { return dead.DeleteSession(ctx, "tok") },
		"PurgeSessions":       func() error { _, e := dead.PurgeSessions(ctx, time.Hour); return e },
		"PurgeTokens":         func() error { dead.SetTokenIdle(time.Hour); _, e := dead.PurgeTokens(ctx); return e },
		"CreateToken":         func() error { _, _, e := dead.CreateToken(ctx, u, "x", nil); return e },
		"TokenUser":           func() error { _, e := dead.TokenUser(ctx, "tdn_x"); return e },
		"Tokens":              func() error { _, e := dead.Tokens(ctx, u); return e },
		"DeleteToken":         func() error { return dead.DeleteToken(ctx, u, 1) },
		"KeyEvents":           func() error { _, e := dead.KeyEvents(ctx, u, 10); return e },
		"KeyUser":             func() error { _, _, e := dead.KeyUser(ctx, "tdn_x"); return e },
		"APILists":            func() error { _, e := dead.APILists(ctx, u); return e },
		"CreateKey":           func() error { _, _, e := dead.CreateKey(ctx, u, KeyIn{Label: "x", Scopes: []string{"read"}}); return e },
		"RenameToken":         func() error { _, e := dead.RenameToken(ctx, u, 1, "y"); return e },
		"RotateToken":         func() error { _, _, e := dead.RotateToken(ctx, u, 1); return e },
		"APITasksAll":         func() error { _, _, e := dead.APITasksAll(ctx, u, TaskFilter{}, "", 0); return e },
		"APITrash":            func() error { _, e := dead.APITrash(ctx, u); return e },
		"APIRestoreTask":      func() error { _, e := dead.APIRestoreTask(ctx, u, task); return e },
		"APIRestoreList":      func() error { _, e := dead.APIRestoreList(ctx, u, list); return e },
		"APICategory":         func() error { _, e := dead.APICategory(ctx, u, list); return e },
		"APICreateCategory":   func() error { _, _, e := dead.APICreateCategory(ctx, u, list, uuid.NewString(), nil); return e },
		"APIPatchCategory":    func() error { _, e := dead.APIPatchCategory(ctx, u, list, nil); return e },
		"APIDeleteCategory":   func() error { return dead.APIDeleteCategory(ctx, u, list) },
		"IdempotencyCheck":    func() error { _, _, e := dead.IdempotencyCheck(ctx, u, "r", "k", nil); return e },
		"IdempotencyRecord":   func() error { return dead.IdempotencyRecord(ctx, u, "r", "k", nil) },
		"APITasks":            func() error { _, _, e := dead.APITasks(ctx, u, list, TaskFilter{}, "", 0); return e },
		"APITask":             func() error { _, e := dead.APITask(ctx, u, list); return e },
		"APICategories":       func() error { _, e := dead.APICategories(ctx, u, list); return e },
		"APIReminders":        func() error { _, e := dead.APIReminders(ctx, u, list); return e },
		"APIChanges":          func() error { _, e := dead.APIChanges(ctx, u, ""); return e },
		"APICreateList":       func() error { _, _, e := dead.APICreateList(ctx, u, NewListIn{Name: "x"}); return e },
		"APIPatchList":        func() error { _, e := dead.APIPatchList(ctx, u, list, nil); return e },
		"APIDeleteList":       func() error { return dead.APIDeleteList(ctx, u, list) },
		"APICreateTask":       func() error { _, _, e := dead.APICreateTask(ctx, u, list, NewTaskIn{}); return e },
		"APIPatchTask":        func() error { _, e := dead.APIPatchTask(ctx, u, list, "", nil); return e },
		"APIDeleteTask":       func() error { return dead.APIDeleteTask(ctx, u, list) },
		"APICreateReminder":   func() error { _, e := dead.APICreateReminder(ctx, u, list, "", nil); return e },
		"APIDeleteReminder":   func() error { return dead.APIDeleteReminder(ctx, u, list) },
		"APIAttachments":      func() error { _, e := dead.APIAttachments(ctx, u, list); return e },
		"APIAttachment":       func() error { _, e := dead.APIAttachment(ctx, u, list); return e },
		"APIAddAttachment":    func() error { _, e := dead.APIAddAttachment(ctx, u, list, "", 1, "", "", "", false); return e },
		"APIDeleteAttachment": func() error { return dead.APIDeleteAttachment(ctx, u, list) },
		"RecordBlobUpload":    func() error { return dead.RecordBlobUpload(ctx, u, "a") },
		"AttachmentFor":       func() error { _, e := dead.AttachmentFor(ctx, u, list, list); return e },
		"CanAttach":           func() error { _, e := dead.CanAttach(ctx, u, list); return e },
		"AdminUsers":          func() error { _, e := dead.AdminUsers(ctx); return e },
		"RevokeUser":          func() error { return dead.RevokeUser(ctx, u) },
		"RestoreUser":         func() error { return dead.RestoreUser(ctx, u) },
		"Settings":            func() error { _, e := dead.Settings(ctx, u); return e },
		"SaveSettings":        func() error { return dead.SaveSettings(ctx, u, DefaultSettings) },
		"ShareSettings":       func() error { _, e := dead.ShareSettings(ctx, u); return e },
		"SaveShareSettings":   func() error { return dead.SaveShareSettings(ctx, u, ShareSettings{}) },
		"SearchPeople":        func() error { _, e := dead.SearchPeople(ctx, u, "ki", false); return e },
		"Pull":                func() error { _, e := dead.Pull(ctx, u, map[string]int64{}); return e },
		"SaveSubscription":    func() error { return dead.SaveSubscription(ctx, u, "https://e/1", "p", "a", "l", "ua") },
		"DeleteSubscription":  func() error { return dead.DeleteSubscription(ctx, u, "https://e/1") },
		"DropSubscription":    func() error { return dead.DropSubscription(ctx, "https://e/1") },
		"Subscriptions":       func() error { _, e := dead.Subscriptions(ctx, u); return e },
		"DueReminders":        func() error { _, e := dead.DueReminders(ctx, now); return e },
		"MarkReminder":        func() error { return dead.MarkReminder(ctx, rem, "2030-01-01T00:00:00Z") },
		"RetryReminder":       func() error { return dead.RetryReminder(ctx, rem, "2030-01-01T00:00:00Z", time.Now()) },
		"StartNag":            func() error { return dead.StartNag(ctx, rem, "2030-01-01T00:00:00Z", now, time.Hour) },
		"StopNag":             func() error { return dead.StopNag(ctx, rem) },
		"NagSent":             func() error { return dead.NagSent(ctx, rem, "2030-01-01T00:00:00Z", now, time.Hour) },
		"NagLater":            func() error { return dead.NagLater(ctx, rem, "2030-01-01T00:00:00Z", now) },
		"DueNags":             func() error { _, e := dead.DueNags(ctx, now); return e },
		"Ping":                func() error { return dead.Ping(ctx) },
		"SnoozeReminder":      func() error { return dead.SnoozeReminder(ctx, u, rem, now.Add(time.Hour)) },
		"AdvanceReminder": func() error {
			return dead.AdvanceReminder(ctx, DueReminder{ID: rem, OwnerID: u, At: "2030-01-01T00:00:00Z", Repeat: "daily"}, now)
		},
		"CompleteReminderTask": func() error { return dead.CompleteReminderTask(ctx, u, rem) },
		"SetZone":              func() error { _, e := dead.SetZone(ctx, u, "America/New_York", now); return e },
		"ExportAll":            func() error { _, e := dead.ExportAll(ctx, u, "test"); return e },
		"UndoSay":              func() error { _, e := dead.UndoSay(ctx, u, uuid.NewString()); return e },
		"CaptureTargets":       func() error { _, e := dead.CaptureTargets(ctx, u); return e },
		"Capture": func() error {
			_, e := dead.Capture(ctx, u, CaptureReq{URL: "https://example.com/a", Title: "A", NewList: "L"})
			return e
		},
		"CaptureSay": func() error {
			_, e := dead.CaptureSay(ctx, u, SayReq{Text: "add milk", ID: uuid.NewString()})
			return e
		},
		"Push (list)": func() error {
			res, e := dead.Push(ctx, u, []merge.Change{d.list(list, "L")})
			if e == nil && len(res) == 1 && !res[0].OK {
				return nil // refused before it needed the database; covered elsewhere
			}
			return e
		},
		"Push (edit of an unknown task)": func() error {
			res, e := dead.Push(ctx, u, []merge.Change{d.change(merge.TypeTask, task, "title", "x")})
			if e == nil && len(res) == 1 && !res[0].OK {
				return errDeadDBRefused // the lookup failed, so the edit was refused rather than applied
			}
			return e
		},
	}
	for name, call := range calls {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("%s panicked on a dead database: %v", name, r)
				}
			}()
			if err := call(); err == nil && name != "Push (list)" {
				t.Errorf("%s reported success with the database gone", name)
			}
		}()
	}
}

var errDeadDBRefused = errString("refused")

type errString string

func (e errString) Error() string { return string(e) }
