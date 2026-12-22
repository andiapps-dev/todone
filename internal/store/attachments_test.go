package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"todone-web-api/internal/attach"
	"todone-web-api/internal/merge"
)

// Attachments: a file on a task. The row says which file; the bytes are kept by package attach and must be there before
// the row is accepted. Everyone on the list sees them, a viewer only looks, and a helper takes away only their own.

type attWorld struct {
	*opWorld
	blobs *attach.Store
}

func attSetup(t *testing.T) *attWorld {
	t.Helper()
	w := opSetup(t)
	blobs, err := attach.Open(filepath.Join(t.TempDir(), "files"))
	if err != nil {
		t.Fatal(err)
	}
	w.s.SetAttachments(AttachmentSettings{Blobs: blobs, MaxBytes: 1 << 20, MaxPerTask: 5})
	realNow := w.s.now
	t.Cleanup(func() { w.s.SetAttachments(AttachmentSettings{}); w.s.now = realNow }) // the store is shared: leave it as found
	return &attWorld{opWorld: w, blobs: blobs}
}

// upload keeps a file and its thumbnail on the server and returns its hash and size.
func (w *attWorld) upload(t *testing.T, body string) (string, int) {
	t.Helper()
	sum := sha256.Sum256([]byte(body))
	h := hex.EncodeToString(sum[:])
	if _, err := w.blobs.Put(h, strings.NewReader(body), 1<<20); err != nil {
		t.Fatal(err)
	}
	if _, err := w.blobs.PutThumb(h, strings.NewReader("thumb"), 1000); err != nil {
		t.Fatal(err)
	}
	for _, u := range []User{w.owner, w.editor, w.helper} { // the people who send files in these tests
		if err := w.s.RecordBlobUpload(ctx, u.ID, h); err != nil {
			t.Fatal(err)
		}
	}
	return h, len(body)
}

func (d *dev) attachment(id, listID, taskID, sha string, size int, name string) merge.Change {
	return d.change(merge.TypeAttachment, id, "list_id", listID, "task_id", taskID, "sha256", sha, "size", size, "mime", "image/png",
		"has_thumb", true, "added_at", "2026-12-22T10:00:00Z", "name", name)
}

func (w *attWorld) attachRow(t *testing.T, who User, d *dev, taskID, body, name string) (string, []ChangeResult) {
	t.Helper()
	h, n := w.upload(t, body)
	if err := w.s.RecordBlobUpload(ctx, who.ID, h); err != nil {
		t.Fatal(err)
	}
	id := newID()
	return id, push(t, w.s, who, d.attachment(id, w.list, taskID, h, n, name))
}

func (w *attWorld) field(t *testing.T, id, field string) string {
	t.Helper()
	for _, e := range pull(t, w.s, w.owner, nil).Entities {
		if e.Type == merge.TypeAttachment && e.ID == id {
			return string(e.Fields[field].Value)
		}
	}
	return ""
}

func TestAnEditorAttachesAFileAndEveryoneOnTheListSeesIt(t *testing.T) {
	w := attSetup(t)
	id, res := w.attachRow(t, w.editor, w.dEditor, w.task, "a screenshot", "shot.png")
	mustOK(t, res)
	for _, who := range []User{w.owner, w.helper, w.viewer} {
		var seen bool
		for _, e := range pull(t, w.s, who, nil).Entities {
			seen = seen || (e.Type == merge.TypeAttachment && e.ID == id && string(e.Fields["name"].Value) == `"shot.png"`)
		}
		if !seen {
			t.Errorf("%s does not see the attachment", who.Username)
		}
	}
	// a stranger sees nothing of it
	for _, e := range pull(t, w.s, w.stranger, nil).Entities {
		if e.Type == merge.TypeAttachment {
			t.Error("a stranger was sent an attachment")
		}
	}
	// turning it is shared: anyone who can work on the list may, and everyone sees it
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeAttachment, id, "rotation", 90)))
	if got := w.field(t, id, "rotation"); got != "90" {
		t.Errorf("rotation = %s", got)
	}
	mustOK(t, push(t, w.s, w.helper, w.dOp.change(merge.TypeAttachment, id, "rotation", 180)))
	if got := w.field(t, id, "rotation"); got != "180" {
		t.Errorf("rotation after a helper turned it = %s", got)
	}
}

