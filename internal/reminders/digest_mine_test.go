package reminders

import (
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"

	"todone-web-api/internal/merge"
)

// The morning summary holds what "Me" shows in the app: assigned to the person, or on a list only they use. This is
// every kind of list against every kind of assignee, and then the same list as it stops and starts being shared.
func TestTheSummaryHoldsWhatMeShows(t *testing.T) {
	w := newWorld(t)
	kim, lee := w.user("kim"), w.user("lee")

	list := func(name string) string {
		id := uuid.NewString()
		w.push(w.sam, w.change(merge.TypeList, id, "name", name))
		return id
	}
	titles := func(u string) string {
		t.Helper()
		tasks, err := st.DigestTasks(ctx, u, "2026-11-18")
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, d := range tasks {
			out = append(out, d.Title)
		}
		sort.Strings(out)
		return strings.Join(out, ", ")
	}
	expect := func(when, who, id, want string) {
		t.Helper()
		if got := titles(id); got != want {
			t.Errorf("%s, %s: got [%s], want [%s]", when, who, got, want)
		}
	}

	private := list("Private")
	w.dueTask(w.sam, private, "private", "2026-11-18")

	shared := list("Shared")
	for _, m := range []struct{ id, role string }{{kim.ID, "editor"}, {lee.ID, "helper"}} {
		if err := st.SetMember(ctx, w.sam.ID, shared, m.id, m.role); err != nil {
			t.Fatal(err)
		}
	}
	w.dueTask(w.sam, shared, "nobody", "2026-11-18")
	w.dueTask(w.sam, shared, "sam", "2026-11-18", "assignee", w.sam.ID)
	w.dueTask(w.sam, shared, "kim", "2026-11-18", "assignee", kim.ID)
	w.dueTask(w.sam, shared, "lee", "2026-11-18", "assignee", lee.ID)

	// Shared with someone who only looks: it is still a shared list, so its owner is not assumed to be doing it all.
	watched := list("Watched")
	if err := st.SetMember(ctx, w.sam.ID, watched, kim.ID, "viewer"); err != nil {
		t.Fatal(err)
	}
	w.dueTask(w.sam, watched, "watched", "2026-11-18")

	expect("as set up", "the owner", w.sam.ID, "private, sam")
	expect("as set up", "an editor", kim.ID, "kim")
	expect("as set up", "a helper", lee.ID, "lee")

	// The viewer goes: the list is the owner's alone again, and everything on it is theirs.
	if err := st.RemoveMember(ctx, w.sam.ID, watched, kim.ID); err != nil {
		t.Fatal(err)
	}
	expect("after unsharing", "the owner", w.sam.ID, "private, sam, watched")

	// Sharing a private list takes its unassigned tasks out of the owner's summary.
	if err := st.SetMember(ctx, w.sam.ID, private, kim.ID, "editor"); err != nil {
		t.Fatal(err)
	}
	expect("after sharing the private list", "the owner", w.sam.ID, "sam, watched")
	expect("after sharing the private list", "the new member", kim.ID, "kim")

	// Someone removed from a list hears nothing of it, even what still has their name on it.
	if err := st.RemoveMember(ctx, w.sam.ID, shared, lee.ID); err != nil {
		t.Fatal(err)
	}
	expect("after being removed", "the helper", lee.ID, "")
}
