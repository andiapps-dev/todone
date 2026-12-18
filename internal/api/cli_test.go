package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"todone-web-api/internal/store"
	"todone-web-api/internal/todonecli"
)

// The command-line tool, run for real against the real server. (The tool itself imports nothing of the server's;
// these tests live here because this is where a server and a database can be started.)

func runCLI(e *env, key string, args ...string) (code int, out, errOut string) {
	var o, er bytes.Buffer
	env := map[string]string{"TODONE_URL": e.base, "TODONE_KEY": key}
	code = todonecli.Run(args, &o, &er, func(k string) string { return env[k] })
	return code, o.String(), er.String()
}

func TestCLIEveryCommand(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	key := sam.mintKey("cli", "write").Token
	ok := func(args ...string) string {
		t.Helper()
		code, out, er := runCLI(e, key, args...)
		if code != 0 {
			t.Fatalf("todone %v: exit %d: %s%s", args, code, out, er)
		}
		return out
	}

	if out := ok("me"); !strings.Contains(out, "Sam") || !strings.Contains(out, "write") {
		t.Errorf("me: %q", out)
	}
	l := e.apiAs(sam, "write").newList("Groceries")
	if out := ok("lists"); !strings.Contains(out, "Groceries") || !strings.Contains(out, l.ID) {
		t.Errorf("lists: %q", out)
	}
	// the list by name, any case; words need no quotes; flags may follow
	out := ok("add", "groceries", "Buy", "oat", "milk", "--due", "2999-12-24", "--notes", "two cartons")
	if !strings.Contains(out, "Buy oat milk") || !strings.Contains(out, "due 2999-12-24") {
		t.Errorf("add: %q", out)
	}
	ok("add", "Groceries", "--top", "First thing")
	var tasks []store.RTask
	if err := json.Unmarshal([]byte(ok("--json", "tasks", "Groceries")), &tasks); err != nil || len(tasks) != 2 || tasks[0].Title != "First thing" {
		t.Fatalf("tasks as JSON: %v %v", err, tasks)
	}
	milk := tasks[1]
	if out := ok("tasks", "Groceries", "--q", "OAT"); !strings.Contains(out, milk.ID) || strings.Contains(out, "First thing") {
		t.Errorf("tasks --q: %q", out)
	}
	if out := ok("tasks", l.ID, "--due-before", "3000-01-01"); !strings.Contains(out, "Buy oat milk") || strings.Contains(out, "First thing") {
		t.Errorf("tasks --due-before: %q", out)
	}
	ok("add", "--sub-of", milk.ID, "Oat, not soy")
	if out := ok("show", milk.ID); !strings.Contains(out, "two cartons") || !strings.Contains(out, "Oat, not soy") {
		t.Errorf("show: %q", out)
	}
	ok("edit", milk.ID, "--title", "Buy oat milk (2)", "--no-due", "--important=true")
	if out := ok("show", milk.ID); !strings.Contains(out, "Buy oat milk (2)") || strings.Contains(out, "due ") {
		t.Errorf("edit: %q", out)
	}
	if out := ok("done", milk.ID); !strings.Contains(out, "[x]") {
		t.Errorf("done: %q", out)
	}
	if out := ok("tasks", "Groceries", "--open"); strings.Contains(out, "Buy oat milk") {
		t.Errorf("--open shows a finished task: %q", out)
	}
	if out := ok("tasks", "Groceries", "--done"); !strings.Contains(out, "Buy oat milk") {
		t.Errorf("--done: %q", out)
	}
	if out := ok("reopen", milk.ID); !strings.Contains(out, "[ ]") {
		t.Errorf("reopen: %q", out)
	}
	changes := ok("changes")
	if !strings.Contains(changes, "cursor: ") || !strings.Contains(changes, "Buy oat milk") {
		t.Errorf("changes: %q", changes)
	}
	cursor := strings.TrimSpace(changes[strings.LastIndex(changes, "cursor: ")+8:])
	ok("rm", milk.ID)
	if out := ok("changes", "--cursor", cursor); !strings.Contains(out, "(deleted)") {
		t.Errorf("changes after rm: %q", out)
	}
	// across lists, and the Trash
	e.apiAs(sam, "write").newList("Errands")
	ok("add", "Errands", "Post letter")
	if out := ok("tasks", "--all", "--q", "letter"); !strings.Contains(out, "Post letter") || strings.Contains(out, "First thing") {
		t.Errorf("tasks --all: %q", out)
	}
	var gone []store.RTask
	_ = json.Unmarshal([]byte(ok("--json", "tasks", "Errands")), &gone)
	ok("rm", gone[0].ID)
	if out := ok("trash"); !strings.Contains(out, gone[0].ID) {
		t.Errorf("trash: %q", out)
	}
	if out := ok("restore", gone[0].ID); !strings.Contains(out, "Post letter") {
		t.Errorf("restore: %q", out)
	}
	if out := ok("tasks", "Errands"); !strings.Contains(out, "Post letter") {
		t.Errorf("after restore: %q", out)
	}
	e.apiAs(sam, "write").do("DELETE", "/api/v1/lists/"+l.ID, nil)
	if out := ok("trash"); !strings.Contains(out, "list "+l.ID) {
		t.Errorf("trash shows the list: %q", out)
	}
	if out := ok("restore", "--list", l.ID); !strings.Contains(out, "restored list") {
		t.Errorf("restore list: %q", out)
	}
	// retrying an add with the same key is no second task
	ok("add", "Groceries", "Once", "--idempotency-key", "cli-retry")
	ok("add", "Groceries", "Once", "--idempotency-key", "cli-retry")
	if out := ok("tasks", "Groceries", "--q", "Once"); strings.Count(out, "Once") != 1 {
		t.Errorf("a retried add made two: %q", out)
	}
}

