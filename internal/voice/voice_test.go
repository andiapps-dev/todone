package voice

import (
	"reflect"
	"strings"
	"testing"
)

var (
	lists = []List{{"L-groc", "Groceries"}, {"L-home", "Home"}, {"L-wknd", "Weekend plans"}, {"L-todo", "To Do"}}
	tasks = []Task{
		{"T-shop", "L-groc", "Shoprite"}, {"T-cost", "L-groc", "Costco"},
		{"T-fix", "L-home", "Fix the sink"}, {"T-cost2", "L-home", "Costco"}, // "Costco" is in two lists
	}
)

func route(s string) Plan { return Route(s, lists, tasks) }

func TestYourTwoExamples(t *testing.T) {
	p := route("Add milk, eggs and bread to groceries")
	if !reflect.DeepEqual(p.Items, []string{"milk", "eggs", "bread"}) || p.Target == nil || *p.Target != (Target{ListID: "L-groc"}) {
		t.Fatalf("list example: %+v target=%v", p, p.Target)
	}
	p = route("Add milk, eggs and bread to shoprite groceries")
	if !reflect.DeepEqual(p.Items, []string{"milk", "eggs", "bread"}) || p.Target == nil || *p.Target != (Target{ListID: "L-groc", TaskID: "T-shop"}) {
		t.Fatalf("task example: %+v target=%v", p, p.Target)
	}
}

func TestTheDestinationCanBeSaidInManyWays(t *testing.T) {
	for _, s := range []string{
		"add milk to groceries", "Add milk to the groceries list", "add milk to my grocery list", "put milk on the groceries list",
		"add milk into groceries", "please add milk to Groceries.", "add Milk to GROCERIES", "add milk to grocerys", // plural folding: exact, not a guess
	} {
		p := route(s)
		if p.Target == nil || *p.Target != (Target{ListID: "L-groc"}) || len(p.Items) != 1 || !strings.EqualFold(p.Items[0], "milk") {
			t.Errorf("%q -> %+v target=%v", s, p, p.Target)
		}
	}
}

func TestATaskWithinAListInEitherOrder(t *testing.T) {
	for _, s := range []string{
		"add eggs to shoprite groceries", "add eggs to groceries shoprite", "add eggs to the shoprite list in groceries",
		"add eggs to Shoprite grocery list", "add eggs to the shoprite task under groceries", "put eggs in the shoprite task in the groceries list",
	} {
		p := route(s)
		want := Target{ListID: "L-groc", TaskID: "T-shop"}
		// "in groceries" is also a separator: the right-most one that resolves wins.
		if p.Target == nil || *p.Target != want {
			t.Errorf("%q -> target=%v items=%v", s, p.Target, p.Items)
		}
	}
}

func TestATaskNameAloneWorksWhenItIsUnique(t *testing.T) {
	p := route("add eggs to shoprite")
	if p.Target == nil || *p.Target != (Target{ListID: "L-groc", TaskID: "T-shop"}) {
		t.Fatalf("unique task: %+v", p)
	}
	// "Costco" exists in two lists: do not guess; name the destination as not found.
	p = route("add eggs to costco")
	if p.Target != nil || p.Unfound != "costco" {
		t.Fatalf("ambiguous task should not resolve: %+v", p)
	}
	// but with the list said too, it is clear
	p = route("add eggs to costco home")
	if p.Target == nil || *p.Target != (Target{ListID: "L-home", TaskID: "T-cost2"}) {
		t.Fatalf("costco home: %+v", p)
	}
}

func TestAnUnknownDestinationAfterAddIsReportedNotGuessed(t *testing.T) {
	p := route("add milk and eggs to the party list")
	if p.Target != nil || p.Unfound != "the party list" || !reflect.DeepEqual(p.Items, []string{"milk", "eggs"}) {
		// "milk and eggs" has one "and" and no comma, so it is one item
		if !(reflect.DeepEqual(p.Items, []string{"milk and eggs"}) && p.Unfound == "the party list") {
			t.Fatalf("%+v", p)
		}
	}
}

