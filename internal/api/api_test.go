package api

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/lib/pq"

	"todone-web-api/internal/auth"
	"todone-web-api/internal/hlc"
	"todone-web-api/internal/merge"
	"todone-web-api/internal/store"
)

// Like the other Postgres-backed tests: needs a disposable database
// (PGDATABASE must contain "test"), own schema, skips without one.
const testSchema = "t_api"

var (
	testStore *store.Store
	rawDB     *sql.DB
)

func TestMain(m *testing.M) {
	if dsn, ok := testDSN(); ok {
		admin, err := sql.Open("postgres", dsn)
		if err == nil {
			_, err = admin.Exec(`DROP SCHEMA IF EXISTS ` + testSchema + ` CASCADE; CREATE SCHEMA ` + testSchema)
			admin.Close()
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "api: test db reset failed: %v\n", err)
		} else if s, err := store.Open(dsn + " search_path=" + testSchema); err != nil {
			fmt.Fprintf(os.Stderr, "api: test db open failed: %v\n", err)
		} else if db, err := sql.Open("postgres", dsn+" search_path="+testSchema); err != nil {
			fmt.Fprintf(os.Stderr, "api: test db open failed: %v\n", err)
		} else {
			testStore, rawDB = s, db
		}
	}
	if testStore == nil {
		fmt.Println("NOTE: api tests skipped - set PGHOST/PGUSER/PGPASSWORD/PGDATABASE (PGDATABASE must contain \"test\")")
	}
	code := m.Run()
	if testStore != nil {
		testStore.Close()
		rawDB.Close()
	}
	os.Exit(code)
}

func testDSN() (string, bool) {
	host, user, pw, name := os.Getenv("PGHOST"), os.Getenv("PGUSER"), os.Getenv("PGPASSWORD"), os.Getenv("PGDATABASE")
	if host == "" || user == "" || name == "" {
		return "", false
	}
	if !strings.Contains(strings.ToLower(name), "test") {
		fmt.Fprintf(os.Stderr, "refusing to run against %q: PGDATABASE must contain \"test\"\n", name)
		return "", false
	}
	port, ssl := os.Getenv("PGPORT"), os.Getenv("PGSSLMODE")
	if port == "" {
		port = "5432"
	}
	if ssl == "" {
		ssl = "disable"
	}
	return fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=%s", host, port, user, pw, name, ssl), true
}

// ---- harness ----

type env struct {
	t    *testing.T
	ts   *httptest.Server
	srv  *Server
	auth *auth.Auth
	base string
}

type envOpts struct {
	sessionTTL time.Duration
	auth       func(*auth.Config)
}

