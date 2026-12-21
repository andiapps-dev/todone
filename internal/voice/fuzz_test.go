package voice

import "testing"

// FuzzVoice runs whatever a speech recognizer might produce through item splitting and routing. No panics, and splitting
// never invents empty tasks.
func FuzzVoice(f *testing.F) {
	for _, s := range []string{"", "milk, eggs and bread", "add salt and pepper to groceries", "and and and", ",,,", "mark milk done",
		"put x on the list list list", "\u202e\u0000"} {
		f.Add(s)
	}
	lists := []List{{ID: "l1", Name: "Groceries"}, {ID: "l2", Name: "Home"}}
	f.Fuzz(func(t *testing.T, s string) {
		for _, it := range Items(s) {
			if it == "" {
				t.Fatalf("%q: empty item", s)
			}
		}
		_ = Route(s, lists, nil)
	})
}