func TestWhoMayAttachAndChangeAttachments(t *testing.T) {
	w := attSetup(t)
	h, n := w.upload(t, "shared file")
	mine := newID()
	mustOK(t, push(t, w.s, w.helper, w.dOp.attachment(mine, w.list, w.task, h, n, "helper.png"))) // a helper adds
	theirs := newID()
	mustOK(t, push(t, w.s, w.editor, w.dEditor.attachment(theirs, w.list, w.task, h, n, "editor.png")))

	for name, tc := range map[string]struct {
		who User
		d   *dev
		c   merge.Change
	}{
		"a viewer adds one":            {w.viewer, w.dViewer, w.dViewer.attachment(newID(), w.list, w.task, h, n, "v.png")},
		"a viewer turns one":           {w.viewer, w.dViewer, w.dViewer.change(merge.TypeAttachment, theirs, "rotation", 90)},
		"a viewer deletes one":         {w.viewer, w.dViewer, w.dViewer.change(merge.TypeAttachment, theirs, "deleted", true)},
		"a stranger adds one":          {w.stranger, newDev(t, "sid3"), newDev(t, "sid3").attachment(newID(), w.list, w.task, h, n, "s.png")},
		"one in someone's list":        {w.editor, w.dEditor, w.dEditor.attachment(newID(), w.otherList, w.other, h, n, "o.png")},
		"a helper deletes an editor's": {w.helper, w.dOp, w.dOp.change(merge.TypeAttachment, theirs, "deleted", true)},
		"a helper renames an editor's": {w.helper, w.dOp, w.dOp.change(merge.TypeAttachment, theirs, "name", "mine.png")},
		"the file changed":             {w.editor, w.dEditor, w.dEditor.change(merge.TypeAttachment, theirs, "sha256", strings.Repeat("a", 64))},
		"moved to another task":        {w.editor, w.dEditor, w.dEditor.change(merge.TypeAttachment, theirs, "task_id", w.repeating)},
		"moved to another list":        {w.editor, w.dEditor, w.dEditor.change(merge.TypeAttachment, theirs, "list_id", w.otherList)},
		"a made-up rotation":           {w.editor, w.dEditor, w.dEditor.change(merge.TypeAttachment, theirs, "rotation", 45)},
		"an empty name":                {w.editor, w.dEditor, w.dEditor.change(merge.TypeAttachment, theirs, "name", "")},
		"a name that is too long":      {w.editor, w.dEditor, w.dEditor.change(merge.TypeAttachment, theirs, "name", strings.Repeat("x", merge.MaxAttachmentName+1))},
		"a made-up field":              {w.editor, w.dEditor, w.dEditor.change(merge.TypeAttachment, theirs, "owner", "me")},
		"a hash that is not a hash":    {w.editor, w.dEditor, w.dEditor.attachment(newID(), w.list, w.task, "../../etc/passwd", n, "x.png")},
		"a negative size":              {w.editor, w.dEditor, w.dEditor.attachment(newID(), w.list, w.task, h, -1, "x.png")},
	} {
		if msg := refused(push(t, w.s, tc.who, tc.c)); msg == "" {
			t.Errorf("%s was accepted", name)
		}
	}
	// what each may do
	mustOK(t, push(t, w.s, w.helper, w.dOp.change(merge.TypeAttachment, mine, "name", "renamed.png")))
	mustOK(t, push(t, w.s, w.helper, w.dOp.change(merge.TypeAttachment, mine, "deleted", true)))
	mustOK(t, push(t, w.s, w.editor, w.dEditor.change(merge.TypeAttachment, mine, "deleted", false)))
	mustOK(t, push(t, w.s, w.editor, w.dEditor.change(merge.TypeAttachment, theirs, "name", "editor-renamed.png")))
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeAttachment, theirs, "deleted", true)))
}