func newEnv(t *testing.T, opts ...envOpts) *env {
	t.Helper()
	if testStore == nil {
		t.Skip("no test database configured")
	}
	// A nudge still being sent for the previous test reads these tables, and Postgres may then call it a deadlock and
	// cancel the TRUNCATE rather than the read. It is over in moments, so try again.
	for try := 1; ; try++ {
		_, err := rawDB.Exec(`TRUNCATE sessions, conflicts, entities, list_members, lists, users CASCADE`)
		if err == nil {
			break
		}
		if try == 5 || !strings.Contains(err.Error(), "deadlock detected") {
			t.Fatal(err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	var o envOpts
	if len(opts) > 0 {
		o = opts[0]
	}
	ts := httptest.NewUnstartedServer(nil)
	ts.Start()
	t.Cleanup(ts.Close)
	cfg := auth.Config{Issuer: "http://127.0.0.1:1", ClientID: "todone", ClientSecret: "s3cret", BaseURL: ts.URL, SessionTTL: o.sessionTTL}
	if o.auth != nil {
		o.auth(&cfg)
	}
	a, err := auth.New(cfg, testStore)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := New(testStore, a, ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	ts.Config.Handler = srv.Handler()
	t.Cleanup(func() { testStore.SetNotifier(nil); testStore.SetClock(time.Now) })
	return &env{t: t, ts: ts, srv: srv, auth: a, base: ts.URL}
}

// person is a signed-in user with a session cookie.
type person struct {
	e     *env
	user  store.User
	token string
	dev   *hlc.Clock
}

func (e *env) signIn(name string) *person {
	e.t.Helper()
	u, err := testStore.UpsertUser(context.Background(), "sub-"+name, name, strings.ToUpper(name[:1])+name[1:])
	if err != nil {
		e.t.Fatal(err)
	}
	tok, err := testStore.CreateSession(context.Background(), u.ID, "test", 24*time.Hour)
	if err != nil {
		e.t.Fatal(err)
	}
	clk, _ := hlc.New(name + "phone")
	return &person{e: e, user: u, token: tok, dev: clk}
}

type resp struct {
	code int
	body []byte
	h    http.Header
}

func (r resp) json(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal(r.body, v); err != nil {
		t.Fatalf("response is not JSON (%d): %s", r.code, r.body)
	}
}

func (p *person) do(method, path string, body any, hdr ...string) resp {
	p.e.t.Helper()
	return p.e.raw(p.token, method, path, body, hdr...)
}

func (e *env) raw(token, method, path string, body any, hdr ...string) resp {
	e.t.Helper()
	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case []byte:
		rd = bytes.NewReader(b)
	case string:
		rd = strings.NewReader(b)
	case io.Reader: // a body whose length is not known up front (sent in chunks)
		rd = b
	default:
		j, _ := json.Marshal(b)
		rd = bytes.NewReader(j)
	}
	req, _ := http.NewRequest(method, e.base+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: token})
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Timeout: 10 * time.Second}
	res, err := c.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return resp{res.StatusCode, b, res.Header}
}

func jv(v any) json.RawMessage { b, _ := json.Marshal(v); return b }

func (p *person) change(typ, id string, kv ...any) merge.Change {
	c := merge.Change{Type: typ, ID: id, Fields: map[string]merge.FieldState{}}
	for i := 0; i < len(kv); i += 2 {
		c.Fields[kv[i].(string)] = merge.FieldState{Value: jv(kv[i+1]), Stamp: p.dev.Now()}
	}
	return c
}

func newID() string { return uuid.NewString() }

func (p *person) push(cs ...merge.Change) []store.ChangeResult {
	p.e.t.Helper()
	r := p.do("POST", "/api/sync/push", map[string]any{"changes": cs})
	if r.code != 200 {
		p.e.t.Fatalf("push: %d %s", r.code, r.body)
	}
	var out struct {
		Results []store.ChangeResult `json:"results"`
	}
	r.json(p.e.t, &out)
	return out.Results
}

func (p *person) pull(cursors map[string]int64) store.PullResult {
	p.e.t.Helper()
	if cursors == nil {
		cursors = map[string]int64{}
	}
	r := p.do("POST", "/api/sync/pull", map[string]any{"cursors": cursors})
	if r.code != 200 {
		p.e.t.Fatalf("pull: %d %s", r.code, r.body)
	}
	var out store.PullResult
	r.json(p.e.t, &out)
	return out
}

func (p *person) newList(name string) string {
	p.e.t.Helper()
	id := newID()
	res := p.push(p.change("list", id, "name", name))
	if !res[0].OK {
		p.e.t.Fatalf("create list: %s", res[0].Error)
	}
	return id
}

func (p *person) addTask(list, title string) string {
	p.e.t.Helper()
	id := newID()
	res := p.push(p.change("task", id, "list_id", list, "parent_id", nil, "title", title, "position", "V"))
	if !res[0].OK {
		p.e.t.Fatalf("add task: %s", res[0].Error)
	}
	return id
}

func (p *person) share(list string, with *person, role string) resp {
	return p.do("PUT", "/api/lists/"+list+"/members/"+with.user.Username, map[string]string{"role": role})
}

// ---- tests ----

func TestEveryAPIRouteRequiresASession(t *testing.T) {
	e := newEnv(t)
	routes := [][2]string{
		{"GET", "/api/me"}, {"POST", "/api/sync/push"}, {"POST", "/api/sync/pull"}, {"GET", "/api/events"},
		{"GET", "/api/lists/" + newID() + "/members"}, {"PUT", "/api/lists/" + newID() + "/members/sam"},
		{"DELETE", "/api/lists/" + newID() + "/members/" + newID()}, {"GET", "/api/conflicts"},
		{"POST", "/api/conflicts/1/dismiss"}, {"GET", "/api/nonexistent"},
	}
	for _, r := range routes {
		res := e.raw("", r[0], r[1], map[string]any{})
		if res.code != 401 && !(r[1] == "/api/nonexistent" && res.code == 404) {
			t.Errorf("%s %s: status %d, want 401", r[0], r[1], res.code)
		}
		if loc := res.h.Get("Location"); loc != "" {
			t.Errorf("%s %s: redirected to %q; a service worker cannot follow a login redirect", r[0], r[1], loc)
		}
		if ct := res.h.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Errorf("%s %s: content-type %q, want JSON", r[0], r[1], ct)
		}
	}
}

