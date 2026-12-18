package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"todone-web-api/internal/store"
)

// A caller-chosen id that already belongs to somebody else's thing must never reach it.
func TestAPIv1CallerChosenIDsNeverReachSomeoneElsesThings(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	eve := e.signIn("eve")
	sa, ea := e.apiAs(sam, "write"), e.apiAs(eve, "write")
	l := sa.newList("Sam's list")
	task := sa.newTask(l.ID, map[string]any{"title": "Sam's secret"})

	// eve makes her own list, then a task there with sam's task id
	el := ea.newList("Eve's list")
	r := ea.do("POST", "/api/v1/lists/"+el.ID+"/tasks", map[string]any{"id": task.ID, "title": "hijack"})
	if r.code != 400 {
		t.Errorf("task with a foreign id: %d %s", r.code, r.body)
	}
	var after store.RTask
	sa.mustJSON("GET", "/api/v1/tasks/"+task.ID, nil, 200, &after)
	if after.Title != "Sam's secret" || after.ListID != l.ID {
		t.Errorf("sam's task was changed by eve: %+v", after)
	}
	if r := ea.do("GET", "/api/v1/tasks/"+task.ID, nil); r.code != 404 {
		t.Errorf("eve can read sam's task after: %d %s", r.code, r.body)
	}
	// a list with sam's list id
	r = ea.do("POST", "/api/v1/lists", map[string]any{"id": l.ID, "name": "hijack list"})
	if r.code != 400 {
		t.Errorf("list with a foreign id: %d %s", r.code, r.body)
	}
	var al store.RList
	sa.mustJSON("GET", "/api/v1/lists/"+l.ID, nil, 200, &al)
	if al.Name != "Sam's list" {
		t.Errorf("sam's list was renamed by eve: %+v", al)
	}
	if r := ea.do("GET", "/api/v1/lists/"+l.ID, nil); r.code != 404 {
		t.Errorf("eve can read sam's list after: %d %s", r.code, r.body)
	}
	// a reminder with sam's reminder id, on eve's own task
	et := ea.newTask(el.ID, map[string]any{"title": "mine"})
	st := sa.newTask(l.ID, map[string]any{"title": "sam's reminded"})
	var rem store.RReminder
	sa.mustJSON("POST", "/api/v1/tasks/"+st.ID+"/reminders", map[string]any{"remindAt": "2999-01-01T09:00:00Z", "tz": "UTC", "tzMode": "fixed"}, 201, &rem)
	r = ea.do("POST", "/api/v1/tasks/"+et.ID+"/reminders", map[string]any{"id": rem.ID, "remindAt": "2999-02-02T09:00:00Z", "tz": "UTC", "tzMode": "fixed"})
	if r.code != 400 {
		t.Errorf("reminder with a foreign id: %d %s", r.code, r.body)
	}
	var rs struct{ Reminders []store.RReminder }
	sa.mustJSON("GET", "/api/v1/tasks/"+st.ID+"/reminders", nil, 200, &rs)
	if len(rs.Reminders) != 1 || rs.Reminders[0].RemindAt == nil || !strings.HasPrefix(*rs.Reminders[0].RemindAt, "2999-01-01") {
		t.Errorf("sam's reminder changed: %+v", rs)
	}
}

// A cookie-only route must not be reachable cross-site by adding a junk Authorization header.
func TestAPIv1CookieOnlyRoutesRefuseCrossSiteEvenWithABearerHeader(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	r := sam.do("POST", "/api/v1/keys", map[string]any{"label": "evil", "scopes": []string{"write"}},
		"Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site", "Authorization", "Bearer junk")
	if r.code == http.StatusCreated {
		t.Errorf("a cross-site page minted a key: %d %s", r.code, r.body)
	}
	if r.code != http.StatusForbidden {
		t.Errorf("want 403, got %d", r.code)
	}
	// the same page, same-origin, still works: the guard refuses only what is cross-site
	if r := sam.do("POST", "/api/v1/keys", map[string]any{"label": "mine"}, "Origin", e.base); r.code != http.StatusCreated {
		t.Errorf("a same-origin request was refused: %d %s", r.code, r.body)
	}
	r = sam.do("GET", "/api/v1/keys", nil)
	if strings.Contains(string(r.body), "evil") {
		t.Errorf("keys now: %s", r.body)
	}
}

// An administrator's revoke ends a person's keys at once, not only their sessions.
func TestAPIv1RevokingAPersonEndsTheirKeys(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	a := e.apiAs(sam, "write")
	if r := a.do("GET", "/api/v1/me", nil); r.code != 200 {
		t.Fatalf("before: %d", r.code)
	}
	if err := testStore.RevokeUser(context.Background(), sam.user.ID); err != nil {
		t.Fatal(err)
	}
	if r := a.do("GET", "/api/v1/me", nil); r.code != 401 {
		t.Errorf("a revoked person's key still works: %d", r.code)
	}
}
