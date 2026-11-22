package api

import (
	"testing"
	"time"
)

// A list is shared on a goroutine after the answer, so the tests wait for what they expect to happen (or, for
// what must not happen, for long enough that it would have).
func waitForPayloads(spy *spySender, n int) bool {
	for i := 0; i < 100; i++ {
		spy.mu.Lock()
		got := len(spy.payloads)
		spy.mu.Unlock()
		if got >= n {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

func quiet(spy *spySender) { time.Sleep(300 * time.Millisecond) }

// subscribe registers a device for a person: every person needs an endpoint of their own.
func subscribe(t *testing.T, p *person) {
	t.Helper()
	sub := goodSub("fcm.googleapis.com")
	sub["endpoint"] = "https://fcm.googleapis.com/fcm/send/" + p.user.Username
	if r := p.do("POST", "/api/push/subscribe", sub); r.code != 200 && r.code != 201 && r.code != 204 {
		t.Fatalf("subscribe %s: %d %s", p.user.Username, r.code, r.body)
	}
}

func TestSharingAListTellsTheNewMember(t *testing.T) {
	e, spy := pushEnv(t)
	sam, kim := e.signIn("sam"), e.signIn("kim")
	subscribe(t, kim)
	list := sam.newList("Family chores")

	if r := sam.share(list, kim, "editor"); r.code != 204 {
		t.Fatalf("share: %d %s", r.code, r.body)
	}
	if !waitForPayloads(spy, 1) {
		t.Fatal("the new member was not told")
	}
	p := spy.payloads[0]
	if p.Title != "Sam shared a list with you" || p.Body != "“Family chores” · you can edit it" || p.URL != "/#/l/"+list || p.Tag != "share-"+list || p.ID != "" {
		t.Fatalf("payload %+v", p)
	}
	if spy.sent[0].UserID != kim.user.ID {
		t.Fatal("sent to the wrong person")
	}

	// Changing their role, or sharing again, is not news.
	sam.share(list, kim, "viewer")
	quiet(spy)
	if len(spy.payloads) != 1 {
		t.Fatalf("a role change was announced as a new share: %+v", spy.payloads)
	}
}

func TestAViewerIsToldTheyCanOnlyView(t *testing.T) {
	e, spy := pushEnv(t)
	sam, kim := e.signIn("sam"), e.signIn("kim")
	subscribe(t, kim)
	list := sam.newList("Plans")
	sam.share(list, kim, "viewer")
	if !waitForPayloads(spy, 1) || spy.payloads[0].Body != "“Plans” · view only" {
		t.Fatalf("%+v", spy.payloads)
	}
}

func TestNoNoticeWhenNotificationsAreOffOrItIsQuietHoursOrThereIsNoDevice(t *testing.T) {
	e, spy := pushEnv(t)
	sam, kim, lee, vic := e.signIn("sam"), e.signIn("kim"), e.signIn("lee"), e.signIn("vic")
	for _, p := range []*person{kim, lee, vic} {
		subscribe(t, p)
	}
	// Kim switched notifications off.
	if r := kim.do("PUT", "/api/settings", map[string]any{"pushEnabled": false, "snoozeMinutes": 10}); r.code != 200 {
		t.Fatalf("settings: %d %s", r.code, r.body)
	}
	// Lee is in quiet hours (a window around now, in UTC).
	now := time.Now().UTC()
	win := map[string]any{"pushEnabled": true, "snoozeMinutes": 10, "tz": "UTC", "quietStart": now.Add(-2 * time.Hour).Format("15:04"), "quietEnd": now.Add(2 * time.Hour).Format("15:04")}
	if r := lee.do("PUT", "/api/settings", win); r.code != 200 {
		t.Fatalf("settings: %d %s", r.code, r.body)
	}
	list := sam.newList("Plans")
	for _, p := range []*person{kim, lee} {
		if r := sam.share(list, p, "editor"); r.code != 204 {
			t.Fatal(r.code, r.body)
		}
	}
	// Someone with no device registered at all.
	nodev := e.signIn("nodev")
	if r := sam.share(list, nodev, "editor"); r.code != 204 {
		t.Fatal(r.code, r.body)
	}
	quiet(spy)
	if len(spy.payloads) != 0 {
		t.Fatalf("notified someone who should not have been: %+v", spy.payloads)
	}
	// Vic has everything on and is told.
	sam.share(list, vic, "editor")
	if !waitForPayloads(spy, 1) || spy.sent[0].UserID != vic.user.ID {
		t.Fatalf("%+v", spy.sent)
	}
}

func TestSharingStillWorksWhenPushIsNotSetUp(t *testing.T) {
	e := newEnv(t)
	sam, kim := e.signIn("sam"), e.signIn("kim")
	list := sam.newList("Plans")
	if r := sam.share(list, kim, "editor"); r.code != 204 {
		t.Fatalf("share: %d %s", r.code, r.body)
	}
	if got := kim.pull(nil); len(got.Lists) != 1 {
		t.Fatal("the list did not reach the new member")
	}
}

func TestAFailingPushServiceDoesNotBreakSharing(t *testing.T) {
	e, spy := pushEnv(t)
	spy.state = 503
	sam, kim := e.signIn("sam"), e.signIn("kim")
	subscribe(t, kim)
	list := sam.newList("Plans")
	if r := sam.share(list, kim, "editor"); r.code != 204 {
		t.Fatalf("share: %d %s", r.code, r.body)
	}
	waitForPayloads(spy, 1)
	if got := kim.pull(nil); len(got.Lists) != 1 {
		t.Fatal("the list did not reach the new member")
	}
}