func TestCLIUsageMistakesAreSaidPlainly(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	key := sam.mintKey("cli", "write").Token
	e.apiAs(sam, "write").newList("Groceries")
	e.apiAs(sam, "write").newList("groceries ")
	e.apiAs(sam, "write").newList("Solo")
	for _, c := range []struct {
		args []string
		code int
		want string
	}{
		{nil, 2, "todone"},
		{[]string{"help"}, 0, "smoke"},
		{[]string{"frobnicate"}, 2, "no command"},
		{[]string{"--nonsense", "me"}, 2, "nonsense"},
		{[]string{"add", "Solo"}, 2, "needs a list and a title"},
		{[]string{"add", "--sub-of", newID()}, 2, "needs a title"},
		{[]string{"tasks"}, 2, "needs a list"},
		{[]string{"tasks", "Solo", "--all"}, 2, "needs a list"},
		{[]string{"restore"}, 2, "needs a task id"},
		{[]string{"tasks", "--bogus"}, 2, "bogus"},
		{[]string{"add", "Solo", "x", "--bogus"}, 2, "bogus"},
		{[]string{"edit", newID(), "--bogus"}, 2, "bogus"},
		{[]string{"restore", "--bogus"}, 2, "bogus"},
		{[]string{"changes", "--bogus"}, 2, "bogus"},
		{[]string{"restore", newID()}, 1, "not_found"},
		{[]string{"restore", "--list", newID()}, 1, "not_found"},
		{[]string{"tasks", "Solo", "--open", "--done"}, 2, "not both"},
		{[]string{"edit", newID()}, 2, "changes nothing"},
		{[]string{"edit", newID(), "--due", "2999-01-01", "--no-due"}, 2, "not both"},
		{[]string{"edit", newID(), "--important=maybe"}, 2, "true or false"},
		{[]string{"show"}, 2, "needs a task id"},
		{[]string{"done"}, 2, "needs a task id"},
		{[]string{"rm"}, 2, "needs a task id"},
		{[]string{"tasks", "Nowhere"}, 1, "no list called"},
		{[]string{"tasks", "groceries"}, 1, "use the id"},
		{[]string{"show", newID()}, 1, "not_found"},
		{[]string{"add", "Solo", "x", "--due", "someday"}, 1, "invalid"},
	} {
		code, out, er := runCLI(e, key, c.args...)
		if code != c.code || !strings.Contains(out+er, c.want) {
			t.Errorf("todone %v: exit %d, want %d with %q; got %q %q", c.args, code, c.code, c.want, out, er)
		}
	}
	// no address or key at all
	var o, er bytes.Buffer
	if code := todonecli.Run([]string{"me"}, &o, &er, func(string) string { return "" }); code != 2 || !strings.Contains(er.String(), "TODONE_URL") {
		t.Errorf("no configuration: %d %q", code, er.String())
	}
	if code := todonecli.Run([]string{"me"}, &o, &er, func(k string) string {
		switch k {
		case "TODONE_KEY_FILE":
			return "/nonexistent/key"
		case "TODONE_URL":
			return "http://x"
		}
		return ""
	}); code != 2 {
		t.Errorf("a missing key file: %d", code)
	}
}