func TestAnAttachmentIsOnlyAcceptedWhenItsFileIsThere(t *testing.T) {
	w := attSetup(t)
	h, n := w.upload(t, "real file")
	missing := strings.Repeat("b", 64)

	for name, tc := range map[string]struct {
		c    merge.Change
		want string
	}{
		"no file uploaded":       {w.dEditor.attachment(newID(), w.list, w.task, missing, n, "x.png"), "has not been uploaded"},
		"the wrong size":         {w.dEditor.attachment(newID(), w.list, w.task, h, n+1, "x.png"), "has not been uploaded"},
		"a task that is not":     {w.dEditor.attachment(newID(), w.list, newID(), h, n, "x.png"), "task not found"},
		"a task in another list": {w.dEditor.attachment(newID(), w.list, w.other, h, n, "x.png"), "task not found"},
		"a list that differs":    {w.dEditor.change(merge.TypeAttachment, newID(), "list_id", w.otherList, "task_id", w.task, "sha256", h, "size", n, "added_at", "2026-12-22T10:00:00Z", "name", "x"), ""},
	} {
		msg := refused(push(t, w.s, w.editor, tc.c))
		if msg == "" || !strings.Contains(msg, tc.want) {
			t.Errorf("%s: %q, want it to say %q", name, msg, tc.want)
		}
	}
	// a thumbnail that was promised must be there too
	noThumb := newID()
	sum := sha256.Sum256([]byte("no thumb"))
	hn := hex.EncodeToString(sum[:])
	if _, err := w.blobs.Put(hn, strings.NewReader("no thumb"), 100); err != nil {
		t.Fatal(err)
	}
	if msg := refused(push(t, w.s, w.editor, w.dEditor.attachment(noThumb, w.list, w.task, hn, 8, "x.png"))); !strings.Contains(msg, "thumbnail") {
		t.Errorf("a promised thumbnail that is missing: %q", msg)
	}
	// and a deleted task takes no more
	del := newID()
	mustOK(t, push(t, w.s, w.owner, w.dOwner.task(del, w.list, "Gone", "W", nil), w.dOwner.change(merge.TypeTask, del, "deleted", true)))
	if msg := refused(push(t, w.s, w.editor, w.dEditor.attachment(newID(), w.list, del, h, n, "x.png"))); !strings.Contains(msg, "deleted") {
		t.Errorf("a deleted task: %q", msg)
	}
}

func TestATaskHoldsAtMostFiveAttachmentsAndADeletedOneFreesASlot(t *testing.T) {
	w := attSetup(t)
	var ids []string
	for i := 0; i < 5; i++ {
		id, res := w.attachRow(t, w.editor, w.dEditor, w.task, fmt.Sprintf("file %d", i), fmt.Sprintf("f%d.png", i))
		mustOK(t, res)
		ids = append(ids, id)
	}
	if _, res := w.attachRow(t, w.editor, w.dEditor, w.task, "one too many", "x.png"); !strings.Contains(refused(res), "at most 5") {
		t.Fatalf("the sixth: %q", refused(res))
	}
	// another task has its own five
	if _, res := w.attachRow(t, w.editor, w.dEditor, w.sub, "on the subtask", "sub.png"); refused(res) != "" {
		t.Fatalf("a subtask shares the limit: %q", refused(res))
	}
	mustOK(t, push(t, w.s, w.editor, w.dEditor.change(merge.TypeAttachment, ids[0], "deleted", true)))
	if _, res := w.attachRow(t, w.editor, w.dEditor, w.task, "now there is room", "y.png"); refused(res) != "" {
		t.Fatalf("after a delete: %q", refused(res))
	}
}

func TestTheLimitsComeFromTheSettings(t *testing.T) {
	w := attSetup(t)
	w.s.SetAttachments(AttachmentSettings{Blobs: w.blobs, MaxBytes: 10, MaxPerTask: 1})
	if _, res := w.attachRow(t, w.editor, w.dEditor, w.task, "this is longer than ten bytes", "big.png"); !strings.Contains(refused(res), "too big") {
		t.Fatalf("a file over the limit: %q", refused(res))
	}
	if _, res := w.attachRow(t, w.editor, w.dEditor, w.task, "small", "a.png"); refused(res) != "" {
		t.Fatalf("a small one: %q", refused(res))
	}
	if _, res := w.attachRow(t, w.editor, w.dEditor, w.task, "second", "b.png"); !strings.Contains(refused(res), "at most 1") {
		t.Fatalf("a second: %q", refused(res))
	}
	w.s.SetAttachments(AttachmentSettings{}) // switched off
	if _, res := w.attachRow(t, w.editor, w.dEditor, w.sub, "x", "c.png"); !strings.Contains(refused(res), "not set up") {
		t.Fatalf("with attachments off: %q", refused(res))
	}
}

