package api

import (
	"strings"
	"testing"
)

// When the database misbehaves, every route must answer with a clean JSON 500 ("internal error"):
// no crash, no stack trace, no half-written reply, and nothing from the database leaked to the caller.
//
// The faults are real ones: the tables that hold lists, tasks, settings, tokens and push devices are
// renamed out of the way for the duration of the test, so every query against them fails exactly as it
// would if they were unreachable. Sessions and users are left alone so the caller still counts as signed in.
func TestDatabaseFailuresAreCleanErrorsOnEveryRoute(t *testing.T) {
	e, _ := pushEnv(t) // push configured, so the push routes reach the database
	sam := e.signInAdmin("sam")
	list := sam.newList("Groceries")
	sam.addTask(list, "Milk")
	kim := e.signIn("kim")

	broken := []string{"entities", "lists", "list_members", "conflicts", "push_subscriptions", "reminder_state", "api_tokens", "api_key_events", "user_settings"}
	for _, tbl := range broken {
		if _, err := rawDB.Exec(`ALTER TABLE ` + tbl + ` RENAME TO ` + tbl + `_off`); err != nil {
			t.Fatalf("breaking %s: %v", tbl, err)
		}
	}
	restore := func() {
		for _, tbl := range broken {
			rawDB.Exec(`ALTER TABLE IF EXISTS ` + tbl + `_off RENAME TO ` + tbl)
		}
	}
	t.Cleanup(restore)

	sub := goodSub("fcm.googleapis.com")
	routes := []struct {
		method, path string
		body         any
	}{
		{"POST", "/api/sync/push", map[string]any{"changes": []any{sam.change("list", newID(), "name", "X")}}},
		{"POST", "/api/sync/pull", map[string]any{"cursors": map[string]int64{}}},
		{"GET", "/api/lists/" + list + "/members", nil},
		{"PUT", "/api/lists/" + list + "/members/kim", map[string]string{"role": "editor"}},
		{"DELETE", "/api/lists/" + list + "/members/" + kim.user.ID, nil},
		{"GET", "/api/conflicts", nil},
		{"POST", "/api/conflicts/1/dismiss", map[string]any{}},
		{"GET", "/api/settings", nil},
		{"PUT", "/api/settings", map[string]any{"snoozeMinutes": 10}},
		{"PUT", "/api/settings/zone", map[string]string{"tz": "America/New_York"}},
		{"GET", "/api/settings/share", nil},
		{"PUT", "/api/settings/share", map[string]any{"listId": "", "ask": true}},
		{"POST", "/api/push/subscribe", sub},
		{"POST", "/api/push/unsubscribe", map[string]string{"endpoint": "https://fcm.googleapis.com/fcm/send/abc123"}},
		{"POST", "/api/reminders/" + newID() + "/snooze", map[string]any{"minutes": 10}},
		{"POST", "/api/reminders/" + newID() + "/done", map[string]any{}},
		{"GET", "/api/capture/targets", nil},
		{"POST", "/api/capture", map[string]string{"url": "https://example.com/a", "title": "A", "listId": list}},
		{"POST", "/api/capture/say", map[string]string{"text": "add milk", "id": newID()}},
		{"POST", "/api/capture/say/" + newID() + "/undo", map[string]any{}},
		{"GET", "/api/export", nil},
		{"GET", "/api/tokens", nil},
		{"GET", "/api/v1/keys/events", nil},
		{"POST", "/api/tokens", map[string]string{"label": "x"}},
		{"DELETE", "/api/tokens/1", nil},
		{"PATCH", "/api/v1/keys/1", map[string]string{"label": "y"}},
		{"POST", "/api/v1/keys/1/rotate", nil},
		{"POST", "/api/v1/keys", map[string]any{"label": "x", "scopes": []string{"read"}, "lists": []string{list}}},
		{"GET", "/api/admin/users", nil},
		{"POST", "/api/admin/users/" + newID() + "/revoke", map[string]any{}},
		{"POST", "/api/admin/users/" + newID() + "/restore", map[string]any{}},
	}
	for _, r := range routes {
		res := sam.do(r.method, r.path, r.body)
		// A route may refuse the request itself (400/403/404) before it needs the database; what it must
		// never do is answer 200 with the tables gone, or leak the database's own words.
		if res.code == 200 || res.code == 201 || res.code == 204 {
			t.Errorf("%s %s answered %d with the database broken", r.method, r.path, res.code)
		}
		body := strings.ToLower(string(res.body))
		for _, leak := range []string{"relation", "postgres", "pq:", "sql", "does not exist", "panic", "goroutine"} {
			if strings.Contains(body, leak) {
				t.Errorf("%s %s leaked %q to the caller: %s", r.method, r.path, leak, res.body)
			}
		}
		if res.code >= 500 && !strings.Contains(string(res.body), "internal error") {
			t.Errorf("%s %s: status %d with body %q, want the plain \"internal error\"", r.method, r.path, res.code, res.body)
		}
	}

	// Still alive afterwards: restore the tables and the same person carries on as before.
	restore()
	if res := sam.do("GET", "/api/settings", nil); res.code != 200 {
		t.Errorf("the server did not recover once the database did: %d %s", res.code, res.body)
	}
}