func TestSessionLifecycle(t *testing.T) {
	e := newEnv(t, envOpts{sessionTTL: 24 * time.Hour})
	sam := e.signIn("sam")

	var me store.User
	r := sam.do("GET", "/api/me", nil)
	if r.code != 200 {
		t.Fatalf("valid session: %d %s", r.code, r.body)
	}
	r.json(t, &me)
	if me.Username != "sam" {
		t.Fatalf("me = %+v", me)
	}

	for _, bad := range []string{"garbage", sam.token + "x", sam.token[:len(sam.token)-2], strings.ToUpper(sam.token)} {
		if r := e.raw(bad, "GET", "/api/me", nil); r.code != 401 {
			t.Errorf("tampered cookie %q accepted: %d", bad, r.code)
		}
	}

	// Sliding expiry: use it every 23h and it never dies; leave it 25h and it does.
	now := time.Now()
	testStore.SetClock(func() time.Time { return now })
	tok, _ := testStore.CreateSession(context.Background(), sam.user.ID, "slide", 24*time.Hour)
	for i := 0; i < 4; i++ {
		now = now.Add(23 * time.Hour)
		if r := e.raw(tok, "GET", "/api/me", nil); r.code != 200 {
			t.Fatalf("active session expired after %d x 23h: %d", i+1, r.code)
		}
	}
	now = now.Add(25 * time.Hour)
	if r := e.raw(tok, "GET", "/api/me", nil); r.code != 401 {
		t.Fatalf("idle session still valid after 25h: %d", r.code)
	}

	// Logout kills the session server-side, so a stolen cookie dies too.
	testStore.SetClock(time.Now)
	if r := sam.do("POST", "/auth/logout", nil); r.code != 204 {
		t.Fatalf("logout: %d", r.code)
	}
	if r := sam.do("GET", "/api/me", nil); r.code != 401 {
		t.Fatalf("session survived logout: %d", r.code)
	}
}

func TestTokensAreStoredHashed(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	var n int
	if err := rawDB.QueryRow(`SELECT count(*) FROM sessions WHERE encode(token_hash,'escape') LIKE '%' || $1 || '%'`, sam.token[:10]).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal("raw session token found in the database")
	}
}

func TestCrossOriginWritesAreRefused(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	body := map[string]any{"cursors": map[string]int64{}}
	cases := []struct {
		name string
		hdr  []string
		want int
	}{
		{"same origin", []string{"Origin", e.base}, 200},
		{"no origin (non-browser client)", nil, 200},
		{"foreign origin", []string{"Origin", "https://evil.example"}, 403},
		{"null origin", []string{"Origin", "null"}, 403},
		{"fetch metadata says cross-site", []string{"Sec-Fetch-Site", "cross-site"}, 403},
		{"fetch metadata says same-origin", []string{"Sec-Fetch-Site", "same-origin"}, 200},
	}
	for _, c := range cases {
		if r := sam.do("POST", "/api/sync/pull", body, c.hdr...); r.code != c.want {
			t.Errorf("%s: %d, want %d", c.name, r.code, c.want)
		}
	}
	// Reads are not blocked by origin.
	if r := sam.do("GET", "/api/me", nil, "Origin", "https://evil.example"); r.code != 200 {
		t.Errorf("GET with foreign origin: %d", r.code)
	}
}

func TestPushPullOverHTTP(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	list := sam.newList("Groceries")
	task := sam.addTask(list, "Milk")

	got := sam.pull(nil)
	if len(got.Lists) != 1 || got.Lists[0].Role != "owner" || len(got.Entities) != 2 {
		t.Fatalf("pull = %+v", got)
	}
	// Incremental: nothing new.
	again := sam.pull(map[string]int64{list: got.Lists[0].Version})
	if len(again.Entities) != 0 {
		t.Fatalf("up-to-date pull returned %d entities", len(again.Entities))
	}
	// An edit sent without list_id works (same-batch/stored lookups).
	res := sam.push(sam.change("task", task, "completed", true))
	if !res[0].OK {
		t.Fatalf("edit: %s", res[0].Error)
	}
}

