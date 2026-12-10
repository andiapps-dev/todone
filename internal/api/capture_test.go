package api

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"todone-web-api/internal/store"
)

type tokenOut struct {
	Token string         `json:"token"`
	Item  store.APIToken `json:"item"`
}

func (p *person) mintToken(label string) string {
	p.e.t.Helper()
	r := p.do("POST", "/api/tokens", map[string]any{"label": label})
	if r.code != 201 {
		p.e.t.Fatalf("mint token: %d %s", r.code, r.body)
	}
	var out tokenOut
	r.json(p.e.t, &out)
	return out.Token
}

// bearer calls the API the way the browser extension does: a token, and an
// Origin that is not the app's.
func (e *env) bearer(token, method, path string, body any) resp {
	e.t.Helper()
	return e.raw("", method, path, body, "Authorization", "Bearer "+token, "Origin", "chrome-extension://abcdefghijklmnop")
}

type captured struct {
	ListID    string `json:"listId"`
	ListName  string `json:"listName"`
	TaskID    string `json:"taskId"`
	Duplicate bool   `json:"duplicate"`
}

func (p *person) titlesInOrder(list string) []string {
	p.e.t.Helper()
	pr := p.pull(nil)
	type row struct{ title, pos string }
	var rows []row
	for _, e := range pr.Entities {
		if e.Type != "task" || e.ListID != list {
			continue
		}
		var title, pos string
		_ = jsonUnmarshal(e.Fields["title"].Value, &title)
		_ = jsonUnmarshal(e.Fields["position"].Value, &pos)
		rows = append(rows, row{title, pos})
	}
	for i := range rows {
		for j := i + 1; j < len(rows); j++ {
			if rows[j].pos < rows[i].pos {
				rows[i], rows[j] = rows[j], rows[i]
			}
		}
	}
	out := []string{}
	for _, r := range rows {
		out = append(out, r.title)
	}
	return out
}

func TestTokensAreSecretRevocableAndCookieManaged(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Chrome")
	if !strings.HasPrefix(tok, "tdn_") {
		t.Fatalf("token %q has no prefix", tok)
	}
	var list struct{ Tokens []store.APIToken }
	sam.do("GET", "/api/tokens", nil).json(t, &list)
	if len(list.Tokens) != 1 || list.Tokens[0].Label != "Chrome" {
		t.Fatalf("tokens: %+v", list.Tokens)
	}
	if r := sam.do("GET", "/api/tokens", nil); strings.Contains(string(r.body), tok) {
		t.Fatal("the secret is listed again after creation")
	}
	var n int
	rawDB.QueryRow(`SELECT count(*) FROM api_tokens WHERE encode(token_hash,'escape') LIKE '%'||$1||'%'`, tok[:12]).Scan(&n)
	if n != 0 {
		t.Fatal("the token is stored in the clear")
	}

	// A token works for capture, and only there.
	if r := e.bearer(tok, "GET", "/api/capture/targets", nil); r.code != 200 {
		t.Fatalf("token on capture: %d %s", r.code, r.body)
	}
	for _, p := range [][2]string{{"GET", "/api/me"}, {"POST", "/api/sync/pull"}, {"GET", "/api/tokens"}, {"POST", "/api/tokens"}, {"GET", "/api/conflicts"}, {"GET", "/api/admin/users"}} {
		// The extension's foreign Origin is only tolerated on capture routes, so
		// the cookie-route guard answers 403 before authentication would say 401:
		// either way a token gets nowhere.
		if r := e.bearer(tok, p[0], p[1], map[string]any{}); r.code != 401 && r.code != 403 {
			t.Errorf("%s %s with a capture token: %d, want a refusal", p[0], p[1], r.code)
		}
		// And with no foreign Origin at all (a plain client), it is simply not signed in.
		if r := e.raw("", p[0], p[1], map[string]any{}, "Authorization", "Bearer "+tok); r.code != 401 {
			t.Errorf("%s %s with only a capture token: %d, want 401", p[0], p[1], r.code)
		}
	}
	for _, bad := range []string{"tdn_", "tdn_garbage", tok + "x", "Bearer", "", "tdn_" + strings.Repeat("A", 43)} {
		if r := e.bearer(bad, "GET", "/api/capture/targets", nil); r.code != 401 {
			t.Errorf("bad token %q accepted: %d", bad, r.code)
		}
	}

	// Revoking kills it at once.
	if r := sam.do("DELETE", "/api/tokens/"+itoa(list.Tokens[0].ID), nil); r.code != 204 {
		t.Fatalf("delete: %d", r.code)
	}
	if r := e.bearer(tok, "GET", "/api/capture/targets", nil); r.code != 401 {
		t.Fatalf("a deleted token still works: %d", r.code)
	}
	// Someone else's token cannot be deleted.
	kim := e.signIn("kim")
	kt := kim.mintToken("Kim")
	_ = kt
	var kl struct{ Tokens []store.APIToken }
	kim.do("GET", "/api/tokens", nil).json(t, &kl)
	if r := sam.do("DELETE", "/api/tokens/"+itoa(kl.Tokens[0].ID), nil); r.code != 404 {
		t.Fatalf("sam deleted kim's token: %d", r.code)
	}
	if r := e.bearer(kt, "GET", "/api/capture/targets", nil); r.code != 200 {
		t.Fatal("kim's token was affected")
	}
}

