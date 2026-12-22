package api

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"todone-web-api/internal/store"
	"todone-web-api/internal/todonecli"
)

// Files on tasks through the public API: a script lists, attaches, downloads and removes them with a key, under the same
// rules as the app (the role on the list, the size limit, how many a task may have).

func (a *attEnv) key(p *person, scope string) *api { return a.env.apiAs(p, scope) }

func (a *attEnv) attached(t *testing.T, k *api, body []byte, name, ctype string) store.RAttachment {
	t.Helper()
	r := k.do("POST", "/api/v1/tasks/"+a.task+"/attachments?name="+name, body, "Content-Type", ctype)
	if r.code != 201 {
		t.Fatalf("attach: %d %s", r.code, r.body)
	}
	var out store.RAttachment
	r.json(t, &out)
	return out
}

func TestV1AFileIsAttachedListedDownloadedAndRemoved(t *testing.T) {
	a := attSetup(t, 1<<20)
	k := a.key(a.owner, "write")
	f := a.attached(t, k, []byte("hello there"), "notes.txt", "text/plain")
	if f.Name != "notes.txt" || f.Size != 11 || f.Mime != "text/plain" || f.TaskID != a.task || f.AddedBy != a.owner.user.ID || f.Rotation != 0 {
		t.Errorf("attached: %+v", f)
	}
	pic := a.attached(t, k, tinyPNG, "pic.png", "image/png")

	var list struct{ Attachments []store.RAttachment }
	k.mustJSON("GET", "/api/v1/tasks/"+a.task+"/attachments", nil, 200, &list)
	if len(list.Attachments) != 2 || list.Attachments[0].ID != f.ID || list.Attachments[1].ID != pic.ID {
		t.Fatalf("list: %+v", list.Attachments)
	}

	// a text file comes back as a download, a picture to be shown, and both are safe to open
	r := k.do("GET", "/api/v1/attachments/"+f.ID, nil)
	if r.code != 200 || string(r.body) != "hello there" || !strings.HasPrefix(r.h.Get("Content-Disposition"), "attachment") || r.h.Get("X-Content-Type-Options") != "nosniff" || r.h.Get("Content-Type") != "application/octet-stream" {
		t.Errorf("download: %d %q %v", r.code, r.body, r.h)
	}
	r = k.do("GET", "/api/v1/attachments/"+pic.ID, nil)
	if r.code != 200 || !bytes.Equal(r.body, tinyPNG) || r.h.Get("Content-Type") != "image/png" || !strings.HasPrefix(r.h.Get("Content-Disposition"), "inline") {
		t.Errorf("picture: %d %v", r.code, r.h)
	}

	if r := k.do("DELETE", "/api/v1/attachments/"+f.ID, nil); r.code != 204 {
		t.Fatalf("delete: %d %s", r.code, r.body)
	}
	k.mustJSON("GET", "/api/v1/tasks/"+a.task+"/attachments", nil, 200, &list)
	if len(list.Attachments) != 1 {
		t.Errorf("after the delete: %+v", list.Attachments)
	}
	if r := k.do("GET", "/api/v1/attachments/"+f.ID, nil); r.code != 404 {
		t.Errorf("a removed file: %d", r.code)
	}
	if r := k.do("DELETE", "/api/v1/attachments/"+f.ID, nil); r.code != 404 {
		t.Errorf("removing it twice: %d", r.code)
	}
}

