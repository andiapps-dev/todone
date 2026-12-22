package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"todone-web-api/internal/attach"
	"todone-web-api/internal/merge"
	"todone-web-api/internal/store"
)

// Files on tasks over HTTP: the bytes go up under their hash, the synced row attaches them to a task, and they come
// back only to people on the list and only as something safe to show.

// a 1x1 PNG
var tinyPNG = []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0x0d, 'I', 'H', 'D', 'R', 0, 0, 0, 1, 0, 0, 0, 1, 8, 6, 0, 0, 0, 0x1f, 0x15, 0xc4, 0x89,
	0, 0, 0, 0x0d, 'I', 'D', 'A', 'T', 0x78, 0x9c, 0x63, 0xf8, 0xff, 0xff, 0x3f, 0, 5, 0xfe, 2, 0xfe, 0xa7, 0x35, 0x81, 0x84, 0, 0, 0, 0, 'I', 'E', 'N', 'D', 0xae, 0x42, 0x60, 0x82}

type attEnv struct {
	*env
	owner, editor, helper, viewer, stranger *person
	list, task                              string
}

func attSetup(t *testing.T, maxBytes int64) *attEnv {
	t.Helper()
	e := newEnv(t)
	blobs, err := attach.Open(filepath.Join(t.TempDir(), "files"))
	if err != nil {
		t.Fatal(err)
	}
	testStore.SetAttachments(store.AttachmentSettings{Blobs: blobs, MaxBytes: maxBytes, MaxPerTask: 5})
	t.Cleanup(func() { testStore.SetAttachments(store.AttachmentSettings{}) })
	a := &attEnv{env: e, owner: e.signIn("olga"), editor: e.signIn("ed"), helper: e.signIn("hal"), viewer: e.signIn("vic"), stranger: e.signIn("sid"), list: newID(), task: newID()}
	a.owner.push(a.owner.change(merge.TypeList, a.list, "name", "Chores"),
		a.owner.change(merge.TypeTask, a.task, "list_id", a.list, "parent_id", nil, "title", "Dishes", "position", "V"))
	for p, role := range map[*person]string{a.editor: "editor", a.helper: "helper", a.viewer: "viewer"} {
		if err := testStore.SetMember(context.Background(), a.owner.user.ID, a.list, p.user.ID, role); err != nil {
			t.Fatal(err)
		}
	}
	return a
}

