package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"todone-web-api/internal/fracindex"
	"todone-web-api/internal/hlc"
	"todone-web-api/internal/merge"
)

// A device whose clock is set months behind deletes a task: the Trash must still keep it for its 30 days.
func TestASlowClockDoesNotEmptyTheTrashEarly(t *testing.T) {
	e := newEnv(t)
	now := time.Now()
	testStore.SetClock(func() time.Time { return now })
	t.Cleanup(func() { testStore.SetClock(time.Now) })
	sam := e.signIn("sam")
	slow, err := hlc.NewWithNow("slowphone", func() time.Time { return time.Now().Add(-90 * 24 * time.Hour) })
	if err != nil {
		t.Fatal(err)
	}
	sam.dev = slow
	list := sam.newList("Shopping")
	task := sam.addTask(list, "keep me")
	del := sam.change("task", task, "deleted", true, "trashed", true)
	// A made-up "the server heard of this long ago" is not taken from a client.
	f := del.Fields["deleted"]
	f.At = 1
	del.Fields["deleted"] = f
	sam.push(del)
	received := now

	title := func() bool {
		// A new sign-in each time: weeks pass here, and the old one would run out.
		later := e.signIn("sam")
		for _, en := range later.pull(nil).Entities {
			if en.ID == task {
				_, ok := en.Fields["title"]
				if at := en.Fields["deleted"].At; ok && at != received.UnixMilli() {
					t.Fatalf("the deletion is dated %d", at)
				}
				return ok
			}
		}
		t.Fatal("the task is gone from the pull")
		return false
	}
	purge := func() {
		if _, err := testStore.PurgeTrash(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	purge()
	now = now.Add(29 * 24 * time.Hour)
	purge()
	if !title() {
		t.Fatal("emptied before 30 days had passed since the server heard of the deletion")
	}
	now = now.Add(2 * 24 * time.Hour)
	purge()
	if title() {
		t.Fatal("never emptied")
	}
}

func TestOnlyADeletionIsDatedByTheServer(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	list := sam.newList("L")
	task := sam.addTask(list, "T")
	c := sam.change("task", task, "title", "renamed", "deleted", false)
	for k, f := range c.Fields {
		f.At = 12345
		c.Fields[k] = f
	}
	sam.push(c)
	for _, en := range sam.pull(nil).Entities {
		for name, f := range en.Fields {
			if f.At != 0 {
				t.Errorf("%s %s carries at=%d", en.Type, name, f.At)
			}
		}
	}
}

func TestAMalformedIdIsNotFoundRatherThanAServerError(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	list := sam.newList("L")
	for _, r := range [][2]string{
		{"GET", "/api/lists/nonsense/members"},
		{"DELETE", "/api/lists/nonsense/members/" + sam.user.ID},
		{"DELETE", "/api/lists/" + list + "/members/nonsense"},
	} {
		if res := sam.do(r[0], r[1], nil); res.code != http.StatusNotFound {
			t.Errorf("%s %s: %d %s", r[0], r[1], res.code, res.body)
		}
	}
}

func TestAnUnknownTimeZoneIsRefusedButAnOldOneDoesNotBlockOtherSettings(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	put := func(body map[string]any) int { return sam.do("PUT", "/api/settings", body).code }
	if code := put(map[string]any{"tz": "Mars/Olympus"}); code != 400 {
		t.Fatalf("an unknown zone: %d", code)
	}
	if code := put(map[string]any{"tz": "Europe/London"}); code != 200 {
		t.Fatalf("a real zone: %d", code)
	}
	// One saved before this check existed.
	if _, err := rawDB.Exec(`UPDATE user_settings SET tz='Old/Nonsense' WHERE user_id=$1`, sam.user.ID); err != nil {
		t.Fatal(err)
	}
	if code := put(map[string]any{"snoozeMinutes": 30}); code != 200 {
		t.Fatalf("changing another setting: %d", code)
	}
}

func TestOrderingKeysAreBoundedAndOrdinaryOnesStayFarBelow(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	list := sam.newList("L")
	add := func(position string) bool {
		return sam.push(sam.change("task", newID(), "list_id", list, "parent_id", nil, "title", "t", "position", position))[0].OK
	}
	if !add(strings.Repeat("V", merge.MaxPositionLength)) || add(strings.Repeat("V", merge.MaxPositionLength+1)) {
		t.Fatal("the limit is not where it is said to be")
	}
	// The worst ordinary case: thousands of things each put at the very top of one list.
	first := ""
	for i := 0; i < 5000; i++ {
		k, err := fracindex.Between("", first)
		if err != nil {
			t.Fatal(err)
		}
		first = k
	}
	if len(first) > merge.MaxPositionLength {
		t.Fatalf("5000 inserts at the top make a key of %d characters, over the limit", len(first))
	}
}