func TestWithoutAddAToIsJustWords(t *testing.T) {
	for _, s := range []string{"go to the store", "call mom to say happy birthday", "walk the dog in the park"} {
		p := route(s)
		if p.Target != nil || p.Unfound != "" || !reflect.DeepEqual(p.Items, []string{s}) {
			t.Errorf("%q -> %+v", s, p)
		}
	}
}

func TestTheRightMostToThatNamesSomethingWins(t *testing.T) {
	p := route("add call mom to say hi to groceries")
	if p.Target == nil || *p.Target != (Target{ListID: "L-groc"}) || !reflect.DeepEqual(p.Items, []string{"call mom to say hi"}) {
		t.Fatalf("%+v", p)
	}
	// a list literally named "To Do": "add x to to do" resolves, and a stray "to" before it does not confuse it
	p = route("add pay rent to to do")
	if p.Target == nil || *p.Target != (Target{ListID: "L-todo"}) || !reflect.DeepEqual(p.Items, []string{"pay rent"}) {
		t.Fatalf("to do: %+v", p)
	}
}

func TestNoDestinationMeansTheDefaultList(t *testing.T) {
	p := route("add milk, eggs and bread")
	if p.Target != nil || p.Unfound != "" || !reflect.DeepEqual(p.Items, []string{"milk", "eggs", "bread"}) {
		t.Fatalf("%+v", p)
	}
	p = route("buy milk")
	if p.Target != nil || !reflect.DeepEqual(p.Items, []string{"buy milk"}) {
		t.Fatalf("buy milk: %+v", p)
	}
	if p := route("   "); len(p.Items) != 0 {
		t.Fatalf("nothing said: %+v", p)
	}
	for _, s := range []string{"add", "please add", "Put"} {
		if p := route(s); len(p.Items) != 0 {
			t.Fatalf("%q is only a verb: %+v", s, p)
		}
	}
	if p := route("add to groceries"); len(p.Items) != 0 || p.Target != nil {
		t.Fatalf("no items: %+v", p) // nothing to add: the caller says so
	}
}

