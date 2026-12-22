package api

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"todone-web-api/internal/attach"
	"todone-web-api/internal/fracindex"
	"todone-web-api/internal/store"
)

// Layers 3, 4, 5 and 7 of the plan for /api/v1's data routes: who may do what by role, replies that match the written
// contract, the same behaviour as the app's own sync, and safe retries and paging.

// ---- the contract: every reply is checked against openapi/v1.json ----

type spec struct {
	Paths      map[string]map[string]json.RawMessage `json:"paths"`
	Components struct {
		Schemas map[string]json.RawMessage `json:"schemas"`
	} `json:"components"`
}

var (
	specOnce sync_Once
	theSpec  spec
)

type sync_Once struct{ done bool }

func loadSpec(t *testing.T) *spec {
	t.Helper()
	if !specOnce.done {
		if err := json.Unmarshal(openAPIV1, &theSpec); err != nil {
			t.Fatal(err)
		}
		specOnce.done = true
	}
	return &theSpec
}

// pathRegexp turns "/api/v1/tasks/{id}/reopen" into a regexp.
func pathRegexp(p string) *regexp.Regexp {
	parts := strings.Split(p, "/")
	for i, seg := range parts {
		if strings.HasPrefix(seg, "{") {
			parts[i] = "[^/]+"
		} else {
			parts[i] = regexp.QuoteMeta(seg)
		}
	}
	return regexp.MustCompile("^" + strings.Join(parts, "/") + "$")
}

// checkReply fails the test if a reply is not one the spec describes: an undocumented status, or a body that does
// not match its schema (a missing, extra or retyped field).
func checkReply(t *testing.T, method, path string, r resp) {
	t.Helper()
	sp := loadSpec(t)
	path = strings.SplitN(path, "?", 2)[0]
	var ops map[string]json.RawMessage
	tmplFound := ""
	// the most specific template wins ("/tasks/{id}/reopen" over nothing broader)
	for tmpl, o := range sp.Paths {
		if pathRegexp(tmpl).MatchString(path) && len(tmpl) > len(tmplFound) {
			ops, tmplFound = o, tmpl
		}
	}
	if ops == nil {
		t.Errorf("%s %s: not in the spec", method, path)
		return
	}
	raw, ok := ops[strings.ToLower(method)]
	if !ok {
		t.Errorf("%s %s: method not in the spec", method, tmplFound)
		return
	}
	var op struct {
		Responses map[string]struct {
			Ref     string `json:"$ref"`
			Content map[string]struct {
				Schema json.RawMessage `json:"schema"`
			} `json:"content"`
		} `json:"responses"`
	}
	if err := json.Unmarshal(raw, &op); err != nil {
		t.Fatal(err)
	}
	resp, ok := op.Responses[fmt.Sprint(r.code)]
	if !ok {
		t.Errorf("%s %s: status %d is not in the spec (%s)", method, tmplFound, r.code, r.body)
		return
	}
	if r.code >= 400 {
		assertEnvelope(t, method+" "+tmplFound, r, "")
		return
	}
	c, hasSchema := resp.Content["application/json"]
	if !hasSchema || len(r.body) == 0 {
		return
	}
	var v any
	if err := json.Unmarshal(r.body, &v); err != nil {
		t.Errorf("%s %s: reply is not JSON: %v", method, tmplFound, err)
		return
	}
	if msg := sp.validate(c.Schema, v, "$"); msg != "" {
		t.Errorf("%s %s %d does not match the spec: %s\n%s", method, tmplFound, r.code, msg, r.body)
	}
}

// validate checks a decoded JSON value against the part of OpenAPI the spec uses: $ref, type, nullable, enum, required,
// properties, additionalProperties false, items.
func (sp *spec) validate(schema json.RawMessage, v any, at string) string {
	var s struct {
		Ref        string                     `json:"$ref"`
		Type       string                     `json:"type"`
		Nullable   bool                       `json:"nullable"`
		Enum       []any                      `json:"enum"`
		Required   []string                   `json:"required"`
		Properties map[string]json.RawMessage `json:"properties"`
		Additional *bool                      `json:"additionalProperties"`
		Items      json.RawMessage            `json:"items"`
	}
	if err := json.Unmarshal(schema, &s); err != nil {
		return at + ": bad schema"
	}
	if s.Ref != "" {
		name := strings.TrimPrefix(s.Ref, "#/components/schemas/")
		inner, ok := sp.Components.Schemas[name]
		if !ok {
			return at + ": unknown schema " + name
		}
		return sp.validate(inner, v, at)
	}
	if v == nil {
		if s.Nullable {
			return ""
		}
		return at + ": null where " + s.Type + " is expected"
	}
	switch s.Type {
	case "string":
		if _, ok := v.(string); !ok {
			return fmt.Sprintf("%s: %v is not a string", at, v)
		}
	case "boolean":
		if _, ok := v.(bool); !ok {
			return fmt.Sprintf("%s: %v is not a boolean", at, v)
		}
	case "integer":
		f, ok := v.(float64)
		if !ok || f != float64(int64(f)) {
			return fmt.Sprintf("%s: %v is not an integer", at, v)
		}
	case "array":
		a, ok := v.([]any)
		if !ok {
			return fmt.Sprintf("%s: %v is not an array", at, v)
		}
		for i, x := range a {
			if m := sp.validate(s.Items, x, fmt.Sprintf("%s[%d]", at, i)); m != "" {
				return m
			}
		}
	case "object":
		o, ok := v.(map[string]any)
		if !ok {
			return fmt.Sprintf("%s: %v is not an object", at, v)
		}
		for _, req := range s.Required {
			if _, has := o[req]; !has {
				return at + ": missing " + req
			}
		}
		for k, x := range o {
			p, known := s.Properties[k]
			if !known {
				if s.Additional != nil && !*s.Additional {
					return at + ": extra field " + k
				}
				continue
			}
			if m := sp.validate(p, x, at+"."+k); m != "" {
				return m
			}
		}
	}
	if len(s.Enum) > 0 {
		found := false
		for _, e := range s.Enum {
			found = found || e == v
		}
		if !found {
			return fmt.Sprintf("%s: %v is not one of %v", at, v, s.Enum)
		}
	}
	return ""
}

// api is a person with a key, whose every reply is checked against the spec.
type api struct {
	t   *testing.T
	e   *env
	key string
}

func (e *env) apiAs(p *person, scope string) *api {
	return &api{t: e.t, e: e, key: p.mintKey("test "+scope, scope).Token}
}

func (a *api) do(method, path string, body any, hdr ...string) resp {
	a.t.Helper()
	r := a.e.raw("", method, path, body, append([]string{"Authorization", "Bearer " + a.key}, hdr...)...)
	checkReply(a.t, method, path, r)
	return r
}

