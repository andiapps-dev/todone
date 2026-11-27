package store

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Found by looking for jobs written more than once: "who can see this list" was written twice, and collecting one
// column of text five times. This keeps it to the one in rows.go.
func TestOneColumnOfTextIsReadInOnePlace(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) < 10 {
		t.Fatalf("%v %v", files, err)
	}
	loop := regexp.MustCompile(`rows\.Scan\(&\w+\); err != nil`)
	var audience []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if f != "rows.go" && loop.Match(b) {
			t.Errorf("%s reads a column of text itself: use queryStrings", f)
		}
		if strings.Contains(string(b), "UNION SELECT user_id::text FROM list_members WHERE list_id=$1`") {
			audience = append(audience, f)
		}
	}
	if len(audience) != 1 || audience[0] != "rows.go" {
		t.Errorf("who can see a list is asked in %v", audience)
	}
}

func TestEveryoneWhoCanSeeAListIsItsOwnerAndMembers(t *testing.T) {
	s := requireDB(t)
	sam, kim, lee := mkUser(t, s, "sam"), mkUser(t, s, "kim"), mkUser(t, s, "lee")
	d, list := newDev(t, "phone"), newID()
	mustOK(t, push(t, s, sam, d.list(list, "L")))
	if err := s.SetMember(ctx, sam.ID, list, kim.ID, "viewer"); err != nil {
		t.Fatal(err)
	}
	got, err := s.Audience(ctx, list)
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %v", got, err)
	}
	for _, id := range got {
		if id == lee.ID {
			t.Fatal("someone the list is not shared with")
		}
	}
	if none, err := s.Audience(ctx, newID()); err != nil || len(none) != 0 {
		t.Fatalf("%v %v", none, err)
	}
}