func TestAttachmentForFindsAFileOnlyForSomeoneOnTheList(t *testing.T) {
	w := attSetup(t)
	id, res := w.attachRow(t, w.editor, w.dEditor, w.task, "my file", "doc.pdf")
	mustOK(t, res)
	mustOK(t, push(t, w.s, w.editor, w.dEditor.change(merge.TypeAttachment, id, "rotation", 270)))
	for _, who := range []User{w.owner, w.editor, w.helper, w.viewer} {
		a, err := w.s.AttachmentFor(ctx, who.ID, w.list, id)
		if err != nil || a.Name != "doc.pdf" || a.Rotation != 270 || a.Size != int64(len("my file")) || !a.HasThumb || a.TaskID != w.task || a.SHA256 == "" {
			t.Errorf("%s: %+v %v", who.Username, a, err)
		}
	}
	for name, c := range map[string]struct{ user, list, id string }{
		"a stranger":        {w.stranger.ID, w.list, id},
		"the wrong list":    {w.owner.ID, w.otherList, id},
		"an id that is not": {w.owner.ID, w.list, newID()},
	} {
		if _, err := w.s.AttachmentFor(ctx, c.user, c.list, c.id); err != ErrNotFound {
			t.Errorf("%s: %v", name, err)
		}
	}
	// once deleted it is gone, and so is one on a deleted task
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeAttachment, id, "deleted", true)))
	if _, err := w.s.AttachmentFor(ctx, w.owner.ID, w.list, id); err != ErrNotFound {
		t.Errorf("a deleted attachment: %v", err)
	}
	id2, res := w.attachRow(t, w.editor, w.dEditor, w.sub, "another", "b.png")
	mustOK(t, res)
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeTask, w.sub, "deleted", true)))
	if _, err := w.s.AttachmentFor(ctx, w.owner.ID, w.list, id2); err != ErrNotFound {
		t.Errorf("an attachment of a deleted task: %v", err)
	}
}

func TestCanAttachIsForEveryoneButViewersAndStrangers(t *testing.T) {
	w := attSetup(t)
	for who, want := range map[User]bool{w.owner: true, w.editor: true, w.helper: true, w.viewer: false, w.stranger: false} {
		if got, err := w.s.CanAttach(ctx, who.ID, w.list); err != nil || got != want {
			t.Errorf("%s: %v, %v", who.Username, got, err)
		}
	}
}