func TestV1WhoMayAttachAndRemove(t *testing.T) {
	a := attSetup(t, 1<<20)
	mine := a.attached(t, a.key(a.owner, "write"), []byte("owner's"), "o.txt", "text/plain")
	// a viewer reads, and cannot add or remove
	v := a.key(a.viewer, "write")
	if r := v.do("POST", "/api/v1/tasks/"+a.task+"/attachments?name=v.txt", []byte("x")); r.code != 403 {
		t.Errorf("a viewer attaching: %d", r.code)
	}
	if r := v.do("DELETE", "/api/v1/attachments/"+mine.ID, nil); r.code != 403 {
		t.Errorf("a viewer removing: %d", r.code)
	}
	if r := v.do("GET", "/api/v1/attachments/"+mine.ID, nil); r.code != 200 {
		t.Errorf("a viewer downloading: %d", r.code)
	}
	// a helper adds, and removes only their own
	h := a.key(a.helper, "write")
	own := a.attached(t, h, []byte("helper's"), "h.txt", "text/plain")
	if r := h.do("DELETE", "/api/v1/attachments/"+mine.ID, nil); r.code != 403 {
		t.Errorf("a helper removing the owner's: %d %s", r.code, r.body)
	}
	if r := h.do("DELETE", "/api/v1/attachments/"+own.ID, nil); r.code != 204 {
		t.Errorf("a helper removing their own: %d %s", r.code, r.body)
	}
	// an editor removes anyone's
	if r := a.key(a.editor, "write").do("DELETE", "/api/v1/attachments/"+mine.ID, nil); r.code != 204 {
		t.Errorf("an editor removing: %d", r.code)
	}
	// a key that can only read cannot change anything, and a stranger finds nothing
	own2 := a.attached(t, a.key(a.owner, "write"), []byte("again"), "o2.txt", "text/plain")
	if r := a.key(a.owner, "read").do("POST", "/api/v1/tasks/"+a.task+"/attachments?name=r.txt", []byte("x")); r.code != 403 {
		t.Errorf("a read-only key attaching: %d", r.code)
	}
	s := a.key(a.stranger, "write")
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/v1/tasks/" + a.task + "/attachments"}, {"POST", "/api/v1/tasks/" + a.task + "/attachments"},
		{"GET", "/api/v1/attachments/" + own2.ID}, {"DELETE", "/api/v1/attachments/" + own2.ID},
	} {
		if r := s.do(c.method, c.path, []byte("x")); r.code != 404 {
			t.Errorf("a stranger %s %s: %d", c.method, c.path, r.code)
		}
	}
	if r := s.do("GET", "/api/v1/attachments/not-an-id", nil); r.code != 404 {
		t.Errorf("an id that is not one: %d", r.code)
	}
}

func TestV1LimitsApplyToUploads(t *testing.T) {
	a := attSetup(t, 100)
	k := a.key(a.owner, "write")
	url := "/api/v1/tasks/" + a.task + "/attachments?name=x"
	if r := k.do("POST", url, bytes.Repeat([]byte("a"), 101)); r.code != 413 {
		t.Errorf("over the limit: %d %s", r.code, r.body)
	}
	if r := k.do("POST", url, io.MultiReader(bytes.NewReader(bytes.Repeat([]byte("b"), 101)))); r.code != 413 {
		t.Errorf("over the limit with no length given: %d %s", r.code, r.body)
	}
	if r := k.do("POST", url, []byte{}); r.code != 400 {
		t.Errorf("an empty file: %d", r.code)
	}
	if r := k.do("POST", "/api/v1/tasks/"+a.task+"/attachments?name="+strings.Repeat("n", 256), []byte("x")); r.code != 400 {
		t.Errorf("a name that is too long: %d", r.code)
	}
	// no name given: it is called "file"; a Content-Type that is not one is a plain download
	r := k.do("POST", "/api/v1/tasks/"+a.task+"/attachments", []byte("unnamed"), "Content-Type", "///")
	var f store.RAttachment
	if r.code != 201 {
		t.Fatalf("unnamed: %d %s", r.code, r.body)
	}
	r.json(t, &f)
	if f.Name != "file" || f.Mime != "application/octet-stream" {
		t.Errorf("defaults: %+v", f)
	}
	for i := 0; i < 4; i++ {
		if r := k.do("POST", url, []byte{byte('a' + i), 'z'}); r.code != 201 {
			t.Fatalf("file %d: %d %s", i+2, r.code, r.body)
		}
	}
	if r := k.do("POST", url, []byte("one too many")); r.code != 400 || !strings.Contains(string(r.body), "at most 5") {
		t.Errorf("a sixth file: %d %s", r.code, r.body)
	}
	// a task that is not there
	if r := k.do("POST", "/api/v1/tasks/"+newID()+"/attachments", []byte("x")); r.code != 404 {
		t.Errorf("a task that is not there: %d", r.code)
	}
}