func TestTokenLimitAndNames(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	if r := sam.do("POST", "/api/tokens", map[string]any{"label": "  "}); r.code != 400 {
		t.Fatalf("blank name: %d", r.code)
	}
	for i := 0; i < store.MaxTokens; i++ {
		sam.mintToken("t")
	}
	if r := sam.do("POST", "/api/tokens", map[string]any{"label": "one too many"}); r.code != 400 {
		t.Fatalf("the limit was not enforced: %d", r.code)
	}
}

func TestBlockedPeopleAndRevokedAccessLoseTheirTokens(t *testing.T) {
	e := newEnv(t)
	sam, kim := e.signInAdmin("sam"), e.signIn("kim")
	tok := kim.mintToken("Chrome")
	if r := e.bearer(tok, "GET", "/api/capture/targets", nil); r.code != 200 {
		t.Fatal("setup")
	}
	if r := sam.do("POST", "/api/admin/users/"+kim.user.ID+"/revoke", nil); r.code != 204 {
		t.Fatalf("revoke: %d", r.code)
	}
	if r := e.bearer(tok, "GET", "/api/capture/targets", nil); r.code != 401 {
		t.Fatalf("a blocked person's token still works: %d", r.code)
	}
}

func TestSavingALinkPutsItAtTheTopWithItsSummary(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Chrome")
	list := sam.newList("Watch later")
	first := sam.addTask(list, "Already here")
	_ = first

	r := e.bearer(tok, "POST", "/api/capture", map[string]any{
		"url": "https://example.com/video?id=1#t=30", "title": "  A great   video ", "summary": "Why it is great.", "listId": list})
	if r.code != 201 {
		t.Fatalf("capture: %d %s", r.code, r.body)
	}
	var c captured
	r.json(t, &c)
	if c.ListName != "Watch later" || c.Duplicate || c.TaskID == "" {
		t.Fatalf("result: %+v", c)
	}
	if got := sam.titlesInOrder(list); len(got) != 2 || got[0] != "A great video" {
		t.Fatalf("order = %v, want the new link on top with whitespace tidied", got)
	}
	pr := sam.pull(nil)
	var found bool
	for _, en := range pr.Entities {
		if en.ID == c.TaskID {
			found = true
			var u, d string
			_ = jsonUnmarshal(en.Fields["url"].Value, &u)
			_ = jsonUnmarshal(en.Fields["description"].Value, &d)
			if u != "https://example.com/video?id=1" || d != "Why it is great." {
				t.Fatalf("url=%q (fragment must go) description=%q", u, d)
			}
		}
	}
	if !found {
		t.Fatal("the saved link did not reach the person's sync")
	}

	// A second, newer link lands above the first.
	e.bearer(tok, "POST", "/api/capture", map[string]any{"url": "https://example.com/two", "title": "Two", "listId": list})
	if got := sam.titlesInOrder(list); got[0] != "Two" || got[1] != "A great video" {
		t.Fatalf("order = %v", got)
	}
}