func TestSweepKeepsFilesAttachmentsNameAndRemovesTheRest(t *testing.T) {
	w := attSetup(t)
	keepID, res := w.attachRow(t, w.editor, w.dEditor, w.task, "kept", "keep.png")
	mustOK(t, res)
	delID, res := w.attachRow(t, w.editor, w.dEditor, w.task, "deleted", "del.png")
	mustOK(t, res)
	mustOK(t, push(t, w.s, w.editor, w.dEditor.change(merge.TypeAttachment, delID, "deleted", true)))
	orphan, _ := w.upload(t, "never attached")
	keep := w.field(t, keepID, "sha256")
	gone := w.field(t, delID, "sha256")

	// a minute in, nothing is old enough to go (an Undo, or a row still on its way)
	if n, _, err := w.s.SweepAttachments(ctx); err != nil || n != 0 {
		t.Fatalf("too early: %d %v", n, err)
	}
	later := time.Now().Add(48 * time.Hour)
	w.s.now = func() time.Time { return later }
	old := time.Now().Add(-48 * time.Hour)
	_ = filepath.WalkDir(w.blobs.Dir(), func(p string, d os.DirEntry, _ error) error {
		if d != nil && !d.IsDir() {
			_ = os.Chtimes(p, old, old)
		}
		return nil
	})
	n, _, err := w.s.SweepAttachments(ctx)
	if err != nil || n != 4 { // the deleted one and the never-attached one, each with its thumbnail
		t.Fatalf("swept %d files, %v", n, err)
	}
	for sha, want := range map[string]bool{strings.Trim(keep, `"`): true, strings.Trim(gone, `"`): false, orphan: false} {
		_, err := w.blobs.Size(sha, false)
		if (err == nil) != want {
			t.Errorf("%s.. present=%v want %v", sha[:6], err == nil, want)
		}
	}
	// the same file under two rows stays while either wants it
	w.s.now = time.Now
	a, res := w.attachRow(t, w.editor, w.dEditor, w.task, "twice", "one.png")
	mustOK(t, res)
	b, res := w.attachRow(t, w.editor, w.dEditor, w.task, "twice", "two.png")
	mustOK(t, res)
	mustOK(t, push(t, w.s, w.editor, w.dEditor.change(merge.TypeAttachment, a, "deleted", true)))
	w.s.now = func() time.Time { return later }
	if _, _, err := w.s.SweepAttachments(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := w.blobs.Size(strings.Trim(w.field(t, b, "sha256"), `"`), false); err != nil {
		t.Errorf("a file another attachment still names was removed: %v", err)
	}
}

func TestEmptyingTheTrashEmptiesTheAttachmentsOfTheTaskToo(t *testing.T) {
	w := attSetup(t)
	id, res := w.attachRow(t, w.editor, w.dEditor, w.sub, "in the trash", "t.png")
	mustOK(t, res)
	kept, res := w.attachRow(t, w.editor, w.dEditor, w.task, "stays", "k.png")
	mustOK(t, res)
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeTask, w.sub, "deleted", true, "trashed", true)))
	later := time.Now().Add(31 * 24 * time.Hour)
	w.s.now = func() time.Time { return later }
	if n, err := w.s.PurgeTrash(ctx); err != nil || n != 1 {
		t.Fatalf("emptied %d, %v", n, err)
	}
	for _, e := range pull(t, w.s, w.owner, nil).Entities {
		if e.Type != merge.TypeAttachment {
			continue
		}
		_, hasName := e.Fields["name"]
		_, hasSHA := e.Fields["sha256"]
		switch e.ID {
		case id:
			if hasName || hasSHA || string(e.Fields["deleted"].Value) != "true" || e.Fields["task_id"].Stamp == "" {
				t.Errorf("the trashed task's attachment is not a bare stub: %v", e.Fields)
			}
		case kept:
			if !hasName || !hasSHA {
				t.Errorf("another task's attachment was emptied")
			}
		}
	}
	// the emptied row cannot be filled in again with a file of the sender's choosing
	h2, n2 := w.upload(t, "another file")
	revive := w.dEditor.change(merge.TypeAttachment, id, "sha256", h2, "size", n2, "mime", "text/plain", "name", "back.png", "deleted", false)
	if msg := refused(push(t, w.s, w.editor, revive)); msg == "" {
		t.Error("an attachment the Trash emptied was filled in again")
	}
	// and its file goes with the next sweep
	old := time.Now().Add(-48 * time.Hour)
	_ = filepath.WalkDir(w.blobs.Dir(), func(p string, d os.DirEntry, _ error) error {
		if d != nil && !d.IsDir() {
			_ = os.Chtimes(p, old, old)
		}
		return nil
	})
	if n, _, err := w.s.SweepAttachments(ctx); err != nil || n != 4 { // the trashed task's file and thumbnail, and the spare file and thumbnail
		t.Fatalf("swept %d, %v", n, err)
	}
}