func TestMalformedAndOversizedRequests(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	big := `{"changes":[]` + strings.Repeat(" ", maxBody+10) + `}`
	var many []merge.Change
	for i := 0; i < maxChanges+1; i++ {
		many = append(many, merge.Change{Type: "list", ID: newID()})
	}
	cases := []struct {
		name string
		path string
		body any
		want int
	}{
		{"not json", "/api/sync/push", "{nope", 400},
		{"unknown top-level field (typo must not be silently ignored)", "/api/sync/push", `{"chnages":[]}`, 400},
		{"trailing garbage", "/api/sync/push", `{"changes":[]} extra`, 400},
		{"empty body", "/api/sync/pull", "", 400},
		{"too large", "/api/sync/push", big, 413},
		{"too many changes", "/api/sync/push", map[string]any{"changes": many}, 400},
		{"wrong type", "/api/sync/pull", `{"cursors":[1,2]}`, 400},
	}
	for _, c := range cases {
		if r := sam.do("POST", c.path, c.body); r.code != c.want {
			t.Errorf("%s: %d (%s), want %d", c.name, r.code, strings.TrimSpace(string(r.body)), c.want)
		}
	}
	// A bad change inside a valid push is rejected individually, not as an HTTP error.
	res := sam.push(merge.Change{Type: "task", ID: "nope"})
	if res[0].OK {
		t.Fatal("garbage change accepted")
	}
}

func TestSharingAPI(t *testing.T) {
	e := newEnv(t)
	sam, kim, lee := e.signIn("sam"), e.signIn("kim"), e.signIn("lee")
	list := sam.newList("Family")
	task := sam.addTask(list, "Milk")

	if r := kim.do("GET", "/api/lists/"+list+"/members", nil); r.code != 404 {
		t.Errorf("stranger can see membership: %d", r.code)
	}
	if r := sam.share(list, kim, "owner"); r.code != 400 {
		t.Errorf("invalid role: %d", r.code)
	}
	if r := sam.share(list, sam, "editor"); r.code != 400 {
		t.Errorf("sharing with yourself: %d", r.code)
	}
	if r := sam.do("PUT", "/api/lists/"+list+"/members/nobody", map[string]string{"role": "editor"}); r.code != 404 {
		t.Errorf("unknown user: %d", r.code)
	}
	if r := sam.share(list, kim, "viewer"); r.code != 204 {
		t.Fatalf("share: %d %s", r.code, r.body)
	}

	// Kim can read it but not write.
	if got := kim.pull(nil); len(got.Lists) != 1 || got.Lists[0].Role != "viewer" || got.Lists[0].Owner.Username != "sam" {
		t.Fatalf("kim's pull: %+v", got.Lists)
	}
	if res := kim.push(kim.change("task", task, "completed", true)); res[0].OK {
		t.Fatal("a viewer edited a task")
	}
	// A non-owner cannot manage sharing.
	if r := kim.share(list, lee, "editor"); r.code != 403 {
		t.Errorf("non-owner shared the list: %d", r.code)
	}
	// Promote, then Kim can write.
	sam.share(list, kim, "editor")
	if res := kim.push(kim.change("task", task, "completed", true)); !res[0].OK {
		t.Fatalf("editor rejected: %s", res[0].Error)
	}

	var ms struct {
		Members []store.Member `json:"members"`
	}
	r := kim.do("GET", "/api/lists/"+list+"/members", nil)
	r.json(t, &ms)
	if len(ms.Members) != 1 || ms.Members[0].Username != "kim" || ms.Members[0].Role != "editor" {
		t.Fatalf("members = %+v", ms.Members)
	}

	// Unsharing: Kim is told to drop the list.
	cur := map[string]int64{list: kim.pull(nil).Lists[0].Version}
	if r := sam.do("DELETE", "/api/lists/"+list+"/members/"+kim.user.ID, nil); r.code != 204 {
		t.Fatalf("unshare: %d", r.code)
	}
	if got := kim.pull(cur); len(got.Lists) != 0 || len(got.Removed) != 1 {
		t.Fatalf("after unshare: %+v", got)
	}
	// A member may leave on their own; may not remove others.
	sam.share(list, kim, "editor")
	sam.share(list, lee, "editor")
	if r := kim.do("DELETE", "/api/lists/"+list+"/members/"+lee.user.ID, nil); r.code != 403 {
		t.Errorf("member removed another member: %d", r.code)
	}
	if r := kim.do("DELETE", "/api/lists/"+list+"/members/"+kim.user.ID, nil); r.code != 204 {
		t.Errorf("member could not leave: %d", r.code)
	}
}