func TestTheSameLinkIsNotSavedTwice(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Chrome")
	list := sam.newList("Read later")
	body := map[string]any{"url": "https://example.com/a", "title": "A", "listId": list}
	r1 := e.bearer(tok, "POST", "/api/capture", body)
	body["url"] = "https://example.com/a#comments" // same page, different spot
	r2 := e.bearer(tok, "POST", "/api/capture", body)
	var c1, c2 captured
	r1.json(t, &c1)
	r2.json(t, &c2)
	if r2.code != 200 || !c2.Duplicate || c2.TaskID != c1.TaskID {
		t.Fatalf("second save: %d %+v (first %+v)", r2.code, c2, c1)
	}
	if got := sam.titlesInOrder(list); len(got) != 1 {
		t.Fatalf("%d tasks, want 1", len(got))
	}
}

func TestSavingToANewListCreatesItOnceAndReusesItByName(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Chrome")
	r := e.bearer(tok, "POST", "/api/capture", map[string]any{"url": "https://example.com/1", "title": "One", "newList": "Watch later"})
	if r.code != 201 {
		t.Fatalf("new list: %d %s", r.code, r.body)
	}
	var c1, c2 captured
	r.json(t, &c1)
	r = e.bearer(tok, "POST", "/api/capture", map[string]any{"url": "https://example.com/2", "title": "Two", "newList": "  watch LATER "})
	r.json(t, &c2)
	if c2.ListID != c1.ListID {
		t.Fatalf("a second list was made for the same name: %s vs %s", c1.ListID, c2.ListID)
	}
	if got := sam.titlesInOrder(c1.ListID); len(got) != 2 || got[0] != "Two" {
		t.Fatalf("order = %v", got)
	}
	var ts struct{ Lists []store.CaptureTarget }
	e.bearer(tok, "GET", "/api/capture/targets", nil).json(t, &ts)
	if len(ts.Lists) != 1 || ts.Lists[0].Name != "Watch later" || ts.Lists[0].Role != "owner" {
		t.Fatalf("targets: %+v", ts.Lists)
	}
}

func TestCaptureRespectsWhoMayWriteWhere(t *testing.T) {
	e := newEnv(t)
	sam, kim, lee := e.signIn("sam"), e.signIn("kim"), e.signIn("lee")
	list := sam.newList("Family")
	sam.share(list, kim, "viewer")
	sam.share(list, lee, "editor")
	body := map[string]any{"url": "https://example.com/x", "title": "X", "listId": list}

	kt, lt := kim.mintToken("k"), lee.mintToken("l")
	if r := e.bearer(kt, "POST", "/api/capture", body); r.code != 403 {
		t.Fatalf("a viewer saved to a read-only list: %d", r.code)
	}
	if r := e.bearer(lt, "POST", "/api/capture", body); r.code != 201 {
		t.Fatalf("an editor could not: %d %s", r.code, r.body)
	}
	// A stranger sees the same answer as for a list that does not exist.
	stranger := e.signIn("max")
	if r := e.bearer(stranger.mintToken("m"), "POST", "/api/capture", body); r.code != 404 {
		t.Fatalf("a stranger: %d", r.code)
	}
	// Viewers are not offered read-only lists; editors are.
	var ks, ls struct{ Lists []store.CaptureTarget }
	e.bearer(kt, "GET", "/api/capture/targets", nil).json(t, &ks)
	e.bearer(lt, "GET", "/api/capture/targets", nil).json(t, &ls)
	if len(ks.Lists) != 0 || len(ls.Lists) != 1 || ls.Lists[0].Role != "editor" {
		t.Fatalf("viewer sees %+v, editor sees %+v", ks.Lists, ls.Lists)
	}
	// The editor's save reaches the owner.
	if got := sam.titlesInOrder(list); len(got) != 1 || got[0] != "X" {
		t.Fatalf("owner sees %v", got)
	}
}