func TestV1WithNoFileStoreTheRoutesSayNotFound(t *testing.T) {
	a := attSetup(t, 1<<20)
	k := a.key(a.owner, "write")
	f := a.attached(t, k, []byte("kept"), "k.txt", "text/plain")
	testStore.SetAttachments(store.AttachmentSettings{})
	if r := k.do("POST", "/api/v1/tasks/"+a.task+"/attachments", []byte("x")); r.code != 404 {
		t.Errorf("attaching: %d", r.code)
	}
	if r := k.do("GET", "/api/v1/attachments/"+f.ID, nil); r.code != 404 {
		t.Errorf("downloading: %d", r.code)
	}
}

func TestCLIAttachFilesFetchAndDetach(t *testing.T) {
	a := attSetup(t, 1<<20)
	key := a.owner.mintKey("cli", "write").Token
	ok := func(args ...string) string {
		t.Helper()
		code, out, er := runCLI(a.env, key, args...)
		if code != 0 {
			t.Fatalf("todone %v: exit %d: %s%s", args, code, out, er)
		}
		return out
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "plan.txt")
	if err := os.WriteFile(src, []byte("the plan"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := ok("attach", a.task, src)
	if !strings.Contains(out, "plan.txt") || !strings.Contains(out, "8 bytes") {
		t.Errorf("attach: %q", out)
	}
	var one todonecli.Attachment
	if err := json.Unmarshal([]byte(ok("--json", "attach", a.task, src, "--name", "renamed.txt")), &one); err != nil || one.Name != "renamed.txt" {
		t.Fatalf("attach --name: %v %+v", err, one)
	}
	var list []todonecli.Attachment
	if err := json.Unmarshal([]byte(ok("--json", "files", a.task)), &list); err != nil || len(list) != 2 {
		t.Fatalf("files: %v %+v", err, list)
	}
	if out := ok("files", a.task); !strings.Contains(out, one.ID) || !strings.Contains(out, "plan.txt") {
		t.Errorf("files: %q", out)
	}
	// saved under the name the server gives, in the folder the tool runs in; never anywhere else
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)
	if err := os.Remove(src); err != nil {
		t.Fatal(err)
	}
	if out := ok("fetch", one.ID); !strings.Contains(out, "renamed.txt") {
		t.Errorf("fetch: %q", out)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "renamed.txt")); err != nil || string(b) != "the plan" {
		t.Errorf("saved file: %q %v", b, err)
	}
	if out := ok("fetch", one.ID, "--out", "-"); out != "the plan" {
		t.Errorf("fetch to the screen: %q", out)
	}
	// never over a file that is already there, unless the person names the place
	if code, _, er := runCLI(a.env, key, "fetch", one.ID); code == 0 || !strings.Contains(er, "already here") {
		t.Errorf("fetch over an existing file: %d %q", code, er)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "renamed.txt")); string(b) != "the plan" {
		t.Errorf("the existing file was changed: %q", b)
	}
	ok("fetch", one.ID, "--out", filepath.Join(dir, "elsewhere.bin"))
	if _, err := os.Stat(filepath.Join(dir, "elsewhere.bin")); err != nil {
		t.Error(err)
	}
	if out := ok("detach", one.ID); !strings.Contains(out, one.ID) {
		t.Errorf("detach: %q", out)
	}
	if code, _, er := runCLI(a.env, key, "fetch", one.ID); code != 1 || !strings.Contains(er, "404") {
		t.Errorf("fetch after detach: %d %q", code, er)
	}
	missing := newID()
	for _, args := range [][]string{{"attach", missing, filepath.Join(dir, "elsewhere.bin")}, {"files", missing}, {"fetch", missing}, {"fetch", missing, "--out", "-"}, {"detach", missing}, {"attach", a.task, "--bogus"}} {
		if code, _, er := runCLI(a.env, key, args...); code == 0 || er == "" {
			t.Errorf("todone %v: exit %d, %q; want a failure that says why", args, code, er)
		}
	}
	for _, args := range [][]string{{"attach", a.task}, {"files"}, {"fetch"}, {"detach"}, {"attach", a.task, filepath.Join(dir, "nope")}} {
		if code, _, _ := runCLI(a.env, key, args...); code == 0 {
			t.Errorf("todone %v should fail", args)
		}
	}
}