func (a *api) mustJSON(method, path string, body any, want int, v any, hdr ...string) {
	a.t.Helper()
	r := a.do(method, path, body, hdr...)
	if r.code != want {
		a.t.Fatalf("%s %s: %d, want %d: %s", method, path, r.code, want, r.body)
	}
	if v != nil {
		r.json(a.t, v)
	}
}

func (a *api) newList(name string) store.RList {
	a.t.Helper()
	var l store.RList
	a.mustJSON("POST", "/api/v1/lists", map[string]any{"name": name}, 201, &l)
	return l
}

func (a *api) newTask(listID string, body map[string]any, hdr ...string) store.RTask {
	a.t.Helper()
	var tk store.RTask
	a.mustJSON("POST", "/api/v1/lists/"+listID+"/tasks", body, 201, &tk, hdr...)
	return tk
}

type taskPage struct {
	Tasks []store.RTask `json:"tasks"`
	Next  *string       `json:"next"`
}

func deref(s *string) string {
	if s == nil {
		return "<none>"
	}
	return *s
}

func titles(ts []store.RTask) []string {
	out := []string{}
	for _, t := range ts {
		out = append(out, t.Title)
	}
	return out
}

func TestV1ListsAndTasksRoundTrip(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	a := e.apiAs(sam, "write")

	l := a.newList("Groceries")
	if l.Name != "Groceries" || l.Role != "owner" || l.Shared {
		t.Fatalf("list: %+v", l)
	}
	a.mustJSON("PATCH", "/api/v1/lists/"+l.ID, map[string]any{"name": "Shopping", "color": "green"}, 200, &l)
	if l.Name != "Shopping" || l.Color != "green" {
		t.Fatalf("patched list: %+v", l)
	}

	milk := a.newTask(l.ID, map[string]any{"title": "Milk", "notes": "2 litres", "due": "2026-12-31", "important": true})
	eggs := a.newTask(l.ID, map[string]any{"title": "Eggs"})
	top := a.newTask(l.ID, map[string]any{"title": "First", "position": "top"})
	var sub store.RTask
	a.mustJSON("POST", "/api/v1/tasks/"+milk.ID+"/subtasks", map[string]any{"title": "Oat"}, 201, &sub)
	if sub.ParentID == nil || *sub.ParentID != milk.ID {
		t.Fatalf("subtask: %+v", sub)
	}
	if milk.Notes != "2 litres" || milk.Due == nil || *milk.Due != "2026-12-31" || !milk.Important || milk.Completed {
		t.Fatalf("task: %+v", milk)
	}

	var page taskPage
	a.mustJSON("GET", "/api/v1/lists/"+l.ID+"/tasks", nil, 200, &page)
	all := titles(page.Tasks)
	sort.Strings(all)
	if got := strings.Join(all, ","); got != "Eggs,First,Milk,Oat" {
		t.Fatalf("tasks and subtasks: %s", got)
	}
	a.mustJSON("GET", "/api/v1/lists/"+l.ID+"/tasks?parent=top", nil, 200, &page)
	if got := strings.Join(titles(page.Tasks), ","); got != "First,Milk,Eggs" {
		t.Fatalf("top level: %s", got)
	}
	a.mustJSON("GET", "/api/v1/tasks/"+milk.ID+"/subtasks", nil, 200, &page)
	if len(page.Tasks) != 1 || page.Tasks[0].Title != "Oat" {
		t.Fatalf("subtasks: %v", titles(page.Tasks))
	}

	var got store.RTask
	a.mustJSON("PATCH", "/api/v1/tasks/"+eggs.ID, map[string]any{"title": "Free-range eggs", "due": nil}, 200, &got)
	if got.Title != "Free-range eggs" || got.Due != nil || got.Notes != "" {
		t.Fatalf("patch left other fields alone? %+v", got)
	}
	a.mustJSON("POST", "/api/v1/tasks/"+eggs.ID+"/complete", nil, 200, &got)
	if !got.Completed {
		t.Fatal("not completed")
	}
	a.mustJSON("GET", "/api/v1/lists/"+l.ID+"/tasks?done=false&q=MILK", nil, 200, &page)
	if len(page.Tasks) != 1 || page.Tasks[0].ID != milk.ID {
		t.Fatalf("filters: %v", titles(page.Tasks))
	}
	a.mustJSON("GET", "/api/v1/lists/"+l.ID+"/tasks?done=true", nil, 200, &page)
	if len(page.Tasks) != 1 || page.Tasks[0].ID != eggs.ID {
		t.Fatalf("done filter: %v", titles(page.Tasks))
	}
	a.mustJSON("GET", "/api/v1/lists/"+l.ID+"/tasks?due_before=2027-01-01", nil, 200, &page)
	if len(page.Tasks) != 1 || page.Tasks[0].ID != milk.ID {
		t.Fatalf("due_before: %v", titles(page.Tasks))
	}
	a.mustJSON("POST", "/api/v1/tasks/"+eggs.ID+"/reopen", nil, 200, &got)
	if got.Completed {
		t.Fatal("still completed")
	}

	// the app sees exactly what the API made
	var in struct{ titles []string }
	for _, ent := range sam.pull(nil).Entities {
		if ent.Type == "task" && ent.ListID == l.ID {
			var title string
			_ = json.Unmarshal(ent.Fields["title"].Value, &title)
			in.titles = append(in.titles, title)
		}
	}
	sort.Strings(in.titles)
	if strings.Join(in.titles, ",") != "First,Free-range eggs,Milk,Oat" {
		t.Fatalf("the app's pull: %v", in.titles)
	}

	// delete
	if r := a.do("DELETE", "/api/v1/tasks/"+top.ID, nil); r.code != 204 {
		t.Fatalf("delete: %d", r.code)
	}
	if r := a.do("GET", "/api/v1/tasks/"+top.ID, nil); r.code != 404 {
		t.Fatalf("a deleted task is still there: %d", r.code)
	}
	a.mustJSON("GET", "/api/v1/lists/"+l.ID+"/tasks", nil, 200, &page)
	for _, tk := range page.Tasks {
		if tk.ID == top.ID {
			t.Fatal("a deleted task is still listed")
		}
	}
	if r := a.do("DELETE", "/api/v1/lists/"+l.ID, nil); r.code != 204 {
		t.Fatalf("delete list: %d", r.code)
	}
	var ls struct{ Lists []store.RList }
	a.mustJSON("GET", "/api/v1/lists", nil, 200, &ls)
	if len(ls.Lists) != 0 {
		t.Fatalf("a deleted list is still listed: %+v", ls.Lists)
	}
	if r := a.do("GET", "/api/v1/lists/"+l.ID, nil); r.code != 404 {
		t.Fatalf("a deleted list is still there: %d", r.code)
	}
}