func TestCaptureRefusesLinksThatWouldDoHarmWhenTapped(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Chrome")
	list := sam.newList("L")
	for _, u := range []string{"javascript:alert(1)", "data:text/html,<script>1</script>", "file:///etc/passwd", "ftp://example.com/x",
		"//example.com/x", "example.com", "https://", "https://user:pw@example.com/", "https://exa mple.com/", "https://example.com/a\nb",
		"https://example.com/" + strings.Repeat("a", 2100)} {
		if r := e.bearer(tok, "POST", "/api/capture", map[string]any{"url": u, "title": "x", "listId": list}); r.code != 400 {
			t.Errorf("accepted %.40q: %d", u, r.code)
		}
	}
	if got := sam.titlesInOrder(list); len(got) != 0 {
		t.Fatalf("a bad link was stored: %v", got)
	}
	// Both or neither of list/newList is a mistake.
	for _, b := range []map[string]any{
		{"url": "https://example.com", "title": "x"},
		{"url": "https://example.com", "title": "x", "listId": list, "newList": "Y"},
	} {
		if r := e.bearer(tok, "POST", "/api/capture", b); r.code != 400 {
			t.Errorf("%v accepted: %d", b, r.code)
		}
	}
	// A missing title falls back to the site name; an overlong one is shortened, not refused.
	e.bearer(tok, "POST", "/api/capture", map[string]any{"url": "https://news.example.org/story", "title": "", "listId": list})
	e.bearer(tok, "POST", "/api/capture", map[string]any{"url": "https://example.com/long", "title": strings.Repeat("é", 900), "listId": list})
	got := sam.titlesInOrder(list)
	if len(got) != 2 || len([]rune(got[0])) != 500 || got[1] != "news.example.org" {
		t.Fatalf("titles = %v", got)
	}
}

func TestOnlyCaptureRoutesAcceptAForeignOrigin(t *testing.T) {
	// The extension's origin is let through for token calls on capture routes
	// only; a cookie request from another origin is still refused everywhere.
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Chrome")
	list := sam.newList("L")
	body := map[string]any{"url": "https://example.com/x", "title": "x", "listId": list}
	if r := sam.do("POST", "/api/capture", body, "Origin", "https://evil.example"); r.code != 403 {
		t.Fatalf("a cookie capture from another site: %d", r.code)
	}
	if r := sam.do("POST", "/api/tokens", map[string]any{"label": "x"}, "Origin", "https://evil.example"); r.code != 403 {
		t.Fatalf("minting a token from another site: %d", r.code)
	}
	// A bearer header on a non-capture route is not a way round the check.
	if r := e.raw(sam.token, "POST", "/api/sync/push", map[string]any{"changes": []any{}}, "Authorization", "Bearer "+tok, "Origin", "https://evil.example"); r.code != 403 {
		t.Fatalf("bearer header bypassed the origin check on a cookie route: %d", r.code)
	}
	if r := e.bearer(tok, "POST", "/api/capture", body); r.code != 201 {
		t.Fatalf("the extension itself: %d %s", r.code, r.body)
	}
}