func TestCLIReadsTheKeyFromAFileAndNeverPrintsIt(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	secret := "tdn_thisisnotarealkey_but_must_not_be_printed"
	keyFile := t.TempDir() + "/key"
	if err := writeFile(keyFile, secret+"\n"); err != nil {
		t.Fatal(err)
	}
	var o, er bytes.Buffer
	code := todonecli.Run([]string{"--url", e.base, "me"}, &o, &er, func(k string) string {
		if k == "TODONE_KEY_FILE" {
			return keyFile
		}
		return ""
	})
	if code != 1 || !strings.Contains(er.String(), "unauthorized") {
		t.Errorf("a wrong key: %d %q", code, er.String())
	}
	if strings.Contains(o.String()+er.String(), secret) {
		t.Fatal("the key was printed")
	}
	// a good key in a file works
	good := sam.mintKey("file", "read").Token
	writeFile(keyFile, good+"\n")
	o.Reset()
	er.Reset()
	if code := todonecli.Run([]string{"--url", e.base, "me"}, &o, &er, func(k string) string {
		if k == "TODONE_KEY_FILE" {
			return keyFile
		}
		return ""
	}); code != 0 || !strings.Contains(o.String(), "read") {
		t.Errorf("a key from a file: %d %q %q", code, o.String(), er.String())
	}
}