func TestV1CompletingARepeatingTaskMovesItOn(t *testing.T) {
	e := newEnv(t)
	a := e.apiAs(e.signIn("sam"), "write")
	l := a.newList("Chores")
	tk := a.newTask(l.ID, map[string]any{"title": "Bins", "due": "2999-12-01", "repeat": "weekly", "repeatEvery": 1})
	var got store.RTask
	a.mustJSON("PATCH", "/api/v1/tasks/"+tk.ID, map[string]any{"completed": true}, 200, &got)
	if got.Completed || got.Due == nil || *got.Due != "2999-12-08" {
		t.Fatalf("a repeating task should move on a week and stay open, as in the app: completed=%v due=%v", got.Completed, deref(got.Due))
	}
}

// Layer 3: the API grants no more than the app does, for each role.
func TestV1RolesMatchTheApp(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	owner := e.apiAs(sam, "write")
	l := owner.newList("Shared")
	task := owner.newTask(l.ID, map[string]any{"title": "Existing"})
	sub := owner.newTask(l.ID, map[string]any{"title": "Another"})
	_ = sub

	type outcome struct{ read, create, rename, due, complete, remove, listEdit, listDelete int }
	want := map[string]outcome{
		"owner":    {200, 201, 200, 200, 200, 204, 200, 204},
		"editor":   {200, 201, 200, 200, 200, 204, 403, 403},
		"helper":   {200, 403, 403, 200, 200, 403, 403, 403},
		"viewer":   {200, 403, 403, 403, 403, 403, 403, 403},
		"stranger": {404, 404, 404, 404, 404, 404, 404, 404},
	}
	for role, w := range want {
		role, w := role, w
		t.Run(role, func(t *testing.T) {
			var a *api
			if role == "owner" {
				a = owner
			} else {
				p := e.signIn("p" + role)
				if role != "stranger" {
					if r := sam.do("PUT", "/api/lists/"+l.ID+"/members/p"+role, map[string]any{"role": role}); r.code != 204 {
						t.Fatalf("share: %d %s", r.code, r.body)
					}
				}
				a = e.apiAs(p, "write")
			}
			// a fresh task per role, so deleting does not affect the next
			mine := owner.newTask(l.ID, map[string]any{"title": "For " + role})
			got := outcome{
				read:       a.do("GET", "/api/v1/tasks/"+task.ID, nil).code,
				create:     a.do("POST", "/api/v1/lists/"+l.ID+"/tasks", map[string]any{"title": "New from " + role}).code,
				rename:     a.do("PATCH", "/api/v1/tasks/"+mine.ID, map[string]any{"title": "Renamed by " + role}).code,
				due:        a.do("PATCH", "/api/v1/tasks/"+mine.ID, map[string]any{"due": "2026-12-25"}).code,
				complete:   a.do("POST", "/api/v1/tasks/"+mine.ID+"/complete", nil).code,
				remove:     a.do("DELETE", "/api/v1/tasks/"+mine.ID, nil).code,
				listEdit:   a.do("PATCH", "/api/v1/lists/"+l.ID, map[string]any{"color": "blue"}).code,
				listDelete: 0,
			}
			if role != "owner" { // deleting the list is last, and only the owner's attempt is real
				got.listDelete = a.do("DELETE", "/api/v1/lists/"+l.ID, nil).code
			} else {
				got.listDelete = 204
			}
			if got != w {
				t.Errorf("%s: got %+v, want %+v", role, got, w)
			}
		})
	}
}

// Layer 5: a change made through the API is the same as the same change made in the app.
func TestV1WritesAreTheAppsOwnWrites(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	a := e.apiAs(sam, "write")
	l := a.newList("Parity")
	viaAPI := a.newTask(l.ID, map[string]any{"title": "Same", "due": "2026-12-24", "notes": "n"})
	appID := newID()
	appPos, _ := fracindex.Between("", "")
	res := sam.push(sam.change("task", appID, "list_id", l.ID, "parent_id", nil, "title", "Same", "due_date", "2026-12-24", "description", "n", "position", appPos))
	if !res[0].OK {
		t.Fatalf("app create: %s", res[0].Error)
	}
	fieldsOf := func(id string) map[string]string {
		out := map[string]string{}
		for _, ent := range sam.pull(nil).Entities {
			if ent.ID == id {
				for k, v := range ent.Fields {
					if k != "position" {
						out[k] = string(v.Value)
					}
				}
			}
		}
		return out
	}
	if a, b := fieldsOf(viaAPI.ID), fieldsOf(appID); fmt.Sprint(a) != fmt.Sprint(b) {
		t.Fatalf("stored fields differ:\n api: %v\n app: %v", a, b)
	}
	// the history of a change is the same too
	a.mustJSON("PATCH", "/api/v1/tasks/"+viaAPI.ID, map[string]any{"title": "Renamed"}, 200, nil)
	sam.push(sam.change("task", appID, "title", "Renamed"))
	histFields := func(id string) []string {
		var h struct {
			Entries []struct {
				Field string `json:"field"`
			} `json:"entries"`
		}
		sam.do("GET", "/api/tasks/"+id+"/history", nil).json(t, &h)
		out := []string{}
		for _, en := range h.Entries {
			out = append(out, en.Field)
		}
		sort.Strings(out)
		return out
	}
	if a, b := histFields(viaAPI.ID), histFields(appID); fmt.Sprint(a) != fmt.Sprint(b) {
		t.Fatalf("history differs:\n api: %v\n app: %v", a, b)
	}
	// and the history route of the API says the same as the app's
	var viaV1, viaApp json.RawMessage
	a.mustJSON("GET", "/api/v1/tasks/"+viaAPI.ID+"/history", nil, 200, &viaV1)
	sam.do("GET", "/api/tasks/"+viaAPI.ID+"/history", nil).json(t, &viaApp)
	if string(viaV1) != string(viaApp) {
		t.Fatal("the API's history is not the app's")
	}
}