func TestConflictInboxOverHTTP(t *testing.T) {
	e := newEnv(t)
	sam, kim := e.signIn("sam"), e.signIn("kim")
	list := sam.newList("L")
	task := sam.addTask(list, "Dinner")
	sam.share(list, kim, "editor")

	// Both start from the same synced version of the title...
	var seen hlc.Stamp
	for _, e := range sam.pull(nil).Entities {
		if e.ID == task {
			seen = e.Fields["title"].Stamp
		}
	}
	kim.pull(nil)
	sam.dev.Observe(seen)
	kim.dev.Observe(seen)
	based := func(p *person, v string) merge.Change {
		c := p.change("task", task, "title", v)
		f := c.Fields["title"]
		f.Base = seen // what they were looking at when they edited
		c.Fields["title"] = f
		return c
	}
	// ...and each retitles it without having seen the other's edit.
	fromSam := based(sam, "Pizza")
	fromKim := based(kim, "Tacos")
	first, second, loser := sam, kim, kim
	if hlc.Compare(fromKim.Fields["title"].Stamp, fromSam.Fields["title"].Stamp) > 0 {
		first, second, loser = kim, sam, sam
	}
	chFirst, chSecond := fromSam, fromKim
	if first == kim {
		chFirst, chSecond = fromKim, fromSam
	}
	first.push(chFirst)
	second.push(chSecond)

	var inbox struct {
		Conflicts []store.Conflict `json:"conflicts"`
	}
	loser.do("GET", "/api/conflicts", nil).json(t, &inbox)
	if len(inbox.Conflicts) != 1 || inbox.Conflicts[0].Field != "title" {
		t.Fatalf("loser's inbox: %+v", inbox.Conflicts)
	}
	other := first
	other.do("GET", "/api/conflicts", nil).json(t, &inbox)
	if len(inbox.Conflicts) != 0 {
		t.Fatalf("winner has a conflict: %+v", inbox.Conflicts)
	}
	id := fmt.Sprint(func() int64 { loser.do("GET", "/api/conflicts", nil).json(t, &inbox); return inbox.Conflicts[0].ID }())
	if r := other.do("POST", "/api/conflicts/"+id+"/dismiss", nil); r.code != 404 {
		t.Errorf("someone else dismissed the conflict: %d", r.code)
	}
	if r := loser.do("POST", "/api/conflicts/"+id+"/dismiss", nil); r.code != 204 {
		t.Errorf("dismiss: %d", r.code)
	}
	if r := loser.do("POST", "/api/conflicts/abc/dismiss", nil); r.code != 400 {
		t.Errorf("bad id: %d", r.code)
	}
}

// ---- live updates (server-sent events) ----

type stream struct {
	lines chan string
	close func()
}

func (p *person) stream(t *testing.T) *stream {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, "GET", p.e.base+"/api/events", nil)
	req.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: p.token})
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	if res.StatusCode != 200 {
		res.Body.Close()
		cancel()
		t.Fatalf("events: status %d", res.StatusCode)
	}
	s := &stream{lines: make(chan string, 100), close: func() { cancel(); res.Body.Close() }}
	go func() {
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			s.lines <- sc.Text()
		}
		close(s.lines)
	}()
	t.Cleanup(s.close)
	return s
}

// waitFor returns the first line containing substr, or "" after the timeout.
func (s *stream) waitFor(substr string, d time.Duration) string {
	deadline := time.After(d)
	for {
		select {
		case l, ok := <-s.lines:
			if !ok {
				return ""
			}
			if strings.Contains(l, substr) {
				return l
			}
		case <-deadline:
			return ""
		}
	}
}

func TestEventsStreamNudgesTheRightPeople(t *testing.T) {
	e := newEnv(t)
	sam, kim, lee := e.signIn("sam"), e.signIn("kim"), e.signIn("lee")
	list := sam.newList("Family")
	sam.share(list, kim, "editor")

	ks, ls := kim.stream(t), lee.stream(t)
	if ks.waitFor("event: hello", 2*time.Second) == "" {
		t.Fatal("no hello on the stream")
	}
	ls.waitFor("event: hello", 2*time.Second)

	sam.addTask(list, "Milk")
	// Wait for the "list changed" event specifically: the earlier share also sent
	// Kim an "access" event, delivered asynchronously, which may arrive first.
	line := ks.waitFor(`"type":"list"`, 3*time.Second)
	if line == "" || !strings.Contains(line, list) {
		t.Fatalf("kim was not told about the change (%q)", line)
	}
	if l := ls.waitFor(list, 700*time.Millisecond); l != "" {
		t.Fatalf("lee has no access but was nudged: %s", l)
	}

	// Sharing with lee nudges lee (access changed) so the list appears.
	sam.share(list, lee, "viewer")
	if l := ls.waitFor(`"type":"access"`, 3*time.Second); l == "" {
		t.Fatal("lee was not told the list was shared with them")
	}
	// Unsharing nudges the person who lost access, even though they are no
	// longer in the audience.
	sam.do("DELETE", "/api/lists/"+list+"/members/"+lee.user.ID, nil)
	if l := ls.waitFor(`"type":"access"`, 3*time.Second); l == "" {
		t.Fatal("lee was not told they lost access")
	}
}

