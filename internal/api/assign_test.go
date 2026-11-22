package api

import (
	"testing"

	"todone-web-api/internal/merge"
)

func TestATaskCanOnlyBeGivenToSomeoneWhoCanWorkOnTheList(t *testing.T) {
	e := newEnv(t)
	sam, kim, vic, out := e.signIn("sam"), e.signIn("kim"), e.signIn("vic"), e.signIn("out")
	list := sam.newList("Chores")
	task := sam.addTask(list, "Dishes")
	sam.share(list, kim, "editor")
	sam.share(list, vic, "viewer")

	assign := func(p *person, who string) (bool, string) {
		res := p.push(p.change("task", task, "assignee", who))
		return res[0].OK, res[0].Error
	}
	if ok, msg := assign(sam, kim.user.ID); !ok {
		t.Fatalf("giving it to an editor: %s", msg)
	}
	if ok, msg := assign(kim, sam.user.ID); !ok {
		t.Fatalf("an editor giving it to the owner: %s", msg)
	}
	if ok, _ := assign(sam, vic.user.ID); ok {
		t.Fatal("given to a viewer, who cannot do anything with it")
	}
	if ok, _ := assign(sam, out.user.ID); ok {
		t.Fatal("given to someone who is not on the list")
	}
	if ok, _ := assign(sam, "not-a-user-id"); ok {
		t.Fatal("a made-up id was accepted")
	}
	// Taking it back is always fine.
	res := sam.push(sam.change("task", task, "assignee", nil))
	if !res[0].OK {
		t.Fatalf("unassign: %s", res[0].Error)
	}
}

func TestOnlyTheOwnerCanChangeHowAListLooks(t *testing.T) {
	e := newEnv(t)
	sam, kim, lee := e.signIn("sam"), e.signIn("kim"), e.signIn("lee")
	list := sam.newList("Family")
	sam.share(list, kim, "editor")
	sam.share(list, lee, "viewer")

	look := func(p *person, kv ...any) (bool, string) {
		res := p.push(p.change("list", list, kv...))
		return res[0].OK, res[0].Error
	}
	if ok, msg := look(sam, "color", "blue", "icon", "🎁", "done_mode", "bottom", "hide_done_subtasks", true); !ok {
		t.Fatalf("the owner could not: %s", msg)
	}
	for _, p := range []*person{kim, lee} {
		for _, kv := range [][]any{{"color", "red"}, {"icon", "🏠"}, {"done_mode", "hide"}, {"hide_done_subtasks", false}} {
			if ok, _ := look(p, kv...); ok {
				t.Fatalf("%s changed the look with %v", p.user.Username, kv)
			}
		}
	}
	// Bad values are refused even for the owner.
	for _, kv := range [][]any{{"color", "chartreuse"}, {"done_mode", "sideways"}, {"icon", "123456789"}, {"hide_done_subtasks", "yes"}} {
		if ok, _ := look(sam, kv...); ok {
			t.Fatalf("accepted %v", kv)
		}
	}
	// Everyone sees what the owner chose.
	for _, p := range []*person{kim, lee} {
		var fields map[string]merge.FieldState
		for _, en := range p.pull(nil).Entities {
			if en.Type == "list" && en.ID == list {
				fields = en.Fields
			}
		}
		if string(fields["color"].Value) != `"blue"` || string(fields["icon"].Value) != `"🎁"` || string(fields["done_mode"].Value) != `"bottom"` {
			t.Fatalf("%s sees %+v", p.user.Username, fields)
		}
	}
}