// Layer 7: retries and paging.
func TestV1RetriesAreSafe(t *testing.T) {
	e := newEnv(t)
	a := e.apiAs(e.signIn("sam"), "write")
	l := a.newList("Retries")

	first := a.do("POST", "/api/v1/lists/"+l.ID+"/tasks", map[string]any{"title": "Once"}, "Idempotency-Key", "abc-1")
	again := a.do("POST", "/api/v1/lists/"+l.ID+"/tasks", map[string]any{"title": "Once"}, "Idempotency-Key", "abc-1")
	if first.code != 201 || again.code != 200 || again.h.Get("Idempotent-Replay") != "true" {
		t.Fatalf("first %d, again %d replay=%q", first.code, again.code, again.h.Get("Idempotent-Replay"))
	}
	var t1, t2 store.RTask
	first.json(t, &t1)
	again.json(t, &t2)
	if t1.ID != t2.ID {
		t.Fatal("a retry made a second task")
	}
	other := a.do("POST", "/api/v1/lists/"+l.ID+"/tasks", map[string]any{"title": "Once"}, "Idempotency-Key", "abc-2")
	if other.code != 201 {
		t.Fatalf("a different key: %d", other.code)
	}
	var page taskPage
	a.mustJSON("GET", "/api/v1/lists/"+l.ID+"/tasks", nil, 200, &page)
	if len(page.Tasks) != 2 {
		t.Fatalf("%d tasks, want 2", len(page.Tasks))
	}

	// an id the caller chose
	id := newID()
	if r := a.do("POST", "/api/v1/lists/"+l.ID+"/tasks", map[string]any{"id": id, "title": "Mine"}); r.code != 201 {
		t.Fatalf("own id: %d", r.code)
	}
	if r := a.do("POST", "/api/v1/lists/"+l.ID+"/tasks", map[string]any{"id": id, "title": "Mine"}); r.code != 200 {
		t.Fatalf("own id again: %d", r.code)
	}
	// ...but not one that is another list's
	l2 := a.newList("Other")
	if r := a.do("POST", "/api/v1/lists/"+l2.ID+"/tasks", map[string]any{"id": id, "title": "Hijack"}); r.code != 400 {
		t.Fatalf("an id from another list: %d", r.code)
	}
	if r := a.do("POST", "/api/v1/lists/"+l.ID+"/tasks", map[string]any{"title": "x"}, "Idempotency-Key", strings.Repeat("k", 101)); r.code != 400 {
		t.Fatalf("a huge key: %d", r.code)
	}
	// lists too
	k := []string{"Idempotency-Key", "list-1"}
	r1 := a.do("POST", "/api/v1/lists", map[string]any{"name": "Once"}, k...)
	r2 := a.do("POST", "/api/v1/lists", map[string]any{"name": "Once"}, k...)
	if r1.code != 201 || r2.code != 200 {
		t.Fatalf("list retry: %d, %d", r1.code, r2.code)
	}
}

func TestV1PagingNeverSkipsOrRepeats(t *testing.T) {
	e := newEnv(t)
	a := e.apiAs(e.signIn("sam"), "write")
	l := a.newList("Paging")
	want := map[string]bool{}
	for i := 0; i < 12; i++ {
		tk := a.newTask(l.ID, map[string]any{"title": fmt.Sprintf("t%02d", i)})
		want[tk.ID] = true
	}
	seen := map[string]int{}
	cursor := ""
	pages := 0
	for {
		var page taskPage
		a.mustJSON("GET", "/api/v1/lists/"+l.ID+"/tasks?limit=5&cursor="+cursor, nil, 200, &page)
		pages++
		for _, tk := range page.Tasks {
			seen[tk.ID]++
		}
		if pages == 1 { // while the walk is under way: one task is added at the top, one removed from the first page
			a.newTask(l.ID, map[string]any{"title": "late", "position": "top"})
			a.do("DELETE", "/api/v1/tasks/"+page.Tasks[0].ID, nil)
			delete(want, page.Tasks[0].ID)
			want[page.Tasks[0].ID] = true // it was seen once already; that is allowed
		}
		if page.Next == nil {
			break
		}
		cursor = *page.Next
		if pages > 10 {
			t.Fatal("never ends")
		}
	}
	for id := range want {
		if seen[id] != 1 {
			t.Errorf("task %s seen %d times, want once", id, seen[id])
		}
	}
	if pages != 3 {
		t.Errorf("%d pages for 12 tasks of 5, want 3", pages)
	}
}

func TestV1IfMatchStopsALostUpdate(t *testing.T) {
	e := newEnv(t)
	a := e.apiAs(e.signIn("sam"), "write")
	l := a.newList("Etags")
	tk := a.newTask(l.ID, map[string]any{"title": "One"})
	if tk.ETag == "" {
		t.Fatal("no etag")
	}
	r := a.do("GET", "/api/v1/tasks/"+tk.ID, nil)
	if r.h.Get("ETag") != tk.ETag {
		t.Fatalf("ETag header %q, body %q", r.h.Get("ETag"), tk.ETag)
	}
	var after store.RTask
	a.mustJSON("PATCH", "/api/v1/tasks/"+tk.ID, map[string]any{"title": "Two"}, 200, &after, "If-Match", tk.ETag)
	if after.ETag == tk.ETag {
		t.Fatal("the etag did not change with the task")
	}
	stale := a.do("PATCH", "/api/v1/tasks/"+tk.ID, map[string]any{"title": "Three"}, "If-Match", tk.ETag)
	if stale.code != 412 {
		t.Fatalf("a stale If-Match: %d", stale.code)
	}
	assertEnvelope(t, "stale", stale, "precondition_failed")
	var cur store.RTask
	a.mustJSON("GET", "/api/v1/tasks/"+tk.ID, nil, 200, &cur)
	if cur.Title != "Two" {
		t.Fatalf("a refused update changed the task: %q", cur.Title)
	}
	if r := a.do("PATCH", "/api/v1/tasks/"+tk.ID, map[string]any{"title": "Four"}); r.code != 200 {
		t.Fatalf("no If-Match is last write wins: %d", r.code)
	}
}