func TestCLIWaitsWhenTheServerSaysSlowDown(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	key := sam.mintKey("slow", "read").Token
	e.srv.keyReads = newLimiter(1, 10) // one at once, then one every 100 ms: back-to-back requests are refused however slow the machine
	c := todonecli.New(e.base, key)
	var slept []time.Duration
	c.Sleep = func(d time.Duration) { slept = append(slept, d); time.Sleep(120 * time.Millisecond) }
	for i := 0; i < 3; i++ {
		if _, err := c.Me(t.Context()); err != nil {
			t.Fatalf("request %d: %v", i, err)
		}
	}
	if len(slept) == 0 {
		t.Fatal("the tool never had to wait, so the retry was not exercised")
	}
	// and it gives up rather than waiting for ever
	e.srv.keyReads = newLimiter(1, 0.0001)
	c2 := todonecli.New(e.base, key)
	c2.Sleep = func(time.Duration) {}
	c2.MaxRetries = 2
	if _, err := c2.Me(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := c2.Me(t.Context()); !todonecli.IsCode(err, "rate_limited") {
		t.Fatalf("after the retries: %v", err)
	}
}

// The smoke test passes against a healthy server, and leaves nothing behind.
func TestCLISmokePassesAndCleansUp(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	key := sam.mintKey("smoke", "write").Token
	code, out, er := runCLI(e, key, "smoke")
	if code != 0 || !strings.Contains(out, "all ") || strings.Contains(out, "✗") {
		t.Fatalf("smoke: exit %d\n%s%s", code, out, er)
	}
	var ls struct{ Lists []store.RList }
	e.apiAs(sam, "read").mustJSON("GET", "/api/v1/lists", nil, 200, &ls)
	if len(ls.Lists) != 0 {
		t.Fatalf("the smoke test left %d lists behind", len(ls.Lists))
	}
}

// ...and it fails when something is wrong. A test that cannot fail is worth nothing.
func TestCLISmokeFailsWhenTheServerIsWrong(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	write := sam.mintKey("smoke", "write").Token

	if code, out, _ := runCLI(e, sam.mintKey("ro", "read").Token, "smoke"); code != 1 || !strings.Contains(out, "✗ the key works and may write") {
		t.Errorf("a read-only key: %d %q", code, out)
	}
	if code, _, er := runCLI(e, "tdn_junk", "smoke"); code != 1 {
		t.Errorf("a junk key: %d %q", code, er)
	}

	target, _ := url.Parse(e.base)
	proxy := httputil.NewSingleHostReverseProxy(target)
	var tamper func(*http.Request, *http.Response)
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxy.ModifyResponse = func(res *http.Response) error {
			if tamper != nil {
				tamper(r, res)
			}
			return nil
		}
		proxy.ServeHTTP(w, r)
	}))
	defer front.Close()
	run := func() (int, string) {
		var o, er bytes.Buffer
		code := todonecli.Run([]string{"--url", front.URL, "--key", write, "smoke"}, &o, &er, func(string) string { return "" })
		return code, o.String() + er.String()
	}
	if code, out := run(); code != 0 {
		t.Fatalf("through the proxy untouched: %d\n%s", code, out)
	}

	// the description leaves out an operation the tool uses
	tamper = func(r *http.Request, res *http.Response) {
		if r.URL.Path == "/api/v1/openapi.json" {
			var spec map[string]any
			b := readAll(res)
			_ = json.Unmarshal(b, &spec)
			delete(spec["paths"].(map[string]any), "/api/v1/reminders/{id}")
			replaceBody(res, spec)
		}
	}
	if code, out := run(); code != 1 || !strings.Contains(out, "not described by the server: DELETE /api/v1/reminders/{id}") {
		t.Errorf("a description without an operation: %d\n%s", code, out)
	}

	// a server that ignores the Idempotency-Key header (makes a second list)
	tamper = func(r *http.Request, res *http.Response) {
		if r.Method == "POST" && r.URL.Path == "/api/v1/lists" {
			res.Header.Del("Idempotent-Replay")
		}
	}
	if code, out := run(); code != 1 || !strings.Contains(out, "✗ make a scratch list") {
		t.Errorf("a retry that is not recognised: %d\n%s", code, out)
	}

	// a server that answers a task in the wrong shape
	tamper = func(r *http.Request, res *http.Response) {
		if r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/complete") {
			b := readAll(res)
			var tk map[string]any
			_ = json.Unmarshal(b, &tk)
			tk["completed"] = false
			replaceBody(res, tk)
		}
	}
	if code, out := run(); code != 1 || !strings.Contains(out, "✗ tick it and untick it") {
		t.Errorf("a tick that does not tick: %d\n%s", code, out)
	}
	// even then, the scratch list was cleaned up
	tamper = nil
	var ls struct{ Lists []store.RList }
	e.apiAs(sam, "read").mustJSON("GET", "/api/v1/lists", nil, 200, &ls)
	if len(ls.Lists) != 0 {
		t.Errorf("failed smoke runs left %d lists behind", len(ls.Lists))
	}
}

func writeFile(path, s string) error { return os.WriteFile(path, []byte(s), 0o600) }

func readAll(res *http.Response) []byte {
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	return b
}

func replaceBody(res *http.Response, v any) {
	b, _ := json.Marshal(v)
	res.Body = io.NopCloser(bytes.NewReader(b))
	res.ContentLength = int64(len(b))
	res.Header.Set("Content-Length", strconv.Itoa(len(b)))
}