func hashHex(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

func (a *attEnv) upload(p *person, body []byte) resp {
	return p.do("PUT", "/api/lists/"+a.list+"/blobs/"+hashHex(body), body, "Content-Type", "application/octet-stream")
}

// attachRow uploads body and syncs the row that attaches it to the task, as p's app does, and returns its id.
func (a *attEnv) attachRow(t *testing.T, p *person, body []byte, name, mime string, thumb bool) string {
	t.Helper()
	if r := a.upload(p, body); r.code != 200 {
		t.Fatalf("upload: %d %s", r.code, r.body)
	}
	if thumb {
		if r := p.do("PUT", "/api/lists/"+a.list+"/blobs/"+hashHex(body)+"/thumb", tinyPNG); r.code != 204 {
			t.Fatalf("thumb: %d %s", r.code, r.body)
		}
	}
	id := newID()
	res := p.push(p.change(merge.TypeAttachment, id, "list_id", a.list, "task_id", a.task, "sha256", hashHex(body), "size", len(body), "mime", mime,
		"has_thumb", thumb, "added_at", "2026-12-22T10:00:00Z", "name", name))
	if !res[0].OK {
		t.Fatalf("row refused: %s", res[0].Error)
	}
	return id
}

func (a *attEnv) get(p *person, id string, thumb bool, hdr ...string) resp {
	path := "/api/lists/" + a.list + "/attachments/" + id
	if thumb {
		path += "/thumb"
	}
	return p.do("GET", path, nil, hdr...)
}

func TestAFileGoesUpAttachesAndComesBackToEveryoneOnTheListAsAPicture(t *testing.T) {
	a := attSetup(t, 1<<20)
	id := a.attachRow(t, a.editor, tinyPNG, "shot.png", "image/png", true)
	for _, who := range []*person{a.owner, a.editor, a.helper, a.viewer} {
		r := a.get(who, id, false)
		if r.code != 200 || !bytes.Equal(r.body, tinyPNG) {
			t.Fatalf("%s: %d", who.user.Username, r.code)
		}
		h := r.h
		if h.Get("Content-Type") != "image/png" || !strings.HasPrefix(h.Get("Content-Disposition"), "inline") || h.Get("X-Content-Type-Options") != "nosniff" ||
			!strings.Contains(h.Get("Content-Security-Policy"), "sandbox") || !strings.Contains(h.Get("Cache-Control"), "immutable") || !strings.Contains(h.Get("Cache-Control"), "private") {
			t.Errorf("headers: %v", h)
		}
	}
	// its thumbnail
	if r := a.get(a.viewer, id, true); r.code != 200 || r.h.Get("Content-Type") != "image/png" {
		t.Fatalf("thumb: %d %s", r.code, r.h.Get("Content-Type"))
	}
	// ranges and conditional requests work, for large files and a quiet network
	etag := a.get(a.owner, id, false).h.Get("ETag")
	if etag == "" {
		t.Fatal("no ETag")
	}
	if r := a.get(a.owner, id, false, "If-None-Match", etag); r.code != 304 {
		t.Errorf("If-None-Match: %d", r.code)
	}
	if r := a.get(a.owner, id, false, "Range", "bytes=0-7"); r.code != 206 || len(r.body) != 8 {
		t.Errorf("Range: %d, %d bytes", r.code, len(r.body))
	}
	// the thumbnail has its own tag, so one is never taken for the other
	if te := a.get(a.owner, id, true).h.Get("ETag"); te == etag {
		t.Errorf("the thumbnail and the file share an ETag")
	}
}

func TestOnlyPeopleOnTheListCanGetOrSendFiles(t *testing.T) {
	a := attSetup(t, 1<<20)
	id := a.attachRow(t, a.editor, tinyPNG, "shot.png", "image/png", false)
	if r := a.get(a.stranger, id, false); r.code != 404 {
		t.Errorf("a stranger downloads: %d", r.code)
	}
	if r := a.stranger.do("PUT", "/api/lists/"+a.list+"/blobs/"+hashHex([]byte("x")), []byte("x")); r.code != 404 {
		t.Errorf("a stranger uploads: %d", r.code)
	}
	if r := a.viewer.do("PUT", "/api/lists/"+a.list+"/blobs/"+hashHex([]byte("x")), []byte("x")); r.code != 403 {
		t.Errorf("a viewer uploads: %d", r.code)
	}
	if r := a.viewer.do("PUT", "/api/lists/"+a.list+"/blobs/"+hashHex([]byte("x"))+"/thumb", tinyPNG); r.code != 403 {
		t.Errorf("a viewer uploads a thumbnail: %d", r.code)
	}
	if r := a.upload(a.helper, []byte("a helper may")); r.code != 200 {
		t.Errorf("a helper uploads: %d", r.code)
	}
	// someone signed out
	if r := a.env.raw("", "GET", "/api/lists/"+a.list+"/attachments/"+id, nil); r.code != 401 {
		t.Errorf("signed out: %d", r.code)
	}
	// another list's address does not reach this list's file
	other := newID()
	a.stranger.push(a.stranger.change(merge.TypeList, other, "name", "Mine"))
	if r := a.stranger.do("GET", "/api/lists/"+other+"/attachments/"+id, nil); r.code != 404 {
		t.Errorf("a file through another list: %d", r.code)
	}
}

func TestAnUploadIsCheckedBeforeItIsKept(t *testing.T) {
	a := attSetup(t, 100)
	body := bytes.Repeat([]byte("x"), 101)
	if r := a.upload(a.editor, body); r.code != 413 {
		t.Errorf("over the limit: %d %s", r.code, r.body)
	}
	// the length is not trusted: a body that is longer than it says
	big := bytes.Repeat([]byte("y"), 500)
	if r := a.editor.do("PUT", "/api/lists/"+a.list+"/blobs/"+hashHex(big), big, "Content-Length", "10"); r.code == 200 {
		t.Errorf("a lying length was accepted")
	}
	if r := a.editor.do("PUT", "/api/lists/"+a.list+"/blobs/"+hashHex([]byte("one thing")), []byte("another")); r.code != 400 {
		t.Errorf("content that does not match its hash: %d", r.code)
	}
	for _, bad := range []string{"nothex", strings.Repeat("A", 64), strings.Repeat("a", 63)} {
		if r := a.editor.do("PUT", "/api/lists/"+a.list+"/blobs/"+bad, []byte("x")); r.code != 400 {
			t.Errorf("hash %q: %d", bad, r.code)
		}
	}
	// at the limit is fine, and sending it again is too
	ok := bytes.Repeat([]byte("z"), 100)
	for i := 0; i < 2; i++ {
		if r := a.upload(a.editor, ok); r.code != 200 {
			t.Errorf("at the limit (%d): %d %s", i, r.code, r.body)
		}
	}
	// a thumbnail must be a real small picture
	for name, body := range map[string][]byte{
		"html":     []byte("<html><script>alert(1)</script></html>"),
		"svg":      []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`),
		"too big":  append(append([]byte{}, tinyPNG...), make([]byte, maxThumbBytes)...),
		"nothing":  nil,
		"a script": []byte("#!/bin/sh\nrm -rf /"),
	} {
		if r := a.editor.do("PUT", "/api/lists/"+a.list+"/blobs/"+hashHex(ok)+"/thumb", body); r.code != 400 && r.code != 413 {
			t.Errorf("thumbnail %s: %d", name, r.code)
		}
	}
}

func TestOnlyPicturesAndPDFsAreShownInThePageAndNothingIsEverRunnable(t *testing.T) {
	a := attSetup(t, 1<<20)
	pdf := []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\ntrailer\n<<>>\n%%EOF")
	for name, tc := range map[string]struct {
		body           []byte
		file, claimed  string
		wantType, disp string
		sandbox        bool
	}{
		"a picture":                 {tinyPNG, "a.png", "image/png", "image/png", "inline", true},
		"a picture said to be html": {tinyPNG, "a.html", "text/html", "image/png", "inline", true},
		"a pdf":                     {pdf, "a.pdf", "application/pdf", "application/pdf", "inline", false},
		"html said to be a picture": {[]byte("<html><body><script>alert(1)</script></body></html>"), "a.png", "image/png", "application/octet-stream", "attachment", true},
		"an svg":                    {[]byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`), "a.svg", "image/svg+xml", "application/octet-stream", "attachment", true},
		"a script said to be a pdf": {[]byte("<script>alert(1)</script>"), "a.pdf", "application/pdf", "application/octet-stream", "attachment", true},
		"a text file":               {[]byte("just some notes"), "notes.txt", "text/plain", "application/octet-stream", "attachment", true},
		"a zip":                     {[]byte("PK\x03\x04 something"), "a.zip", "application/zip", "application/octet-stream", "attachment", true},
	} {
		id := a.attachRow(t, a.editor, tc.body, tc.file, tc.claimed, false)
		r := a.get(a.owner, id, false)
		if r.code != 200 || r.h.Get("Content-Type") != tc.wantType || !strings.HasPrefix(r.h.Get("Content-Disposition"), tc.disp) {
			t.Errorf("%s: %d %q %q", name, r.code, r.h.Get("Content-Type"), r.h.Get("Content-Disposition"))
		}
		if csp := r.h.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") || strings.Contains(csp, "sandbox") != tc.sandbox {
			t.Errorf("%s: CSP %q", name, csp)
		}
		if r.h.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: no nosniff", name)
		}
		// delete them again so the task has room for the next
		a.editor.push(a.editor.change(merge.TypeAttachment, id, "deleted", true))
	}
}