// Layer 8: bad input gets a plain refusal.
func TestV1RefusesBadInput(t *testing.T) {
	e := newEnv(t)
	a := e.apiAs(e.signIn("sam"), "write")
	l := a.newList("Bad")
	tk := a.newTask(l.ID, map[string]any{"title": "ok"})
	tasks := "/api/v1/lists/" + l.ID + "/tasks"
	cases := []struct {
		name, method, path string
		body               any
	}{
		{"no title", "POST", tasks, map[string]any{"notes": "x"}},
		{"empty title", "POST", tasks, map[string]any{"title": ""}},
		{"huge title", "POST", tasks, map[string]any{"title": strings.Repeat("x", 501)}},
		{"NUL in title", "POST", tasks, map[string]any{"title": "a\x00b"}},
		{"bad date", "POST", tasks, map[string]any{"title": "x", "due": "tomorrow"}},
		{"unknown field", "POST", tasks, map[string]any{"title": "x", "colour": "red"}},
		{"field that cannot be set", "PATCH", "/api/v1/tasks/" + tk.ID, map[string]any{"listId": newID()}},
		{"parent cannot be changed", "PATCH", "/api/v1/tasks/" + tk.ID, map[string]any{"parentId": newID()}},
		{"bad position", "POST", tasks, map[string]any{"title": "x", "position": "middle"}},
		{"bad id", "POST", tasks, map[string]any{"id": "nope", "title": "x"}},
		{"bad repeat", "PATCH", "/api/v1/tasks/" + tk.ID, map[string]any{"repeat": "hourly"}},
		{"bad colour", "PATCH", "/api/v1/lists/" + l.ID, map[string]any{"color": "plaid"}},
		{"empty list name", "POST", "/api/v1/lists", map[string]any{"name": " "}},
		{"limit 0", "GET", tasks + "?limit=0", nil},
		{"limit 201", "GET", tasks + "?limit=201", nil},
		{"done maybe", "GET", tasks + "?done=maybe", nil},
		{"bad due_before", "GET", tasks + "?due_before=soon", nil},
		{"bad cursor", "GET", tasks + "?cursor=!!!", nil},
		{"bad changes cursor", "GET", "/api/v1/changes?cursor=!!!", nil},
		{"reminder with no time", "POST", "/api/v1/tasks/" + tk.ID + "/reminders", map[string]any{"repeat": "daily"}},
		{"reminder in a bad shape", "POST", "/api/v1/tasks/" + tk.ID + "/reminders", map[string]any{"remindAt": "later"}},
	}
	for _, c := range cases {
		r := a.do(c.method, c.path, c.body)
		if r.code != 400 {
			t.Errorf("%s: %d, want 400 (%s)", c.name, r.code, r.body)
		}
	}
	// nothing was made by the refused ones
	var page taskPage
	a.mustJSON("GET", tasks, nil, 200, &page)
	if len(page.Tasks) != 1 {
		t.Errorf("%d tasks after refusals, want 1: %v", len(page.Tasks), titles(page.Tasks))
	}
	// ids that are not ids, and things that are not there
	for _, p := range []string{"/api/v1/tasks/not-an-id", "/api/v1/lists/not-an-id", "/api/v1/tasks/" + newID(), "/api/v1/lists/" + newID() + "/tasks"} {
		if r := a.do("GET", p, nil); r.code != 404 && r.code != 400 {
			t.Errorf("GET %s: %d", p, r.code)
		}
	}
	// non-JSON and trailing junk
	if r := a.do("POST", tasks, `{"title":"x"} {"title":"y"}`); r.code != 400 {
		t.Errorf("trailing data: %d", r.code)
	}
}

func TestV1AssigneeMeAndOthers(t *testing.T) {
	e := newEnv(t)
	sam, kim := e.signIn("sam"), e.signIn("kim")
	a := e.apiAs(sam, "write")
	l := a.newList("Mine and hers")
	if r := sam.do("PUT", "/api/lists/"+l.ID+"/members/kim", map[string]any{"role": "editor"}); r.code != 204 {
		t.Fatal("share")
	}
	tk := a.newTask(l.ID, map[string]any{"title": "Mine", "assignee": "me"})
	if tk.Assignee == nil || *tk.Assignee != sam.user.ID {
		t.Fatalf("me: %v", tk.Assignee)
	}
	var got store.RTask
	a.mustJSON("PATCH", "/api/v1/tasks/"+tk.ID, map[string]any{"assignee": kim.user.ID}, 200, &got)
	if got.Assignee == nil || *got.Assignee != kim.user.ID {
		t.Fatalf("assigned: %v", got.Assignee)
	}
	var page taskPage
	a.mustJSON("GET", "/api/v1/lists/"+l.ID+"/tasks?assignee="+kim.user.ID, nil, 200, &page)
	if len(page.Tasks) != 1 {
		t.Fatalf("assignee filter: %d", len(page.Tasks))
	}
	ka := e.apiAs(kim, "read")
	ka.mustJSON("GET", "/api/v1/lists/"+l.ID+"/tasks?assignee=me", nil, 200, &page)
	if len(page.Tasks) != 1 {
		t.Fatalf("assignee=me: %d", len(page.Tasks))
	}
}

func TestV1RemindersArePrivate(t *testing.T) {
	e := newEnv(t)
	sam, kim := e.signIn("sam"), e.signIn("kim")
	a, ka := e.apiAs(sam, "write"), e.apiAs(kim, "write")
	l := a.newList("Shared")
	sam.do("PUT", "/api/lists/"+l.ID+"/members/kim", map[string]any{"role": "editor"})
	tk := a.newTask(l.ID, map[string]any{"title": "Call"})
	var rem store.RReminder
	a.mustJSON("POST", "/api/v1/tasks/"+tk.ID+"/reminders", map[string]any{"remindAt": "2026-12-30T09:00:00Z", "repeat": "daily"}, 201, &rem)
	if rem.TaskID != tk.ID || rem.RemindAt == nil || rem.Repeat != "daily" {
		t.Fatalf("reminder: %+v", rem)
	}
	var list struct{ Reminders []store.RReminder }
	a.mustJSON("GET", "/api/v1/tasks/"+tk.ID+"/reminders", nil, 200, &list)
	if len(list.Reminders) != 1 {
		t.Fatalf("mine: %d", len(list.Reminders))
	}
	ka.mustJSON("GET", "/api/v1/tasks/"+tk.ID+"/reminders", nil, 200, &list)
	if len(list.Reminders) != 0 {
		t.Fatalf("kim sees sam's reminders: %d", len(list.Reminders))
	}
	if r := ka.do("DELETE", "/api/v1/reminders/"+rem.ID, nil); r.code != 404 {
		t.Fatalf("kim deleted sam's reminder: %d", r.code)
	}
	if r := a.do("DELETE", "/api/v1/reminders/"+rem.ID, nil); r.code != 204 {
		t.Fatalf("delete: %d", r.code)
	}
	a.mustJSON("GET", "/api/v1/tasks/"+tk.ID+"/reminders", nil, 200, &list)
	if len(list.Reminders) != 0 {
		t.Fatalf("after delete: %d", len(list.Reminders))
	}
}