// The 1.20 tidy-up copies a list's tasks into the Inbox; the files on them have to come along, as they were turned, and the
// ones on a deleted file or a deleted task stay behind.
func TestFoldCarriesTheFilesOnTheTasks(t *testing.T) {
	w := foldSetup(t)
	blobs, err := attach.Open(filepath.Join(t.TempDir(), "files"))
	if err != nil {
		t.Fatal(err)
	}
	w.s.SetAttachments(AttachmentSettings{Blobs: blobs, MaxBytes: 1 << 20, MaxPerTask: 5})
	t.Cleanup(func() { w.s.SetAttachments(AttachmentSettings{}) })
	sum := sha256.Sum256([]byte("ticket"))
	h := hex.EncodeToString(sum[:])
	if _, err := blobs.Put(h, strings.NewReader("ticket"), 1<<20); err != nil {
		t.Fatal(err)
	}
	if err := w.s.RecordBlobUpload(ctx, w.u.ID, h); err != nil {
		t.Fatal(err)
	}
	task, gone, kept, removed, onGone := newID(), newID(), newID(), newID(), newID()
	file := func(id, list, on, name string) merge.Change {
		return w.d.change(merge.TypeAttachment, id, "list_id", list, "task_id", on, "sha256", h, "size", 6, "mime", "text/plain", "added_at", "2026-12-22T10:00:00Z", "name", name)
	}
	mustOK(t, push(t, w.s, w.u,
		w.d.list(w.inbox, "Inbox"), w.d.list(w.later, "Look at later"),
		w.d.task(task, w.later, "Get tickets", "A", nil), w.d.task(gone, w.later, "Old", "B", nil),
		file(kept, w.later, task, "ticket.txt"), file(removed, w.later, task, "removed.txt"), file(onGone, w.later, gone, "orphan.txt"),
	))
	mustOK(t, push(t, w.s, w.u, w.d.change(merge.TypeAttachment, kept, "rotation", 90), w.d.change(merge.TypeAttachment, removed, "deleted", true), w.d.change(merge.TypeTask, gone, "deleted", true)))
	if _, err := w.s.FoldIntoInbox(ctx); err != nil {
		t.Fatal(err)
	}
	inbox := w.live(t, w.inbox)["Get tickets"]
	var copies []EntityOut
	for _, e := range w.entities(t) {
		if e.Type == merge.TypeAttachment && string(e.Fields["deleted"].Value) != "true" && str(e, "list_id") == w.inbox {
			copies = append(copies, e)
		}
	}
	if len(copies) != 1 {
		t.Fatalf("files in the Inbox after the tidy-up = %d, want only the one that was on a live task and not removed", len(copies))
	}
	c := copies[0]
	if str(c, "task_id") != inbox.ID || str(c, "list_id") != w.inbox || str(c, "name") != "ticket.txt" || str(c, "sha256") != h || string(c.Fields["rotation"].Value) != "90" {
		t.Errorf("the copy is %v, want ticket.txt on the Inbox's task, still turned 90", c.Fields)
	}
}

func TestSweepingWithNoFileStoreDoesNothingAndARowCannotNameAnotherList(t *testing.T) {
	w := attSetup(t)
	h, n := w.upload(t, "elsewhere")
	other := newID()
	mustOK(t, push(t, w.s, w.owner, w.dOwner.list(other, "Other")))
	// the row says it is in the other list but is pushed as part of this one's task
	res := push(t, w.s, w.owner, w.dOwner.attachment(newID(), other, w.task, h, n, "x.txt"))
	if res[0].OK {
		t.Errorf("a row for a task of another list was accepted")
	}
	w.s.SetAttachments(AttachmentSettings{})
	if files, bytes, err := w.s.SweepAttachments(ctx); err != nil || files != 0 || bytes != 0 {
		t.Errorf("sweep with no store = %d, %d, %v", files, bytes, err)
	}
}

// Rows that cannot be read are an error to the caller (or skipped by the sweep), never a crash or a wrong answer.
func TestAnUnreadableRowIsAnErrorAndTheSweepStepsOverIt(t *testing.T) {
	w := attSetup(t)
	id, res := w.attachRow(t, w.editor, w.dEditor, w.task, "readable", "r.txt")
	mustOK(t, res)
	if _, err := w.s.AttachmentFor(ctx, w.owner.ID, w.list, id); err != nil {
		t.Fatal(err)
	}
	// a cancelled request fails the sweep instead of deleting on a guess
	dead, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := w.s.SweepAttachments(dead); err == nil {
		t.Error("a sweep that could not read the rows went on")
	}
	// the attachment row is garbage
	var was []byte
	if err := w.s.db.QueryRowContext(ctx, `SELECT fields FROM entities WHERE type='attachment' AND id=$1`, id).Scan(&was); err != nil {
		t.Fatal(err)
	}
	restore := func(typ, id string, fields []byte) {
		if _, err := w.s.db.ExecContext(ctx, `UPDATE entities SET fields=$1 WHERE type=$2 AND id=$3`, fields, typ, id); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { restore("attachment", id, was) })
	restore("attachment", id, []byte(`[]`))
	if _, err := w.s.AttachmentFor(ctx, w.owner.ID, w.list, id); err == nil {
		t.Error("a row that is not a set of fields was read")
	}
	if _, _, err := w.s.SweepAttachments(ctx); err != nil {
		t.Errorf("the sweep stopped at a bad row: %v", err)
	}
	restore("attachment", id, was)
	// the task's row is garbage
	var task []byte
	if err := w.s.db.QueryRowContext(ctx, `SELECT fields FROM entities WHERE type='task' AND id=$1`, w.task).Scan(&task); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { restore("task", w.task, task) })
	restore("task", w.task, []byte(`[]`))
	if _, err := w.s.AttachmentFor(ctx, w.owner.ID, w.list, id); err == nil {
		t.Error("a task row that is not a set of fields was read")
	}
	h, n := w.upload(t, "for a broken task")
	if res, err := w.s.Push(ctx, w.editor.ID, []merge.Change{w.dEditor.attachment(newID(), w.list, w.task, h, n, "x.txt")}); err == nil && res[0].OK {
		t.Error("a file was attached to a task whose row cannot be read")
	}
	restore("task", w.task, task)
}

