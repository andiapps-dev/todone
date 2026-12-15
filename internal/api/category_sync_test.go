package api

// What a phone or browser may send for the categories sheet: every colour a category is offered (and the two older ones
// that categories already made still use), the place of "No category" among the sections, and that the place is one
// person's own while the categories themselves are the list's.

import (
	"strings"
	"testing"

	"todone-web-api/internal/merge"
)

func (p *person) newCategory(list, name, color string) (string, bool, string) {
	p.e.t.Helper()
	id := newID()
	res := p.push(p.change(merge.TypeCategory, id, "list_id", list, "name", name, "color", color, "position", "V"))
	return id, res[0].OK, res[0].Error
}

func (p *person) noneAfter(list string, n any) (bool, string) {
	p.e.t.Helper()
	id := merge.ListPrefID(p.user.ID, list)
	res := p.push(p.change(merge.TypeListPref, id, "list_id", list, "none_after", n))
	return res[0].OK, res[0].Error
}

func TestEveryColourACategoryIsOfferedIsAccepted(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	list := sam.newList("Groceries")
	for _, c := range []string{"red", "orange", "yellow", "green", "teal", "blue", "purple", "pink", "gray"} {
		if _, ok, why := sam.newCategory(list, "cat "+c, c); !ok {
			t.Errorf("%s was refused: %s", c, why)
		}
	}
	for _, c := range []string{"amber", "rose"} { // made by the first version, and still stored on those categories
		if _, ok, why := sam.newCategory(list, "old "+c, c); !ok {
			t.Errorf("%s was refused: %s", c, why)
		}
	}
	for _, c := range []string{"chartreuse", "", "GREEN"} {
		if _, ok, _ := sam.newCategory(list, "bad "+c, c); ok {
			t.Errorf("%q was accepted", c)
		}
	}
}

func TestACategoryCanBeRecolouredToAListColour(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	list := sam.newList("Groceries")
	id, ok, why := sam.newCategory(list, "Produce", "amber")
	if !ok {
		t.Fatal(why)
	}
	if res := sam.push(sam.change(merge.TypeCategory, id, "color", "green")); !res[0].OK {
		t.Fatalf("recolour: %s", res[0].Error)
	}
	found := false
	for _, en := range sam.pull(nil).Entities {
		if en.ID == id {
			found = true
			if string(en.Fields["color"].Value) != `"green"` {
				t.Errorf("colour is %s", en.Fields["color"].Value)
			}
		}
	}
	if !found {
		t.Error("the category did not come back")
	}
}

func TestWhereNoCategoryComesIsAWholeNumberFromZeroToThirty(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	list := sam.newList("Groceries")
	for _, n := range []any{0, 1, 30} {
		if ok, why := sam.noneAfter(list, n); !ok {
			t.Errorf("%v was refused: %s", n, why)
		}
	}
	for _, n := range []any{-1, 31, 1.5, "2", nil, true} {
		if ok, _ := sam.noneAfter(list, n); ok {
			t.Errorf("%v was accepted", n)
		}
	}
}

func TestWhereNoCategoryComesIsOneMembersOwnAndNeverReachesTheOthers(t *testing.T) {
	e := newEnv(t)
	sam, lee := e.signIn("sam"), e.signIn("lee")
	list := sam.newList("Groceries")
	if r := sam.share(list, lee, "editor"); r.code != 200 && r.code != 204 {
		t.Fatalf("share: %d %s", r.code, r.body)
	}
	cat, ok, why := sam.newCategory(list, "Produce", "green")
	if !ok {
		t.Fatal(why)
	}
	if ok, why := sam.noneAfter(list, 1); !ok {
		t.Fatal(why)
	}
	if ok, why := lee.noneAfter(list, 0); !ok {
		t.Fatal(why)
	}

	seen := func(p *person) (cats int, nones []string) {
		for _, en := range p.pull(nil).Entities {
			switch en.Type {
			case merge.TypeCategory:
				if en.ID == cat {
					cats++
				}
			case merge.TypeListPref:
				if f, has := en.Fields["none_after"]; has {
					nones = append(nones, string(f.Value))
				}
			}
		}
		return
	}
	for _, p := range []*person{sam, lee} {
		cats, _ := seen(p)
		if cats != 1 {
			t.Errorf("%s sees the category %d times; the list's categories are shared", p.user.Username, cats)
		}
	}
	if _, n := seen(sam); strings.Join(n, ",") != "1" {
		t.Errorf("sam's own place for No category: %v", n)
	}
	if _, n := seen(lee); strings.Join(n, ",") != "0" {
		t.Errorf("lee's own place for No category: %v", n)
	}
}

func TestNobodyCanSetAnotherMembersPlaceForNoCategory(t *testing.T) {
	e := newEnv(t)
	sam, lee := e.signIn("sam"), e.signIn("lee")
	list := sam.newList("Groceries")
	if r := sam.share(list, lee, "editor"); r.code != 200 && r.code != 204 {
		t.Fatalf("share: %d %s", r.code, r.body)
	}
	id := merge.ListPrefID(sam.user.ID, list) // sam's settings, written by lee
	res := lee.push(lee.change(merge.TypeListPref, id, "list_id", list, "none_after", 2))
	if res[0].OK {
		t.Error("lee changed sam's settings")
	}
}