func TestV1ChangesFollowTheData(t *testing.T) {
	e := newEnv(t)
	sam, kim := e.signIn("sam"), e.signIn("kim")
	a := e.apiAs(sam, "write")
	l := a.newList("Watched")
	one := a.newTask(l.ID, map[string]any{"title": "One"})

	var c store.Changes
	a.mustJSON("GET", "/api/v1/changes", nil, 200, &c)
	if len(c.Tasks) != 1 || len(c.Lists) != 1 || c.Cursor == "" {
		t.Fatalf("everything: %d tasks, %d lists, cursor %q", len(c.Tasks), len(c.Lists), c.Cursor)
	}
	cursor := c.Cursor
	a.mustJSON("GET", "/api/v1/changes?cursor="+cursor, nil, 200, &c)
	if len(c.Tasks) != 0 || len(c.Lists) != 0 {
		t.Fatalf("nothing happened: %d, %d", len(c.Tasks), len(c.Lists))
	}
	a.mustJSON("PATCH", "/api/v1/tasks/"+one.ID, map[string]any{"title": "Uno"}, 200, nil)
	a.mustJSON("GET", "/api/v1/changes?cursor="+cursor, nil, 200, &c)
	if len(c.Tasks) != 1 || c.Tasks[0].Title != "Uno" {
		t.Fatalf("a change: %+v", c.Tasks)
	}
	cursor = c.Cursor
	a.do("DELETE", "/api/v1/tasks/"+one.ID, nil)
	a.mustJSON("GET", "/api/v1/changes?cursor="+cursor, nil, 200, &c)
	if len(c.Tasks) != 1 || !c.Tasks[0].Deleted {
		t.Fatalf("a deletion must be reported: %+v", c.Tasks)
	}
	cursor = c.Cursor
	// a list shared with someone and then unshared is reported as removed for them
	sam.do("PUT", "/api/lists/"+l.ID+"/members/kim", map[string]any{"role": "viewer"})
	ka := e.apiAs(kim, "read")
	ka.mustJSON("GET", "/api/v1/changes", nil, 200, &c)
	kimCursor := c.Cursor
	sam.do("DELETE", "/api/lists/"+l.ID+"/members/"+kim.user.ID, nil)
	ka.mustJSON("GET", "/api/v1/changes?cursor="+kimCursor, nil, 200, &c)
	if len(c.Removed) != 1 || c.Removed[0] != l.ID {
		t.Fatalf("removed: %v", c.Removed)
	}
	_ = cursor
}

func TestV1RateLimitIsPerKeyAndLeavesTheAppAlone(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	e.srv.keyReads = newLimiter(3, 0.001)
	a := e.apiAs(sam, "read")
	b := e.apiAs(sam, "read")
	for i := 0; i < 3; i++ {
		if r := a.do("GET", "/api/v1/me", nil); r.code != 200 {
			t.Fatalf("request %d: %d", i, r.code)
		}
	}
	r := a.do("GET", "/api/v1/me", nil)
	if r.code != 429 {
		t.Fatalf("the fourth: %d", r.code)
	}
	assertEnvelope(t, "limited", r, "rate_limited")
	if r.h.Get("Retry-After") == "" {
		t.Error("no Retry-After")
	}
	if r := b.do("GET", "/api/v1/me", nil); r.code != 200 {
		t.Errorf("another key was slowed: %d", r.code)
	}
	if r := sam.do("GET", "/api/v1/me", nil); r.code != 200 {
		t.Errorf("the person's own session was slowed: %d", r.code)
	}
	if r := sam.do("GET", "/api/me", nil); r.code != 200 {
		t.Errorf("the app was slowed: %d", r.code)
	}
	// writes have their own allowance
	e.srv.keyWrites = newLimiter(1, 0.001)
	w := e.apiAs(sam, "write")
	w.newList("one")
	if r := w.do("POST", "/api/v1/lists", map[string]any{"name": "two"}); r.code != 429 {
		t.Errorf("the second write: %d", r.code)
	}
}

func TestV1AKeyOnlyEverSeesItsOwnersData(t *testing.T) {
	e := newEnv(t)
	sam, kim := e.signIn("sam"), e.signIn("kim")
	sa, ka := e.apiAs(sam, "write"), e.apiAs(kim, "write")
	l := sa.newList("Private")
	tk := sa.newTask(l.ID, map[string]any{"title": "Secret"})
	var ls struct{ Lists []store.RList }
	ka.mustJSON("GET", "/api/v1/lists", nil, 200, &ls)
	if len(ls.Lists) != 0 {
		t.Fatalf("kim sees %d of sam's lists", len(ls.Lists))
	}
	for _, p := range []string{"/api/v1/lists/" + l.ID, "/api/v1/lists/" + l.ID + "/tasks", "/api/v1/lists/" + l.ID + "/categories", "/api/v1/tasks/" + tk.ID, "/api/v1/tasks/" + tk.ID + "/history", "/api/v1/tasks/" + tk.ID + "/reminders", "/api/v1/tasks/" + tk.ID + "/subtasks"} {
		if r := ka.do("GET", p, nil); r.code != 404 && r.code != 403 {
			t.Errorf("GET %s as a stranger: %d", p, r.code)
		}
	}
	var c store.Changes
	ka.mustJSON("GET", "/api/v1/changes", nil, 200, &c)
	if len(c.Tasks) != 0 || len(c.Lists) != 0 {
		t.Fatalf("changes leak: %d tasks %d lists", len(c.Tasks), len(c.Lists))
	}
}

