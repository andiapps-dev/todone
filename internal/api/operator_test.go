package api

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// The Operator role over HTTP: sharing, syncing, the notifications, and the places that add tasks (saving a link).

// opEnv: Sam owns "Chores" and shares it with Orla (operator), Ed (editor) and Vic (viewer); Sam has a task "Dishes".
func opEnv(t *testing.T) (e *env, spy *spySender, sam, orla, ed, vic *person, list, task string) {
	t.Helper()
	e, spy = pushEnv(t)
	sam, orla, ed, vic = e.signIn("sam"), e.signIn("orla"), e.signIn("ed"), e.signIn("vic")
	for _, p := range []*person{sam, orla, ed, vic} {
		subscribe(t, p)
	}
	list = sam.newList("Chores")
	task = sam.addTask(list, "Dishes")
	for p, role := range map[*person]string{orla: "operator", ed: "editor", vic: "viewer"} {
		if r := sam.share(list, p, role); r.code != 204 {
			t.Fatalf("share as %s: %d %s", role, r.code, r.body)
		}
	}
	waitForPayloads(spy, 3) // the three share notices
	spy.mu.Lock()
	spy.sent, spy.payloads = nil, nil
	spy.mu.Unlock()
	return
}

func TestTheOwnerSharesAsOperatorAndOthersCannot(t *testing.T) {
	e := newEnv(t)
	sam, orla, kim := e.signIn("sam"), e.signIn("orla"), e.signIn("kim")
	list := sam.newList("Chores")
	if r := sam.share(list, orla, "operator"); r.code != 204 {
		t.Fatalf("the owner: %d %s", r.code, r.body)
	}
	for name, role := range map[string]string{"admin": "admin", "empty": "", "case": "Operator", "plural": "operators"} {
		r := sam.share(list, kim, role)
		if r.code != 400 || !strings.Contains(string(r.body), "editor, operator or viewer") {
			t.Errorf("role %s (%q): %d %s", name, role, r.code, r.body)
		}
	}
	// The operator cannot hand the role (or any) to anyone else, nor change their own.
	if r := orla.share(list, kim, "operator"); r.code != 403 && r.code != 404 {
		t.Errorf("an operator shared the list: %d", r.code)
	}
	if r := orla.share(list, orla, "editor"); r.code < 400 {
		t.Errorf("an operator promoted themselves: %d", r.code)
	}
	// The list's people, as the owner and as the operator see them, say operator.
	var members struct {
		Members []struct{ Username, Role string } `json:"members"`
	}
	sam.do("GET", "/api/lists/"+list+"/members", nil).json(t, &members)
	var seen string
	for _, m := range members.Members {
		if m.Username == "orla" {
			seen = m.Role
		}
	}
	if seen != "operator" {
		t.Errorf("the members list shows orla as %q (and it must not have changed by their own request)", seen)
	}
}