func TestAFileNameCannotBreakTheReply(t *testing.T) {
	a := attSetup(t, 1<<20)
	for _, name := range []string{"a\"b.png", "a\r\nX-Evil: 1.png", "résumé 日本語.png", "../../etc/passwd", strings.Repeat("x", 255), "semi;colon.png", "back\\slash.png"} {
		id := a.attachRow(t, a.editor, append(append([]byte{}, tinyPNG...), []byte(name)...), name, "image/png", false)
		r := a.get(a.owner, id, false)
		if r.code != 200 || r.h.Get("X-Evil") != "" || strings.ContainsAny(r.h.Get("Content-Disposition"), "\r\n") {
			t.Errorf("%q: %d %v", name, r.code, r.h)
		}
		a.editor.push(a.editor.change(merge.TypeAttachment, id, "deleted", true))
	}
}

func TestADeletedAttachmentIsGoneAndAThumbnailNeedsOneToExist(t *testing.T) {
	a := attSetup(t, 1<<20)
	id := a.attachRow(t, a.editor, tinyPNG, "shot.png", "image/png", false)
	if r := a.get(a.owner, id, true); r.code != 404 {
		t.Errorf("a thumbnail that was never made: %d", r.code)
	}
	a.editor.push(a.editor.change(merge.TypeAttachment, id, "deleted", true))
	if r := a.get(a.owner, id, false); r.code != 404 {
		t.Errorf("a deleted attachment: %d", r.code)
	}
	if r := a.get(a.owner, newID(), false); r.code != 404 {
		t.Errorf("one that never was: %d", r.code)
	}
}