// Layer 8: with the data tables unreachable, every data route answers a clean error in the one shape and leaks nothing.
func TestV1DatabaseFailuresAreCleanErrorsOnEveryDataRoute(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	a := e.apiAs(sam, "write")
	l := a.newList("Groceries")
	tk := a.newTask(l.ID, map[string]any{"title": "Milk"})
	var rem store.RReminder
	a.mustJSON("POST", "/api/v1/tasks/"+tk.ID+"/reminders", map[string]any{"remindAt": "2026-12-30T09:00:00Z"}, 201, &rem)
	var cat store.RCategory
	a.mustJSON("POST", "/api/v1/lists/"+l.ID+"/categories", map[string]any{"name": "Dairy"}, 201, &cat)

	blobs, err := attach.Open(filepath.Join(t.TempDir(), "files"))
	if err != nil {
		t.Fatal(err)
	}
	testStore.SetAttachments(store.AttachmentSettings{Blobs: blobs, MaxBytes: 1 << 20, MaxPerTask: 5})
	t.Cleanup(func() { testStore.SetAttachments(store.AttachmentSettings{}) })
	var att store.RAttachment
	a.mustJSON("POST", "/api/v1/tasks/"+tk.ID+"/attachments?name=a.txt", []byte("hello"), 201, &att)

	broken := []string{"entities", "lists", "list_members", "conflicts"}
	for _, tbl := range broken {
		if _, err := rawDB.Exec(`ALTER TABLE ` + tbl + ` RENAME TO ` + tbl + `_off`); err != nil {
			t.Fatalf("breaking %s: %v", tbl, err)
		}
	}
	t.Cleanup(func() {
		for _, tbl := range broken {
			rawDB.Exec(`ALTER TABLE IF EXISTS ` + tbl + `_off RENAME TO ` + tbl)
		}
	})
	routes := []struct {
		method, path string
		body         any
	}{
		{"GET", "/api/v1/lists", nil},
		{"POST", "/api/v1/lists", map[string]any{"name": "X"}},
		{"GET", "/api/v1/lists/" + l.ID, nil},
		{"PATCH", "/api/v1/lists/" + l.ID, map[string]any{"name": "Y"}},
		{"DELETE", "/api/v1/lists/" + l.ID, nil},
		{"GET", "/api/v1/lists/" + l.ID + "/tasks", nil},
		{"POST", "/api/v1/lists/" + l.ID + "/tasks", map[string]any{"title": "x"}},
		{"GET", "/api/v1/lists/" + l.ID + "/categories", nil},
		{"GET", "/api/v1/tasks/" + tk.ID, nil},
		{"PATCH", "/api/v1/tasks/" + tk.ID, map[string]any{"title": "y"}},
		{"DELETE", "/api/v1/tasks/" + tk.ID, nil},
		{"POST", "/api/v1/tasks/" + tk.ID + "/complete", nil},
		{"POST", "/api/v1/tasks/" + tk.ID + "/reopen", nil},
		{"GET", "/api/v1/tasks/" + tk.ID + "/subtasks", nil},
		{"POST", "/api/v1/tasks/" + tk.ID + "/subtasks", map[string]any{"title": "s"}},
		{"GET", "/api/v1/tasks/" + tk.ID + "/reminders", nil},
		{"POST", "/api/v1/tasks/" + tk.ID + "/reminders", map[string]any{"remindAt": "2026-12-30T09:00:00Z"}},
		{"DELETE", "/api/v1/reminders/" + rem.ID, nil},
		{"GET", "/api/v1/tasks/" + tk.ID + "/history", nil},
		{"GET", "/api/v1/tasks/" + tk.ID + "/attachments", nil},
		{"POST", "/api/v1/tasks/" + tk.ID + "/attachments?name=b.txt", []byte("again")},
		{"GET", "/api/v1/attachments/" + att.ID, nil},
		{"DELETE", "/api/v1/attachments/" + att.ID, nil},
		{"GET", "/api/v1/changes", nil},
		{"GET", "/api/v1/tasks", nil},
		{"GET", "/api/v1/trash", nil},
		{"POST", "/api/v1/tasks/" + tk.ID + "/restore", nil},
		{"POST", "/api/v1/lists/" + l.ID + "/restore", nil},
		{"GET", "/api/v1/lists/" + l.ID + "/members", nil},
		{"POST", "/api/v1/lists/" + l.ID + "/categories", map[string]any{"name": "Z"}},
		{"PATCH", "/api/v1/categories/" + cat.ID, map[string]any{"name": "Q"}},
		{"DELETE", "/api/v1/categories/" + cat.ID, nil},
	}
	covered := map[string]bool{}
	for _, r := range routes {
		res := e.raw("", r.method, r.path, r.body, "Authorization", "Bearer "+a.key)
		if res.code != 500 {
			t.Errorf("%s %s answered %d with the database broken, want 500 (%s)", r.method, r.path, res.code, res.body)
		}
		assertEnvelope(t, r.method+" "+r.path, res, "internal_error")
		body := strings.ToLower(string(res.body))
		for _, leak := range []string{"relation", "postgres", "pq:", "sql", "does not exist", "panic", "goroutine"} {
			if strings.Contains(body, leak) {
				t.Errorf("%s %s leaked %q: %s", r.method, r.path, leak, res.body)
			}
		}
		covered[r.method+" "+regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f-]{27}`).ReplaceAllString(strings.SplitN(r.path, "?", 2)[0], "{id}")] = true
	}
	// every data route is in the list above
	for _, rt := range e.srv.v1Routes() {
		if rt.Need == store.ScopeRead || rt.Need == store.ScopeWrite {
			if !covered[rt.Method+" "+rt.Path] {
				t.Errorf("%s %s is not in the database-failure test", rt.Method, rt.Path)
			}
		}
	}
}

func TestV1CategoriesAndCategoryFilters(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	a := e.apiAs(sam, "write")
	l := a.newList("Produce")
	pos1, _ := fracindex.Between("", "")
	pos2, _ := fracindex.Between(pos1, "")
	veg, fruit, gone := newID(), newID(), newID()
	for _, c := range []struct{ id, name, pos string }{{fruit, "Fruit", pos2}, {veg, "Veg", pos1}, {gone, "Old", pos2}} {
		if r := sam.push(sam.change("category", c.id, "list_id", l.ID, "name", c.name, "position", c.pos)); !r[0].OK {
			t.Fatalf("category: %s", r[0].Error)
		}
	}
	sam.push(sam.change("category", gone, "deleted", true))

	var cs struct{ Categories []store.RCategory }
	a.mustJSON("GET", "/api/v1/lists/"+l.ID+"/categories", nil, 200, &cs)
	names := []string{}
	for _, c := range cs.Categories {
		names = append(names, c.Name)
	}
	if strings.Join(names, ",") != "Veg,Fruit" {
		t.Fatalf("categories in order, without the deleted one: %v", names)
	}
	carrot := a.newTask(l.ID, map[string]any{"title": "Carrot", "categoryId": veg})
	a.newTask(l.ID, map[string]any{"title": "Apple", "categoryId": fruit})
	a.newTask(l.ID, map[string]any{"title": "Bread"})
	if carrot.CategoryID == nil || *carrot.CategoryID != veg {
		t.Fatalf("category: %v", carrot.CategoryID)
	}
	var page taskPage
	a.mustJSON("GET", "/api/v1/lists/"+l.ID+"/tasks?category="+veg, nil, 200, &page)
	if len(page.Tasks) != 1 || page.Tasks[0].Title != "Carrot" {
		t.Fatalf("category filter: %v", titles(page.Tasks))
	}
	a.mustJSON("GET", "/api/v1/lists/"+l.ID+"/tasks?due_after=2000-01-01", nil, 200, &page)
	if len(page.Tasks) != 0 {
		t.Fatalf("due_after with no dated tasks: %v", titles(page.Tasks))
	}
}

func TestV1ListLooksAndIdempotentReminders(t *testing.T) {
	e := newEnv(t)
	a := e.apiAs(e.signIn("sam"), "write")
	var l store.RList
	a.mustJSON("POST", "/api/v1/lists", map[string]any{"name": "Pretty", "color": "blue", "icon": "🛒"}, 201, &l)
	if l.Color != "blue" || l.Icon != "🛒" {
		t.Fatalf("list look: %+v", l)
	}
	if r := a.do("POST", "/api/v1/lists", map[string]any{"id": "nope", "name": "x"}); r.code != 400 {
		t.Fatalf("bad list id: %d", r.code)
	}
	tk := a.newTask(l.ID, map[string]any{"title": "Call"})
	id := newID()
	body := map[string]any{"id": id, "remindAt": "2026-12-30T09:00:00Z"}
	var first, second store.RReminder
	a.mustJSON("POST", "/api/v1/tasks/"+tk.ID+"/reminders", body, 201, &first)
	a.mustJSON("POST", "/api/v1/tasks/"+tk.ID+"/reminders", body, 201, &second)
	var list struct{ Reminders []store.RReminder }
	a.mustJSON("GET", "/api/v1/tasks/"+tk.ID+"/reminders", nil, 200, &list)
	if first.ID != id || second.ID != id || len(list.Reminders) != 1 {
		t.Fatalf("the same reminder id twice made %d reminders", len(list.Reminders))
	}
	if r := a.do("POST", "/api/v1/tasks/"+tk.ID+"/reminders", map[string]any{"id": "nope", "remindAt": "2026-12-30T09:00:00Z"}); r.code != 400 {
		t.Fatalf("bad reminder id: %d", r.code)
	}
	if r := a.do("DELETE", "/api/v1/reminders/nope", nil); r.code != 404 {
		t.Fatalf("delete a reminder that is not an id: %d", r.code)
	}
	// a cursor that decodes but is not one of ours
	if r := a.do("GET", "/api/v1/lists/"+l.ID+"/tasks?cursor=YWJj", nil); r.code != 400 {
		t.Fatalf("a foreign cursor: %d", r.code)
	}
	if r := a.do("GET", "/api/v1/changes?cursor=YWJj", nil); r.code != 400 {
		t.Fatalf("a foreign changes cursor: %d", r.code)
	}
	var p taskPage
	a.mustJSON("GET", "/api/v1/lists/"+l.ID+"/tasks?limit=1&parent=any&assignee=nobody", nil, 200, &p)
	if len(p.Tasks) != 0 {
		t.Fatal("assignee filter")
	}
}

func TestV1SmallEdges(t *testing.T) {
	e := newEnv(t)
	a := e.apiAs(e.signIn("sam"), "write")
	var l store.RList
	a.mustJSON("POST", "/api/v1/lists", map[string]any{"name": "Edges"}, 201, &l)
	tk := a.newTask(l.ID, map[string]any{"title": "T"})

	var got store.RList
	a.mustJSON("GET", "/api/v1/lists/"+l.ID, nil, 200, &got)
	if got.ID != l.ID {
		t.Fatalf("list: %+v", got)
	}
	// nothing to change is not an error, and changes nothing
	var same store.RTask
	a.mustJSON("PATCH", "/api/v1/tasks/"+tk.ID, nil, 200, &same)
	if same.ETag != tk.ETag {
		t.Error("an empty patch changed the task")
	}
	a.mustJSON("PATCH", "/api/v1/tasks/"+tk.ID, "null", 200, &same)
	a.mustJSON("PATCH", "/api/v1/lists/"+l.ID, map[string]any{}, 200, &got)

	long := strings.Repeat("k", 101)
	for _, c := range []struct{ path, name string }{
		{"/api/v1/lists", "list"},
		{"/api/v1/lists/" + l.ID + "/tasks", "task"},
		{"/api/v1/tasks/" + tk.ID + "/subtasks", "subtask"},
		{"/api/v1/tasks/" + tk.ID + "/reminders", "reminder"},
	} {
		body := map[string]any{"title": "x", "name": "x", "remindAt": "2026-12-30T09:00:00Z"}
		delete(body, map[string]string{"list": "title", "task": "name", "subtask": "name", "reminder": "title"}[c.name])
		if c.name == "list" || c.name == "reminder" {
			delete(body, "remindAt")
			if c.name == "reminder" {
				body = map[string]any{"remindAt": "2026-12-30T09:00:00Z"}
			}
		}
		if r := a.do("POST", c.path, body, "Idempotency-Key", long); r.code != 400 {
			t.Errorf("%s with a 101-character Idempotency-Key: %d", c.name, r.code)
		}
		if r := a.do("POST", c.path, map[string]any{"id": 5, "title": "x", "name": "x"}); r.code != 400 {
			t.Errorf("%s with an id that is not text: %d", c.name, r.code)
		}
	}
	if r := a.do("GET", "/api/v1/tasks/"+newID()+"/subtasks", nil); r.code != 404 {
		t.Errorf("subtasks of nothing: %d", r.code)
	}
	if r := a.do("GET", "/api/v1/tasks/"+tk.ID+"/subtasks?limit=0", nil); r.code != 400 {
		t.Errorf("subtasks with a bad limit: %d", r.code)
	}
	if r := a.do("POST", "/api/v1/tasks/"+newID()+"/subtasks", map[string]any{"title": "x"}); r.code != 404 {
		t.Errorf("a subtask of nothing: %d", r.code)
	}
}

func TestV1ARepeatThatEndsFinishesOnItsLastDay(t *testing.T) {
	e := newEnv(t)
	a := e.apiAs(e.signIn("sam"), "write")
	l := a.newList("Chores")
	var got store.RTask
	// one with a day to spare moves on, as a repeat that never ends does
	more := a.newTask(l.ID, map[string]any{"title": "Pills", "due": "2999-12-01", "repeat": "daily", "repeatEvery": 1, "repeatUntil": "2999-12-02"})
	a.mustJSON("GET", "/api/v1/tasks/"+more.ID, nil, 200, &got)
	if got.RepeatUntil == nil || *got.RepeatUntil != "2999-12-02" {
		t.Fatalf("repeatUntil was not kept: %v", got.RepeatUntil)
	}
	a.mustJSON("PATCH", "/api/v1/tasks/"+more.ID, map[string]any{"completed": true}, 200, &got)
	if got.Completed || got.Due == nil || *got.Due != "2999-12-02" {
		t.Fatalf("should move to its last day: completed=%v due=%v", got.Completed, deref(got.Due))
	}
	// one on its last day finishes
	last := a.newTask(l.ID, map[string]any{"title": "Last", "due": "2999-12-01", "repeat": "daily", "repeatEvery": 1, "repeatUntil": "2999-12-01"})
	a.mustJSON("PATCH", "/api/v1/tasks/"+last.ID, map[string]any{"completed": true}, 200, &got)
	if !got.Completed {
		t.Fatalf("the tick on its last day should finish it: due=%v", deref(got.Due))
	}
	// the end can be cleared, and a value that is not a date is refused
	a.mustJSON("PATCH", "/api/v1/tasks/"+last.ID, map[string]any{"completed": false, "repeatUntil": nil}, 200, &got)
	if got.RepeatUntil != nil {
		t.Fatalf("repeatUntil was not cleared: %v", *got.RepeatUntil)
	}
	if r := a.do("PATCH", "/api/v1/tasks/"+last.ID, map[string]any{"repeatUntil": "next week"}); r.code != 400 && r.code != 422 {
		t.Fatalf("a bad end date was accepted: %d %s", r.code, r.body)
	}
}