func TestItemSplitting(t *testing.T) {
	cases := map[string][]string{
		"Buy milk":                {"Buy milk"},
		"milk, eggs and bread":    {"milk", "eggs", "bread"},
		"milk, eggs, bread":       {"milk", "eggs", "bread"},
		"Milk, eggs, and bread.":  {"Milk", "eggs", "bread"},
		"milk and eggs and bread": {"milk", "eggs", "bread"},
		"milk; eggs":              {"milk", "eggs"},
		"salt and pepper":         {"salt and pepper"},
		"mac and cheese":          {"mac and cheese"},
		"milk, and eggs":          {"milk", "eggs"},
		"milk, eggs, then bread":  {"milk", "eggs", "bread"},
		"remind me, when I get home, to call the dentist about the appointment": {"remind me, when I get home, to call the dentist about the appointment"},
	}
	for in, want := range cases {
		if got := Items(in); !reflect.DeepEqual(got, want) {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
	if Items("") != nil {
		t.Error("empty")
	}
	many := ""
	for i := 0; i < 40; i++ {
		many += "item, "
	}
	if got := Items(many); len(got) != 20 {
		t.Errorf("cap: %d", len(got))
	}
}

func TestHowSureItIs(t *testing.T) {
	// exact: silent
	p := route("add milk to groceries")
	if p.Fuzzy || p.Unfound != "" || p.Unsure != "" {
		t.Fatalf("exact match should be sure: %+v", p)
	}
	// close but not exact: placed, but flagged
	p = route("add milk to grocary")
	if p.Target == nil || !p.Fuzzy {
		t.Fatalf("a close match must be flagged: %+v", p)
	}
	p = route("add eggs to shoprit groceries")
	if p.Target == nil || p.Target.TaskID != "T-shop" || !p.Fuzzy {
		t.Fatalf("a close task match must be flagged: %+v", p)
	}
	// an exact match is never replaced by a closer-looking one
	ls := []List{{"a", "Garden"}, {"b", "Garde"}}
	if m := ResolveMatch("garden", ls, nil); !m.OK || m.Target.ListID != "a" || m.Fuzzy {
		t.Fatalf("exact beats close: %+v", m)
	}
	// two equally close matches are ambiguous, not guessed
	ls = []List{{"a", "Grocery"}, {"b", "Grocers"}}
	if m := ResolveMatch("grocerz", ls, nil); m.OK || !m.Ambiguous {
		t.Fatalf("two close matches: %+v", m)
	}
	// unmatched vs ambiguous destinations are told apart
	if p := route("add eggs to costco"); p.Unfound == "" || !p.Ambiguous {
		t.Fatalf("ambiguous: %+v", p)
	}
	if p := route("add eggs to the garage list"); p.Unfound == "" || p.Ambiguous {
		t.Fatalf("unmatched: %+v", p)
	}
	// doubts about the items
	if p := route("add remind me, when I get home, to call the dentist about the appointment to groceries"); p.Unsure == "" {
		t.Fatalf("a sentence kept as one item should be flagged: %+v", p)
	}
}

func TestFuzzyMatchingIsCarefulWithShortWords(t *testing.T) {
	ls := []List{{"a", "Cat"}, {"b", "Car"}}
	if _, ok := Resolve("cat", ls, nil); !ok {
		t.Fatal("exact short word")
	}
	// one letter off is only forgiven for longer words, so "cap" does not become "cat" or "car"
	if _, ok := Resolve("cap", ls, nil); ok {
		t.Fatal("short words must not be fuzzy matched")
	}
	if tgt, ok := Resolve("grocerys", []List{{"g", "Groceries"}}, nil); !ok || tgt.ListID != "g" {
		t.Fatal("a recognizer's slip on a longer word")
	}
	if _, ok := Resolve("groceries", []List{{"1", "Groceries"}, {"2", "groceries"}}, nil); ok {
		t.Fatal("two lists with the same name must not be guessed between")
	}
}

func TestSpeechHasNoCommas(t *testing.T) {
	// What a recognizer actually produces: words only. In an "add ... to ..." command, "and" separates items.
	cases := []struct {
		in    string
		items []string
		sure  bool
	}{
		{"add milk eggs and bread to groceries", []string{"milk", "eggs", "bread"}, true}, // the first example, as spoken
		{"add milk and eggs and bread to groceries", []string{"milk", "eggs", "bread"}, true},
		{"add paper towel and toilet paper to groceries", []string{"paper towel", "toilet paper"}, true}, // one "and" is enough in a command
		{"add paper towel toilet paper to groceries", []string{"paper towel", "toilet paper"}, true},     // no separator at all: split into known names
		{"add milk comma eggs comma bread to groceries", []string{"milk", "eggs", "bread"}, true},        // a spoken "comma"
		{"add milk eggs to groceries", []string{"milk", "eggs"}, true},
		{"add salt and pepper to groceries", []string{"salt and pepper"}, true}, // a pair that is one thing
		{"add mac and cheese and milk to groceries", []string{"mac and cheese", "milk"}, true},
		{"add organic whole milk to groceries", []string{"organic whole milk"}, true}, // three unfamiliar-ish words: one item, no fuss
		{"add milk and eggs", []string{"milk", "eggs"}, true},                         // a command with no destination
	}
	for _, c := range cases {
		p := route(c.in)
		if !reflect.DeepEqual(p.Items, c.items) || (p.Unsure == "") != c.sure {
			t.Errorf("%q -> %q (unsure %q), want %q", c.in, p.Items, p.Unsure, c.items)
		}
	}
}

func TestWhatItCannotTellItKeepsWholeAndSays(t *testing.T) {
	// Four unfamiliar words in a row, no separator: maybe one thing, maybe two. Kept as one and flagged.
	p := route("add widget gizmo doohickey thingamajig to groceries")
	if len(p.Items) != 1 || p.Items[0] != "widget gizmo doohickey thingamajig" || p.Unsure == "" || !strings.Contains(p.Unsure, "one item or several") {
		t.Fatalf("%+v", p)
	}
	// With "and" it is not in doubt.
	p = route("add widget and gizmo to groceries")
	if !reflect.DeepEqual(p.Items, []string{"widget", "gizmo"}) || p.Unsure != "" {
		t.Fatalf("%+v", p)
	}
}

func TestPlainSentencesAreNotShredded(t *testing.T) {
	// Without an "add" command, one "and" is part of the sentence.
	for _, s := range []string{"call mom and dad", "walk the dog and feed the cat", "buy milk and eggs"} {
		p := route(s)
		if len(p.Items) != 1 || p.Items[0] != s {
			t.Errorf("%q -> %q", s, p.Items)
		}
	}
}

func TestNamesYouUseAreRespected(t *testing.T) {
	known := []string{"widget gizmo", "salt and pepper grinder"}
	// learned names split a run of otherwise unfamiliar words
	p := RouteWith("add widget gizmo milk to groceries", lists, tasks, known)
	if !reflect.DeepEqual(p.Items, []string{"widget gizmo", "milk"}) || p.Unsure != "" {
		t.Fatalf("%+v", p)
	}
	// and a name of yours that contains "and" is one thing
	p = RouteWith("add salt and pepper grinder and milk to groceries", lists, tasks, known)
	if !reflect.DeepEqual(p.Items, []string{"salt and pepper grinder", "milk"}) {
		t.Fatalf("%+v", p)
	}
}

func TestNamesRunTogetherOrApartAreTheSameName(t *testing.T) {
	ls := []List{{"L-groc", "Groceries"}, {"L-home", "Home"}}
	ts := []Task{{"T-shop", "L-groc", "ShopRite"}, {"T-cost", "L-groc", "Costco"}}
	for _, s := range []string{"add eggs to shop rite groceries", "add eggs to shoprite groceries", "add eggs to groceries shop rite"} {
		p := Route(s, ls, ts)
		if p.Target == nil || p.Target.TaskID != "T-shop" || p.Fuzzy {
			t.Errorf("%q: should be an exact match: %+v", s, p)
		}
	}
	// A name that is not close to anything is not guessed at.
	if p := Route("add eggs to the garage list", ls, ts); p.Target != nil || p.Unfound == "" {
		t.Fatalf("far-off names must not match: %+v", p)
	}
	// Two equally close tasks are never guessed between.
	ts2 := []Task{{"T-a", "L-groc", "Shopa"}, {"T-b", "L-groc", "Shopb"}}
	if p := Route("add eggs to shopc groceries", ls, ts2); p.Target != nil || p.Unfound == "" || !p.Ambiguous {
		t.Fatalf("two equally close tasks must not be guessed between: %+v", p)
	}
}

func TestMatchName(t *testing.T) {
	names := []string{"Look at later", "Needs review", "Groceries", "Grocery"}
	for _, c := range []struct {
		say  string
		want int
		fuz  bool
		ok   bool
	}{
		{"look at later", 0, false, true},
		{"the Needs Review", 1, false, true},
		{"look at lator", 0, true, true},
		{"nothing like it", -1, false, false},
		{"", -1, false, false},
	} {
		i, f, ok := MatchName(c.say, names)
		if i != c.want || f != c.fuz || ok != c.ok {
			t.Errorf("%q: got %d %v %v", c.say, i, f, ok)
		}
	}
	if _, _, ok := MatchName("review", []string{"Review", "review"}); ok {
		t.Error("two equal names must not be guessed between")
	}
}

func TestALoneItemWithATrailingCommaStaysAsSaid(t *testing.T) {
	if got := Items("milk,"); len(got) != 1 || got[0] != "milk," {
		t.Fatalf("got %q", got)
	}
}