func TestTheAdminSeesHowMuchRoomEachPersonsFilesTake(t *testing.T) {
	w := attSetup(t)
	_, res := w.attachRow(t, w.editor, w.dEditor, w.task, "12345", "five.txt")
	mustOK(t, res)
	gone, res := w.attachRow(t, w.editor, w.dEditor, w.task, "1234567890", "ten.txt")
	mustOK(t, res)
	_, res = w.attachRow(t, w.helper, w.dOp, w.task, "123", "three.txt")
	mustOK(t, res)
	mustOK(t, push(t, w.s, w.editor, w.dEditor.change(merge.TypeAttachment, gone, "deleted", true)))
	users, err := w.s.AdminUsers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][2]int64{}
	for _, a := range users {
		got[a.ID] = [2]int64{int64(a.Files), a.FileBytes}
	}
	if got[w.editor.ID] != [2]int64{1, 5} || got[w.helper.ID] != [2]int64{1, 3} || got[w.owner.ID] != [2]int64{0, 0} {
		t.Errorf("files and bytes per person = %v, want the editor 1 file of 5 bytes (the removed one not counted), the helper 1 of 3, the owner none", got)
	}
}

func TestTheAPIAddsAFileWithAThumbnailAndAnUnknownFileIsNotFound(t *testing.T) {
	w := attSetup(t)
	h, n := w.upload(t, "with a thumbnail")
	a, err := w.s.APIAddAttachment(ctx, w.editor.ID, w.task, h, int64(n), "image/png", "pic.png", "2026-12-22T10:00:00Z", true)
	if err != nil || !a.HasThumb || a.AddedBy != w.editor.ID {
		t.Fatalf("add: %v %+v", err, a)
	}
	missing := newID()
	if _, err := w.s.APIAttachment(ctx, w.editor.ID, missing); err != ErrNotFound {
		t.Errorf("an unknown file: %v, want not found", err)
	}
	if err := w.s.APIDeleteAttachment(ctx, w.editor.ID, missing); err != ErrNotFound {
		t.Errorf("removing an unknown file: %v, want not found", err)
	}
	if _, err := w.s.APIAttachment(ctx, w.stranger.ID, a.ID); err != ErrNotFound {
		t.Errorf("a stranger's look at a file: %v, want not found", err)
	}
}

func TestAddingAndRemovingAFileIsInTheTasksHistory(t *testing.T) {
	w := attSetup(t)
	id, res := w.attachRow(t, w.editor, w.dEditor, w.task, "a receipt", "receipt.png")
	mustOK(t, res)
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeAttachment, id, "rotation", 90), w.dOwner.change(merge.TypeAttachment, id, "name", "till receipt.png")))
	entries := func() []HistoryEntry {
		h, err := w.s.History(ctx, w.owner.ID, w.task, "")
		if err != nil {
			t.Fatal(err)
		}
		var out []HistoryEntry
		for _, e := range h.Entries {
			if e.Field == "attachment" {
				out = append(out, e)
			}
		}
		return out
	}
	got := entries()
	if len(got) != 1 || string(got[0].New) != `"receipt.png"` || got[0].Old != nil || got[0].UserID != w.editor.ID {
		t.Fatalf("after adding, turning and renaming: %+v, want one entry: the editor added receipt.png", got)
	}
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeAttachment, id, "deleted", true)))
	got = entries()
	if len(got) != 2 || string(got[0].Old) != `"till receipt.png"` || got[0].New != nil || got[0].UserID != w.owner.ID {
		t.Fatalf("after removing: %+v, want the newest to say the file was removed", got)
	}
}

