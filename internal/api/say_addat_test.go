package api

// Asked for: top or bottom is remembered for the list whatever the device, and voice follows it. The choice is each
// person's own, set by the app as a field of their settings for the list.

import (
	"strings"
	"testing"

	"todone-web-api/internal/merge"
)

// addsAtBottom sets where what this person adds to a list goes, as the button in the add box does.
func (p *person) addsAtBottom(list string, bottom bool) {
	p.e.t.Helper()
	id := merge.ListPrefID(p.user.ID, list)
	if res := p.push(p.change(merge.TypeListPref, id, "list_id", list, "add_bottom", bottom)); !res[0].OK {
		p.e.t.Fatalf("settings: %s", res[0].Error)
	}
}

func TestWhatIsSaidGoesWhereThePersonSetTheList(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	list := sam.newList("Packing")
	sam.addTask(list, "Passport")

	sam.addsAtBottom(list, true)
	code, r := e.say(tok, map[string]any{"text": "add socks, shirts and shoes to packing"})
	if code != 201 || r.Message != "Added 3 items (socks; shirts; shoes) to the bottom of Packing." {
		t.Fatalf("%d %+v", code, r)
	}
	if got := ordered(sam.tasksOf(list), ""); !eq(got, []string{"Passport", "socks", "shirts", "shoes"}) {
		t.Fatalf("below what was there, in the order said: %v", got)
	}
	e.say(tok, map[string]any{"text": "add hat to packing"})
	if got := ordered(sam.tasksOf(list), ""); got[len(got)-1] != "hat" {
		t.Fatalf("the next one goes below those: %v", got)
	}

	sam.addsAtBottom(list, false)
	_, r = e.say(tok, map[string]any{"text": "add tickets to packing"})
	if r.Message != "Added “tickets” to Packing." {
		t.Fatalf("%q", r.Message)
	}
	if got := ordered(sam.tasksOf(list), ""); got[0] != "tickets" {
		t.Fatalf("switched back, it is on top: %v", got)
	}
}

func TestTheListSettingCoversItsSubtasksAndTheDefaultList(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	groc := sam.newList("Groceries")
	shop := sam.addTask(groc, "Shoprite")
	sam.addsAtBottom(groc, true)

	e.say(tok, map[string]any{"text": "add milk to shoprite groceries"})
	_, r := e.say(tok, map[string]any{"text": "add eggs to shoprite groceries"})
	if r.Message != "Added “eggs” to the bottom of Groceries › Shoprite." {
		t.Fatalf("%q", r.Message)
	}
	if got := ordered(sam.tasksOf(groc), shop); !eq(got, []string{"milk", "eggs"}) {
		t.Fatalf("under Shoprite: %v", got)
	}

	_, r = e.say(tok, map[string]any{"text": "buy stamps", "defaultList": "Groceries"}) // no list named
	if r.ListID != groc {
		t.Fatalf("%+v", r)
	}
	if got := ordered(sam.tasksOf(groc), ""); got[len(got)-1] != "buy stamps" {
		t.Fatalf("the default list's setting counts too: %v", got)
	}
}

func TestOnASharedListEachPersonsChoiceIsTheirOwn(t *testing.T) {
	e := newEnv(t)
	sam, kim := e.signIn("sam"), e.signIn("kim")
	list := sam.newList("Family")
	sam.addTask(list, "Bins")
	sam.share(list, kim, "editor")
	sam.addsAtBottom(list, true)

	e.say(kim.mintToken("k"), map[string]any{"text": "add soap to family"})
	e.say(sam.mintToken("s"), map[string]any{"text": "add rice to family"})
	if got := ordered(sam.tasksOf(list), ""); !eq(got, []string{"soap", "Bins", "rice"}) {
		t.Fatalf("Kim's on top, Sam's at the bottom: %v", got)
	}
}

func TestAGuessIsPlacedPerTheSettingButItsReviewNoteStaysOnTop(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	groc := sam.newList("Groceries")
	shop := sam.addTask(groc, "Shoprite")
	review := sam.newList("Needs review")
	sam.addTask(review, "Older")
	sam.addsAtBottom(groc, true)
	sam.addsAtBottom(review, true)
	e.say(tok, map[string]any{"text": "add bread to shoprite groceries"})

	_, r := e.say(tok, map[string]any{"text": "add milk to shoprit groceries"}) // a close match
	if !r.Review || !strings.Contains(r.Message, "to the bottom of Groceries › Shoprite.") {
		t.Fatalf("%+v", r)
	}
	if got := ordered(sam.tasksOf(groc), shop); !eq(got, []string{"bread", "milk"}) {
		t.Fatalf("placed at the bottom: %v", got)
	}
	if got := ordered(sam.tasksOf(review), ""); !strings.HasPrefix(got[0], "Review: add milk") {
		t.Fatalf("the note is where it is noticed: %v", got)
	}
	if note := sam.description(r.ReviewTaskID); !strings.Contains(note, "the bottom of Groceries › Shoprite") {
		t.Fatalf("note:\n%s", note)
	}

	// What cannot be placed at all waits on top of the review list as well.
	_, r = e.say(tok, map[string]any{"text": "add paint to the garage list"})
	if got := ordered(sam.tasksOf(review), ""); !strings.HasPrefix(got[0], "Review: add paint") {
		t.Fatalf("%v %+v", got, r)
	}
}
