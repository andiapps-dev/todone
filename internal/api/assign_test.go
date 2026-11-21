package api

import "testing"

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