func TestTheAppIsToldWhatFilesMayBeLikeOnlyWhenTheServerKeepsThem(t *testing.T) {
	a := attSetup(t, 5<<20)
	var me struct {
		Attachments *struct {
			MaxBytes   int64 `json:"maxBytes"`
			MaxPerTask int   `json:"maxPerTask"`
		} `json:"attachments"`
	}
	a.owner.do("GET", "/api/me", nil).json(t, &me)
	if me.Attachments == nil || me.Attachments.MaxBytes != 5<<20 || me.Attachments.MaxPerTask != 5 {
		t.Fatalf("on: %+v", me.Attachments)
	}
	testStore.SetAttachments(store.AttachmentSettings{}) // switched off
	me.Attachments = nil
	r := a.owner.do("GET", "/api/me", nil)
	r.json(t, &me)
	if me.Attachments != nil || bytes.Contains(r.body, []byte("attachments")) {
		t.Fatalf("off: %s", r.body)
	}
	for _, c := range []resp{
		a.owner.do("PUT", "/api/lists/"+a.list+"/blobs/"+hashHex(tinyPNG), tinyPNG),
		a.owner.do("PUT", "/api/lists/"+a.list+"/blobs/"+hashHex(tinyPNG)+"/thumb", tinyPNG),
		a.owner.do("GET", "/api/lists/"+a.list+"/attachments/"+newID(), nil),
		a.owner.do("GET", "/api/lists/"+a.list+"/attachments/"+newID()+"/thumb", nil),
	} {
		if c.code != 404 {
			t.Errorf("with attachments off: %d %s", c.code, c.body)
		}
	}
	if res := a.owner.push(a.owner.change(merge.TypeAttachment, newID(), "list_id", a.list, "task_id", a.task, "sha256", hashHex(tinyPNG), "size", len(tinyPNG),
		"added_at", "2026-12-22T10:00:00Z", "name", "x.png")); res[0].OK || !strings.Contains(res[0].Error, "not set up") {
		t.Errorf("a row with attachments off: %+v", res[0])
	}
	_ = json.Marshal
}

func TestAnUnsetLimitFallsBackToTheDefaultAndAMissingFileIsNotFound(t *testing.T) {
	a := attSetup(t, 1<<20)
	blobs := testStore.Attachments().Blobs
	testStore.SetAttachments(store.AttachmentSettings{Blobs: blobs, MaxPerTask: 5}) // no size set
	if r := a.upload(a.editor, []byte("small")); r.code != 200 {
		t.Errorf("an upload with no limit set: %d %s", r.code, r.body)
	}
	testStore.SetAttachments(store.AttachmentSettings{Blobs: blobs, MaxBytes: 1 << 20, MaxPerTask: 5})
	id := a.attachRow(t, a.editor, []byte("will go missing"), "gone.txt", "text/plain", false)
	if err := os.Remove(filepath.Join(blobs.Dir(), hashHex([]byte("will go missing"))[:2], hashHex([]byte("will go missing"))[2:4], hashHex([]byte("will go missing")))); err != nil {
		t.Fatal(err)
	}
	if r := a.get(a.editor, id, false); r.code != 404 {
		t.Errorf("a row whose file is gone: %d", r.code)
	}
	// a list that is not a list at all
	if r := a.editor.do("PUT", "/api/lists/not-a-list/blobs/"+hashHex([]byte("x")), []byte("x")); r.code != 404 {
		t.Errorf("an upload to a list that does not exist: %d", r.code)
	}
	if r := a.editor.do("GET", "/api/lists/"+a.list+"/attachments/not-an-id", nil); r.code != 404 {
		t.Errorf("a file that is not an id: %d", r.code)
	}
}