// Nothing answering, or only errors: every command says so and exits 1, none hangs or panics.
func TestCLIWhenTheServerIsDownOrBroken(t *testing.T) {
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(500)
		_, _ = w.Write([]byte(`{"error":{"code":"internal","message":"boom"}}`))
	}))
	defer broken.Close()
	garbage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html>not json</html>"))
	}))
	defer garbage.Close()
	id := newID()
	cmds := [][]string{
		{"me"}, {"lists"}, {"tasks", id}, {"show", id}, {"add", id, "x"}, {"add", "--sub-of", id, "x"},
		{"edit", id, "--title", "y"}, {"done", id}, {"reopen", id}, {"rm", id}, {"changes"}, {"smoke"}, {"tasks", "--all"}, {"trash"}, {"restore", id}, {"restore", "--list", id},
		{"--json", "lists"}, {"--json", "changes"},
	}
	for _, base := range []string{deadURL, broken.URL, garbage.URL} {
		for _, args := range cmds {
			var o, er bytes.Buffer
			full := append([]string{"--url", base, "--key", "tdn_x"}, args...)
			if base == garbage.URL && args[0] == "rm" {
				continue // a 200 with a body nobody reads is still a deletion
			}
			if code := todonecli.Run(full, &o, &er, func(string) string { return "" }); code != 1 {
				t.Errorf("%s todone %v: exit %d, want 1\n%s%s", base, args, code, o.String(), er.String())
			}
		}
	}
}

// One request fails, in turn each request the smoke test makes: it must notice every time (exit 1, a ✗ line), still
// clean up, and never hang. This is also what shows each step's failure branch is a real check.
func TestCLISmokeNoticesAnyOneRequestFailing(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	key := sam.mintKey("smoke", "write").Token
	admin := e.apiAs(sam, "write")
	e.srv.keyReads, e.srv.keyWrites, e.srv.personKeyReads, e.srv.writes = newLimiter(1e6, 1e6), newLimiter(1e6, 1e6), newLimiter(1e6, 1e6), newLimiter(1e6, 1e6) // two hundred runs would otherwise wait on the limit
	target, _ := url.Parse(e.base)
	proxy := httputil.NewSingleHostReverseProxy(target)
	var count, failAt int
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count++
		if count == failAt {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(500)
			_, _ = w.Write([]byte(`{"error":{"code":"internal","message":"boom"}}`))
			return
		}
		proxy.ServeHTTP(w, r)
	}))
	defer front.Close()
	for failAt = 1; failAt < 200; failAt++ {
		count = 0
		var o, er bytes.Buffer
		code := todonecli.Run([]string{"--url", front.URL, "--key", key, "smoke"}, &o, &er, func(string) string { return "" })
		if count < failAt {
			if code != 0 {
				t.Fatalf("with no failure injected: %d\n%s%s", code, o.String(), er.String())
			}
			break
		}
		if code != 1 {
			t.Errorf("request %d failing went unnoticed: exit %d\n%s", failAt, code, o.String())
		}
		// a list may stay behind only when the failed request was the one that deletes it, and then the tool said so
		var left struct{ Lists []store.RList }
		admin.mustJSON("GET", "/api/v1/lists", nil, 200, &left)
		if len(left.Lists) > 0 && !strings.Contains(o.String(), "could not be deleted") {
			t.Errorf("request %d failing left a list behind without saying so\n%s", failAt, o.String())
		}
		for _, l := range left.Lists {
			admin.mustJSON("DELETE", "/api/v1/lists/"+l.ID, nil, 204, nil)
		}
	}
	if failAt < 20 {
		t.Fatalf("the smoke test made only %d requests", failAt)
	}
	var ls struct{ Lists []store.RList }
	admin.mustJSON("GET", "/api/v1/lists", nil, 200, &ls)
	if len(ls.Lists) != 0 {
		t.Errorf("%d lists left behind", len(ls.Lists))
	}
}