func TestSavedLinksAreRecentlyUsedTokensAreTracked(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Chrome")
	e.bearer(tok, "GET", "/api/capture/targets", nil)
	var l struct{ Tokens []store.APIToken }
	sam.do("GET", "/api/tokens", nil).json(t, &l)
	if l.Tokens[0].LastUsedAt == nil || time.Since(*l.Tokens[0].LastUsedAt) > time.Minute {
		t.Fatalf("last used not recorded: %+v", l.Tokens[0])
	}
}

func itoa(n int64) string                 { return strconv.FormatInt(n, 10) }
func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

func TestAThingSaidOutLoudIsATaskWithNoLinkAndAnOptionalDueDate(t *testing.T) {
	// What the phone and watch voice app sends: words, maybe a list and a day.
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	r := e.bearer(tok, "POST", "/api/capture", map[string]any{"title": "  Buy   milk ", "newList": "Inbox", "due": "2026-12-01"})
	if r.code != 201 {
		t.Fatalf("plain task: %d %s", r.code, r.body)
	}
	var c captured
	r.json(t, &c)
	var got struct{ title, due, url string }
	var hasURL bool
	for _, en := range sam.pull(nil).Entities {
		if en.ID == c.TaskID {
			_ = jsonUnmarshal(en.Fields["title"].Value, &got.title)
			_ = jsonUnmarshal(en.Fields["due_date"].Value, &got.due)
			_, hasURL = en.Fields["url"]
		}
	}
	if got.title != "Buy milk" || got.due != "2026-12-01" || hasURL {
		t.Fatalf("task = %+v hasURL=%v", got, hasURL)
	}
	// Saying the same thing twice is two tasks (only links are deduplicated), in the same list.
	r2 := e.bearer(tok, "POST", "/api/capture", map[string]any{"title": "Buy milk", "newList": "inbox"})
	var c2 captured
	r2.json(t, &c2)
	if r2.code != 201 || c2.Duplicate || c2.ListID != c.ListID || c2.TaskID == c.TaskID {
		t.Fatalf("second: %d %+v", r2.code, c2)
	}
	if got := sam.titlesInOrder(c.ListID); len(got) != 2 {
		t.Fatalf("tasks = %v", got)
	}
	for name, body := range map[string]map[string]any{
		"nothing to save":    {"newList": "Inbox"},
		"blank words":        {"title": "   ", "newList": "Inbox"},
		"a made-up date":     {"title": "x", "newList": "Inbox", "due": "2026-02-30"},
		"a date in words":    {"title": "x", "newList": "Inbox", "due": "tomorrow"},
		"a bad link as well": {"title": "x", "url": "javascript:alert(1)", "newList": "Inbox"},
	} {
		if r := e.bearer(tok, "POST", "/api/capture", body); r.code != 400 {
			t.Errorf("%s accepted: %d", name, r.code)
		}
	}
}

func TestARetryWithTheSameIdAddsNothingTheSecondTime(t *testing.T) {
	// The phone and watch queue items while offline and may resend one whose reply was lost.
	e := newEnv(t)
	sam, kim := e.signIn("sam"), e.signIn("kim")
	tok := sam.mintToken("Watch")
	id := "1111aaaa-2222-4333-8444-5555bbbbcccc"
	body := map[string]any{"title": "Buy milk", "newList": "Inbox", "id": id}
	r1 := e.bearer(tok, "POST", "/api/capture", body)
	r2 := e.bearer(tok, "POST", "/api/capture", body)
	var c1, c2 captured
	r1.json(t, &c1)
	r2.json(t, &c2)
	if r1.code != 201 || r2.code != 200 || c1.TaskID != id || c2.TaskID != id || !c2.Duplicate || c2.ListID != c1.ListID {
		t.Fatalf("first %d %+v, second %d %+v", r1.code, c1, r2.code, c2)
	}
	if got := sam.titlesInOrder(c1.ListID); len(got) != 1 {
		t.Fatalf("%d tasks after a retry, want 1", len(got))
	}
	var lists struct{ Lists []store.CaptureTarget }
	e.bearer(tok, "GET", "/api/capture/targets", nil).json(t, &lists)
	if len(lists.Lists) != 1 {
		t.Fatalf("a retry made %d lists", len(lists.Lists))
	}
	// Someone else cannot probe or take over an id that is already a task of yours.
	kt := kim.mintToken("k")
	if r := e.bearer(kt, "POST", "/api/capture", map[string]any{"title": "x", "newList": "Mine", "id": id}); r.code != 400 {
		t.Fatalf("another person reusing the id: %d", r.code)
	}
	for _, bad := range []string{"not-a-uuid", "1111aaaa-2222-4333-8444-5555bbbbcccG", strings.ToUpper(id)} {
		if r := e.bearer(tok, "POST", "/api/capture", map[string]any{"title": "x", "newList": "Inbox", "id": bad}); r.code != 400 {
			t.Errorf("id %q accepted: %d", bad, r.code)
		}
	}
}