func TestAnOperatorOverHTTPCanActButNotAddOrDelete(t *testing.T) {
	_, _, sam, orla, ed, _, list, task := opEnv(t)
	for name, c := range map[string][]any{
		"tick":   {"completed", true},
		"untick": {"completed", false},
		"date":   {"due_date", "2026-12-24"},
		"notes":  {"description", "Blue sponge"},
		"assign": {"assignee", ed.user.ID},
		"clear":  {"assignee", nil},
	} {
		if res := orla.push(orla.change("task", task, c...)); !res[0].OK {
			t.Errorf("%s: %s", name, res[0].Error)
		}
	}
	// Sam sees all of it, which is how the operator's work reaches everyone else.
	var done any
	for _, en := range sam.pull(nil).Entities {
		if en.ID == task {
			json.Unmarshal(en.Fields["description"].Value, &done)
		}
	}
	if done != "Blue sponge" {
		t.Errorf("the owner does not see the operator's note: %v", done)
	}

	added := newID()
	for name, c := range map[string]struct {
		typ string
		id  string
		kv  []any
	}{
		"add":    {"task", added, []any{"list_id", list, "parent_id", nil, "title", "New", "position", "Z"}},
		"rename": {"task", task, []any{"title", "Renamed"}},
		"move":   {"task", task, []any{"position", "A"}},
		"delete": {"task", task, []any{"deleted", true}},
		"list":   {"list", list, []any{"name", "Mine"}},
	} {
		if res := orla.push(orla.change(c.typ, c.id, c.kv...)); res[0].OK {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestSavingALinkIntoAListIsForPeopleWhoCanAdd(t *testing.T) {
	e, _, _, orla, ed, vic, list, _ := opEnv(t)
	for name, c := range map[string]struct {
		who  *person
		code int
	}{"an editor": {ed, 201}, "an operator": {orla, 403}, "a viewer": {vic, 403}} {
		tok := c.who.mintToken("ext")
		res := e.bearer(tok, "POST", "/api/capture", map[string]any{"url": "https://example.com/" + c.who.user.Username, "title": "x", "listId": list})
		if res.code != c.code {
			t.Errorf("%s: %d %s, want %d", name, res.code, res.body, c.code)
		}
	}
	// The places a link can be saved to leave the operator's list out, and it cannot be made the default.
	var targets targetsReply
	e.bearer(orla.mintToken("ext2"), "GET", "/api/capture/targets", nil).json(t, &targets)
	for _, l := range targets.Lists {
		if l.ID == list {
			t.Errorf("the operator is offered %q to save into", l.Name)
		}
	}
	if res := orla.do("PUT", "/api/settings/share", map[string]any{"listId": list}); res.code != 400 || !strings.Contains(string(res.body), "choose a list you can add to") {
		t.Errorf("a list the operator cannot add to was accepted as the default: %d %s", res.code, res.body)
	}
}

func TestTheOperatorIsToldWhatTheyCanDoWhenAListIsSharedWithThem(t *testing.T) {
	e, spy := pushEnv(t)
	sam, orla := e.signIn("sam"), e.signIn("orla")
	subscribe(t, orla)
	list := sam.newList("Family chores")
	if r := sam.share(list, orla, "operator"); r.code != 204 {
		t.Fatal(r.code)
	}
	if !waitForPayloads(spy, 1) {
		t.Fatal("the new operator was not told")
	}
	if got := spy.payloads[0].Body; got != "“Family chores” · you can tick things off and assign them" {
		t.Fatalf("the notice says %q", got)
	}
}

func TestGivingATaskToAnOperatorNotifiesThemAndTheyCanGiveOneBack(t *testing.T) {
	_, spy, sam, orla, ed, _, _, task := opEnv(t)
	if res := ed.push(ed.change("task", task, "assignee", orla.user.ID)); !res[0].OK {
		t.Fatal(res[0].Error)
	}
	if !waitForPayloads(spy, 1) || spy.sent[0].UserID != orla.user.ID || spy.payloads[0].Title != "Ed gave you a task" {
		t.Fatalf("the operator was not told they were given a task: %+v", spy.payloads)
	}
	spy.mu.Lock()
	spy.sent, spy.payloads = nil, nil
	spy.mu.Unlock()
	// The operator passes it to Sam, who is told.
	if res := orla.push(orla.change("task", task, "assignee", sam.user.ID)); !res[0].OK {
		t.Fatal(res[0].Error)
	}
	if !waitForPayloads(spy, 1) || spy.sent[0].UserID != sam.user.ID || spy.payloads[0].Title != "Orla gave you a task" {
		t.Fatalf("the owner was not told: %+v", spy.payloads)
	}
}

func TestAViewerCannotBeGivenATaskEvenByAnOperator(t *testing.T) {
	_, _, _, orla, _, vic, _, task := opEnv(t)
	if res := orla.push(orla.change("task", task, "assignee", vic.user.ID)); res[0].OK || !strings.Contains(res[0].Error, "cannot work on this list") {
		t.Fatalf("an operator gave a task to a viewer: %+v", res[0])
	}
}

func TestTheNotificationDoneButtonWorksForAnOperatorAndNotForAViewer(t *testing.T) {
	_, _, _, orla, _, vic, _, task := opEnv(t)
	orlaRem := orla.reminder(task, time.Now().Add(time.Hour))
	vicRem := vic.reminder(task, time.Now().Add(time.Hour))
	if r := vic.do("POST", "/api/reminders/"+vicRem+"/done", nil); r.code != 403 {
		t.Fatalf("a viewer completed the task: %d", r.code)
	}
	if r := orla.do("POST", "/api/reminders/"+orlaRem+"/done", nil); r.code != 204 {
		t.Fatalf("the operator's Done: %d %s", r.code, r.body)
	}
	var done bool
	for _, en := range orla.pull(nil).Entities {
		if en.ID == task {
			_ = json.Unmarshal(en.Fields["completed"].Value, &done)
		}
	}
	if !done {
		t.Fatal("Done did not complete the task for the operator")
	}
	if r := orla.do("POST", "/api/reminders/"+orlaRem+"/snooze", nil); r.code != 204 {
		t.Fatalf("snooze: %d", r.code)
	}
}

func TestAnOperatorsPullShowsTheirRoleAndOnlyTheirOwnReminders(t *testing.T) {
	_, _, sam, orla, _, _, list, task := opEnv(t)
	sam.reminder(task, time.Now().Add(time.Hour))
	orlaRem := orla.reminder(task, time.Now().Add(2*time.Hour))
	pull := orla.pull(nil)
	var role string
	for _, l := range pull.Lists {
		if l.ID == list {
			role = l.Role
		}
	}
	if role != "operator" {
		t.Errorf("pull says the operator's role is %q", role)
	}
	var reminders int
	for _, en := range pull.Entities {
		if en.Type == "reminder" {
			reminders++
			if en.ID != orlaRem {
				t.Errorf("the operator received a reminder that is not theirs")
			}
		}
	}
	if reminders != 1 {
		t.Errorf("the operator received %d reminders", reminders)
	}
}