func TestMovingATaskWithFilesAddsNothingToItsHistory(t *testing.T) {
	w := attSetup(t)
	h, n := w.upload(t, "a ticket")
	old := newID()
	mustOK(t, push(t, w.s, w.owner, w.dOwner.attachment(old, w.list, w.task, h, n, "ticket.png")))
	// the app's move: a new task that carries on the old one, the file copied onto it, the originals deleted
	moved, copyID := newID(), newID()
	mv := w.dOwner.task(moved, w.list, "Dishes", "W", nil)
	mv.Fields["moved_from"] = merge.FieldState{Value: jv(w.task), Stamp: w.dOwner.clock.Now()}
	mustOK(t, push(t, w.s, w.owner, mv, w.dOwner.attachment(copyID, w.list, moved, h, n, "ticket.png")))
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeAttachment, old, "deleted", true), w.dOwner.change(merge.TypeTask, w.task, "deleted", true)))
	hist, err := w.s.History(ctx, w.owner.ID, moved, "")
	if err != nil {
		t.Fatal(err)
	}
	var said []string
	for _, e := range hist.Entries {
		if e.Field == "attachment" {
			said = append(said, string(e.Old)+">"+string(e.New))
		}
	}
	if len(said) != 1 || !strings.HasSuffix(said[0], `>"ticket.png"`) {
		t.Errorf("history of the moved task says %q, want only the one time the file was first added (the move carried it, nobody added or removed it)", said)
	}
}

func TestAFileOnADeletedTaskLeavesNoHistory(t *testing.T) {
	w := attSetup(t)
	id, res := w.attachRow(t, w.owner, w.dOwner, w.task, "an old bill", "bill.png")
	mustOK(t, res)
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeTask, w.task, "deleted", true)))
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeAttachment, id, "deleted", true)))
	h, err := w.s.History(ctx, w.owner.ID, w.task, "")
	if err != nil {
		t.Fatal(err)
	}
	removed := 0
	for _, e := range h.Entries {
		if e.Field == "attachment" && e.New == nil {
			removed++
		}
	}
	if removed != 0 {
		t.Errorf("%d entries say a file was removed from a task that was already deleted", removed)
	}
}

func TestKnowingAFilesHashIsNotEnoughToAttachIt(t *testing.T) {
	w := attSetup(t)
	_, res := w.attachRow(t, w.owner, w.dOwner, w.task, "a private file", "private.png")
	mustOK(t, res)
	sum := sha256.Sum256([]byte("a private file"))
	h := hex.EncodeToString(sum[:])
	// someone with their own list who has seen the hash, but never sent the bytes and shares no list that has the file
	mine := newID()
	mustOK(t, push(t, w.s, w.stranger, newDev(t, "sid9").list(mine, "Mine")))
	task := newID()
	d := newDev(t, "sid9")
	mustOK(t, push(t, w.s, w.stranger, d.task(task, mine, "My task", "V", nil)))
	if msg := refused(push(t, w.s, w.stranger, d.attachment(newID(), mine, task, h, len("a private file"), "stolen.png"))); msg == "" {
		t.Fatal("a file was attached by someone who only knew its hash")
	}
	// sending the same bytes proves they have it
	if err := w.s.RecordBlobUpload(ctx, w.stranger.ID, h); err != nil {
		t.Fatal(err)
	}
	mustOK(t, push(t, w.s, w.stranger, d.attachment(newID(), mine, task, h, len("a private file"), "mine.png")))
}

func TestAFileTakenOffCannotBePutBackOverTheLimit(t *testing.T) {
	w := attSetup(t)
	first, res := w.attachRow(t, w.owner, w.dOwner, w.task, "one", "1.png")
	mustOK(t, res)
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeAttachment, first, "deleted", true)))
	for i := 0; i < 5; i++ {
		_, res := w.attachRow(t, w.owner, w.dOwner, w.task, fmt.Sprint("file ", i), "n.png")
		mustOK(t, res)
	}
	if msg := refused(push(t, w.s, w.owner, w.dOwner.change(merge.TypeAttachment, first, "deleted", false))); msg == "" {
		t.Error("a sixth file came back through Undo")
	}
}