// A saved link can be filed in one of the list's categories (the extension and the share sheet offer them, defaulting to
// Look at later). A category that is gone, or belongs to another list, never stops the link being saved.
func TestSavingALinkCanFileItInACategory(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Chrome")
	inbox, other := sam.newList("Inbox"), sam.newList("Other")
	later, review, gone, foreign := newID(), newID(), newID(), newID()
	for _, c := range []struct{ id, list, name, pos string }{{review, inbox, "To review", "V"}, {later, inbox, "Look at later", "W"}, {gone, inbox, "Old", "X"}, {foreign, other, "Elsewhere", "V"}} {
		if res := sam.push(sam.change("category", c.id, "list_id", c.list, "name", c.name, "color", "teal", "position", c.pos)); !res[0].OK {
			t.Fatalf("category %s: %s", c.name, res[0].Error)
		}
	}
	sam.push(sam.change("category", gone, "deleted", true))

	// the targets list each list's live categories in their order
	var targets struct {
		Lists []struct {
			ID         string
			Categories []struct{ ID, Name string }
		}
	}
	e.bearer(tok, "GET", "/api/capture/targets", nil).json(t, &targets)
	var names []string
	for _, l := range targets.Lists {
		if l.ID == inbox {
			for _, c := range l.Categories {
				names = append(names, c.Name)
			}
		}
	}
	if strings.Join(names, ",") != "To review,Look at later" {
		t.Fatalf("Inbox categories = %v, want To review then Look at later (the deleted one is not offered)", names)
	}

	save := func(url string, cat string) captured2 {
		t.Helper()
		r := e.bearer(tok, "POST", "/api/capture", map[string]any{"url": url, "listId": inbox, "categoryId": cat})
		if r.code != 201 {
			t.Fatalf("capture %s: %d %s", url, r.code, r.body)
		}
		var c captured2
		r.json(t, &c)
		return c
	}
	categoryOf := func(task string) string {
		for _, en := range sam.pull(nil).Entities {
			if en.ID == task {
				var c any
				_ = jsonUnmarshal(en.Fields["category_id"].Value, &c)
				s, _ := c.(string)
				return s
			}
		}
		return "?"
	}
	c := save("https://example.com/a", later)
	if c.Category != "Look at later" || categoryOf(c.TaskID) != later {
		t.Errorf("filed in %q / %q, want Look at later", c.Category, categoryOf(c.TaskID))
	}
	for name, cat := range map[string]string{"a deleted category": gone, "another list's category": foreign, "nonsense": "not-an-id", "none": ""} {
		c := save("https://example.com/"+strings.ReplaceAll(name, " ", "-"), cat)
		if c.Category != "" || categoryOf(c.TaskID) != "" {
			t.Errorf("%s: saved with category %q / %q, want it saved with none", name, c.Category, categoryOf(c.TaskID))
		}
	}
}

type captured2 struct {
	captured
	Category string `json:"category"`
}