func TestEventsKeepaliveCleanupAndLimit(t *testing.T) {
	e := newEnv(t)
	e.srv.SetPingInterval(50 * time.Millisecond)
	sam := e.signIn("sam")

	s := sam.stream(t)
	if s.waitFor(": ping", 2*time.Second) == "" {
		t.Fatal("no keepalive ping")
	}
	if n := e.srv.Hub().Streams(sam.user.ID); n != 1 {
		t.Fatalf("streams = %d", n)
	}
	s.close()
	deadline := time.Now().Add(3 * time.Second)
	for e.srv.Hub().Streams(sam.user.ID) != 0 {
		if time.Now().After(deadline) {
			t.Fatal("subscription leaked after the client disconnected")
		}
		time.Sleep(20 * time.Millisecond)
	}

	// A runaway client cannot open unlimited streams.
	for i := 0; i < maxStreamsUser; i++ {
		sam.stream(t)
	}
	if r := sam.do("GET", "/api/events", nil); r.code != 429 {
		// do() would block on a live stream, so only reach here if refused.
		t.Fatalf("stream %d: %d, want 429", maxStreamsUser+1, r.code)
	}
}

func TestTaskHistoryOverHTTP(t *testing.T) {
	e := newEnv(t)
	sam, kim := e.signIn("sam"), e.signIn("kim")
	list := sam.newList("L")
	task := sam.addTask(list, "Dinner")
	sam.push(sam.change("task", task, "title", "Supper"))

	var got store.HistoryResult
	r := sam.do("GET", "/api/tasks/"+task+"/history", nil)
	if r.code != 200 {
		t.Fatalf("history: %d", r.code)
	}
	r.json(t, &got)
	if len(got.Entries) != 2 || got.Entries[0].Field != "title" || got.Entries[0].Name != "Sam" {
		t.Errorf("entries: %+v", got.Entries)
	}
	for path, want := range map[string]int{
		"/api/tasks/" + task + "/history?before=nonsense": 400,
		"/api/tasks/not-an-id/history":                    404,
		"/api/tasks/" + newID() + "/history":              404,
	} {
		if r := sam.do("GET", path, nil); r.code != want {
			t.Errorf("%s: %d, want %d", path, r.code, want)
		}
	}
	if r := kim.do("GET", "/api/tasks/"+task+"/history", nil); r.code != 404 {
		t.Errorf("a stranger: %d", r.code)
	}
	if r := e.raw("", "GET", "/api/tasks/"+task+"/history", nil); r.code != 401 {
		t.Errorf("signed out: %d", r.code)
	}

	// A subtask that left for another list: the names the app reads it by.
	other := sam.newList("Other")
	sub, moved := newID(), newID()
	sam.push(sam.change("task", sub, "list_id", list, "parent_id", task, "title", "Napkins", "position", "V"))
	sam.push(sam.change("task", moved, "list_id", other, "title", "Napkins", "position", "V", "moved_from", sub))
	sam.push(sam.change("task", sub, "deleted", true))
	body := string(sam.do("GET", "/api/tasks/"+task+"/history", nil).body)
	for _, want := range []string{`"field":"moved_out"`, `"sub":"Napkins"`, `"to":{"list":"` + other + `"}`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s in %s", want, body)
		}
	}
	body = string(sam.do("GET", "/api/tasks/"+moved+"/history", nil).body)
	for _, want := range []string{`"field":"moved"`, `"from":{"list":"` + list + `","under":"Supper"}`, `"to":{"list":"` + other + `"}`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s in %s", want, body)
		}
	}
	if strings.Contains(body, `"sub"`) {
		t.Errorf("its own entries have no sub: %s", body)
	}
}