func TestAnUploadOfUnknownLengthIsStillStoppedAtTheLimit(t *testing.T) {
	a := attSetup(t, 100)
	big := bytes.Repeat([]byte("q"), 101)
	if r := a.editor.do("PUT", "/api/lists/"+a.list+"/blobs/"+hashHex(big), io.MultiReader(bytes.NewReader(big))); r.code != 413 {
		t.Errorf("a chunked upload over the limit: %d %s", r.code, r.body)
	}
	if r := a.editor.do("PUT", "/api/lists/"+a.list+"/blobs/nothex/thumb", tinyPNG); r.code != 400 {
		t.Errorf("a thumbnail for something that is not a hash: %d", r.code)
	}
}

// A share the phone POSTs to /share when no service worker took it: the words come through, the files do not, and it is
// answered even though the share sheet is not the page itself (a cross-site POST that changes nothing).
func TestSharePostWithoutAWorker(t *testing.T) {
	e := appEnv(t)
	post := func(body, ctype string, hdr ...string) resp {
		return e.raw("", "POST", "/share", body, append([]string{"Content-Type", ctype}, hdr...)...)
	}
	var form bytes.Buffer
	form.WriteString("--b\r\nContent-Disposition: form-data; name=\"title\"\r\n\r\nA title\r\n--b\r\nContent-Disposition: form-data; name=\"url\"\r\n\r\nhttps://example.com/a\r\n")
	form.WriteString("--b\r\nContent-Disposition: form-data; name=\"files\"; filename=\"x.png\"\r\nContent-Type: image/png\r\n\r\nPNGDATA\r\n--b--\r\n")
	r := post(form.String(), "multipart/form-data; boundary=b", "Sec-Fetch-Site", "cross-site")
	if r.code != 303 {
		t.Fatalf("status %d %s", r.code, r.body)
	}
	if loc := r.h.Get("Location"); loc != "/share?title=A+title&url=https%3A%2F%2Fexample.com%2Fa" {
		t.Errorf("redirected to %q", loc)
	}
	if r := post("title=Plain&text=words", "application/x-www-form-urlencoded"); r.code != 303 || r.h.Get("Location") != "/share?text=words&title=Plain" {
		t.Errorf("a plain form: %d %q", r.code, r.h.Get("Location"))
	}
	if r := post("garbage", "multipart/form-data; boundary=b"); r.code != 303 || r.h.Get("Location") != "/share" {
		t.Errorf("a broken form: %d %q", r.code, r.h.Get("Location"))
	}
	// other posts to the app are still refused
	if r := e.raw("", "POST", "/other", "x"); r.code != 405 {
		t.Errorf("a post elsewhere: %d", r.code)
	}
}

func TestTheFirstThumbnailStaysWhoeverSendsAnother(t *testing.T) {
	a := attSetup(t, 1<<20)
	id := a.attachRow(t, a.editor, tinyPNG, "shot.png", "image/png", true)
	gif := []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;")
	if r := a.editor.do("PUT", "/api/lists/"+a.list+"/blobs/"+hashHex(tinyPNG)+"/thumb", gif); r.code != 204 {
		t.Fatalf("second thumbnail: %d %s", r.code, r.body)
	}
	if r := a.get(a.owner, id, true); r.code != 200 || !bytes.Equal(r.body, tinyPNG) {
		t.Errorf("the thumbnail was replaced: %d %q", r.code, r.body)
	}
}

// A disk that cannot be written to is an honest 500, not a lost file reported as kept.
func TestAFolderThatCannotBeWrittenToIsAServerError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores folder permissions")
	}
	a := attSetup(t, 1<<20)
	dir := testStore.Attachments().Blobs.Dir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if r := a.upload(a.editor, []byte("nowhere to go")); r.code != 500 {
		t.Errorf("an upload with no room to write: %d %s", r.code, r.body)
	}
	// through the public API too (its description does not list a 500, so this is sent without the description's checks)
	key := a.owner.mintKey("cli", "write").Token
	if r := a.owner.do("POST", "/api/v1/tasks/"+a.task+"/attachments?name=x.txt", []byte("nowhere to go"), "Authorization", "Bearer "+key); r.code != 500 {
		t.Errorf("a v1 upload with no room to write: %d %s", r.code, r.body)
	}
	if r := a.editor.do("PUT", "/api/lists/"+a.list+"/blobs/"+hashHex(tinyPNG)+"/thumb", tinyPNG); r.code != 500 {
		t.Errorf("a thumbnail with no room to write: %d %s", r.code, r.body)
	}
}
