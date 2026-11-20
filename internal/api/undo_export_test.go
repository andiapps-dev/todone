package api

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestUndoTakesBackWhatASentenceAdded(t *testing.T) {
	e := newEnv(t)
	sam, kim := e.signIn("sam"), e.signIn("kim")
	tok := sam.mintToken("Phone")
	groc := sam.newList("Groceries")
	keep := sam.addTask(groc, "Existing")
	id := uuid.NewString()

	code, r := e.say(tok, map[string]any{"text": "Add milk, eggs and bread to groceries", "id": id})
	if code != 201 || len(r.Tasks) != 3 {
		t.Fatalf("%d %+v", code, r)
	}
	// Somebody with no access cannot take it back, whatever id they know.
	if res := kim.do("POST", "/api/capture/say/"+id+"/undo", nil); res.code == 200 {
		t.Fatalf("a stranger undid it: %d %s", res.code, res.body)
	}
	if got := ordered(sam.tasksOf(groc), ""); len(got) != 4 {
		t.Fatalf("a refused undo must change nothing: %v", got)
	}

	res := e.bearer(tok, "POST", "/api/capture/say/"+id+"/undo", nil)
	var out struct{ Removed int }
	res.json(t, &out)
	if res.code != 200 || out.Removed != 3 {
		t.Fatalf("undo: %d %s", res.code, res.body)
	}
	rows := sam.tasksOf(groc)
	if got := ordered(rows, ""); !eq(got, []string{"Existing"}) || rows[0].ID != keep {
		t.Fatalf("only the sentence's tasks go; what was there stays: %v", got)
	}
	if res := e.bearer(tok, "POST", "/api/capture/say/"+id+"/undo", nil); res.code != 404 {
		t.Fatalf("undoing twice: %d, want 404", res.code)
	}
	if res := e.bearer(tok, "POST", "/api/capture/say/not-a-uuid/undo", nil); res.code != 400 {
		t.Fatalf("a bad id: %d, want 400", res.code)
	}
}

func TestUndoAlsoRemovesTheReviewTask(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Phone")
	id := uuid.NewString()
	code, r := e.say(tok, map[string]any{"text": "Add paint to the garage list", "id": id})
	if code != 201 || !r.Review {
		t.Fatalf("%d %+v", code, r)
	}
	if res := e.bearer(tok, "POST", "/api/capture/say/"+id+"/undo", nil); res.code != 200 {
		t.Fatalf("undo: %d %s", res.code, res.body)
	}
	if rows := sam.tasksOf(r.ListID); len(rows) != 0 {
		t.Fatalf("the items and their review task should all be gone: %+v", rows)
	}
}

func TestExportGivesEverythingThePersonCanSeeAsPlainJSON(t *testing.T) {
	e := newEnv(t)
	sam, kim := e.signIn("sam"), e.signIn("kim")
	mine := sam.newList("Mine")
	milk := sam.addTask(mine, "milk")
	gone := sam.addTask(mine, "gone")
	sam.push(sam.change("task", gone, "deleted", true))
	sam.reminder(milk, time.Now().Add(time.Hour))
	shared := kim.newList("Kim's shared")
	kim.addTask(shared, "from kim")
	kim.share(shared, sam, "viewer")
	secret := kim.newList("Kim only")
	kim.addTask(secret, "private")

	r := sam.do("GET", "/api/export", nil)
	if r.code != 200 || r.h.Get("Content-Disposition") == "" {
		t.Fatalf("export: %d %v", r.code, r.h)
	}
	var out struct {
		User  struct{ Username string }
		Lists []struct {
			ID        string
			Role      string
			Fields    map[string]any
			Tasks     []map[string]any
			Reminders []map[string]any
		}
	}
	if err := json.Unmarshal([]byte(r.body), &out); err != nil {
		t.Fatal(err)
	}
	roles := map[string]string{}
	for _, l := range out.Lists {
		roles[l.Fields["name"].(string)] = l.Role
		if l.ID == mine {
			if len(l.Tasks) != 1 || l.Tasks[0]["title"] != "milk" {
				t.Errorf("tasks = %v: the deleted one must not be there", l.Tasks)
			}
			if _, stamped := l.Tasks[0]["stamp"]; stamped || l.Tasks[0]["deleted"] != nil {
				t.Errorf("sync internals leaked into the export: %v", l.Tasks[0])
			}
			if len(l.Reminders) != 1 {
				t.Errorf("my own reminder should be exported: %v", l.Reminders)
			}
		}
	}
	if len(roles) != 2 || roles["Mine"] != "owner" || roles["Kim's shared"] != "viewer" {
		t.Errorf("lists and roles = %v (a list that is not shared must not appear)", roles)
	}

	// Only a signed-in person: a connection code can add tasks but cannot read everything.
	tok := sam.mintToken("Phone")
	if res := e.bearer(tok, "GET", "/api/export", nil); res.code != 401 {
		t.Errorf("a connection code exporting: %d, want 401", res.code)
	}
	if res := e.raw("", "GET", "/api/export", nil); res.code != 401 {
		t.Errorf("no session: %d, want 401", res.code)
	}
}
