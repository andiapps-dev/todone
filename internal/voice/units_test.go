package voice

import (
	"fmt"
	"strings"
	"testing"
)

func TestEmptyAndWhitespaceSentencesAddNothing(t *testing.T) {
	for _, s := range []string{"", "   ", "\n\t"} {
		if items, unsure := ItemsSpoken(s, true, nil); len(items) != 0 || unsure != "" {
			t.Errorf("%q -> %v %q", s, items, unsure)
		}
		if p := route(s); len(p.Items) != 0 {
			t.Errorf("%q routed to items %v", s, p.Items)
		}
	}
	if m := ResolveMatch("", lists, tasks); m.OK {
		t.Error("an empty phrase resolved to something")
	}
	if _, ok := Resolve("the my list", lists, tasks); ok {
		t.Error("a phrase made only of filler words resolved to a list")
	}
}

func TestAHugeListIsCutAndSaysSo(t *testing.T) {
	var parts []string
	for i := 0; i < maxItems+10; i++ {
		parts = append(parts, fmt.Sprintf("item%d", i))
	}
	items, unsure := ItemsSpoken("add "+strings.Join(parts, ", "), true, nil)
	if len(items) != maxItems {
		t.Fatalf("%d items kept, want %d", len(items), maxItems)
	}
	if !strings.Contains(unsure, "only added the first") {
		t.Errorf("the cut was not reported: %q", unsure)
	}
}

func TestSeparatorsWithNothingBetweenThemKeepTheSentenceWhole(t *testing.T) {
	for _, s := range []string{"and", ", ,", "and and"} {
		items, _ := ItemsSpoken(s, false, nil)
		if len(items) != 1 {
			t.Errorf("%q -> %v, want the sentence kept as one item", s, items)
		}
	}
}

func TestStemmingFoldsPluralsButNotEverything(t *testing.T) {
	for in, want := range map[string]string{
		"berries": "berry", "tomatoes": "tomato", "lists": "list", "glass": "glass", "bus": "bus", "go": "go",
	} {
		if got := stem(in); got != want {
			t.Errorf("stem(%q) = %q, want %q", in, got, want)
		}
	}
	// Short words are never treated as a slip of the recognizer: "boot" is not "boat".
	if ok, fuzzy := same([]string{"boot"}, []string{"boat"}); ok || fuzzy {
		t.Errorf("short different words matched: %v %v", ok, fuzzy)
	}
	if ok, _ := same(nil, []string{"x"}); ok {
		t.Error("nothing matched something")
	}
	if ok, _ := same([]string{"a", "b"}, []string{"a"}); ok {
		t.Error("different word counts matched")
	}
}
