package api

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"todone-web-api/internal/reminders"
	"todone-web-api/internal/store"
)

type spySender struct {
	mu       sync.Mutex
	sent     []store.Subscription
	payloads []reminders.Payload
	state    int
}

func (s *spySender) Send(_ context.Context, sub store.Subscription, payload []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent = append(s.sent, sub)
	var p reminders.Payload
	_ = json.Unmarshal(payload, &p)
	s.payloads = append(s.payloads, p)
	if s.state != 0 {
		return s.state, nil
	}
	return 201, nil
}

func pushEnv(t *testing.T) (*env, *spySender) {
	e := newEnv(t)
	if _, err := rawDB.Exec(`TRUNCATE push_subscriptions, reminder_state`); err != nil {
		t.Fatal(err)
	}
	spy := &spySender{}
	e.srv.SetPush(spy, "BPublicKeyForTests", 10*time.Minute)
	return e, spy
}

func goodSub(host string) map[string]any {
	// Obviously fake keys: these tests only check their format (the real sender is a spy).
	return map[string]any{
		"endpoint": "https://" + host + "/fcm/send/abc123",
		"keys":     map[string]string{"p256dh": "B" + strings.Repeat("A", 86), "auth": strings.Repeat("A", 22)},
		"label":    "Sam's phone",
	}
}

func TestPushEndpointsRequireASession(t *testing.T) {
	e := newEnv(t)
	for _, r := range [][2]string{
		{"GET", "/api/push/config"}, {"POST", "/api/push/subscribe"}, {"POST", "/api/push/unsubscribe"},
		{"POST", "/api/push/test"}, {"POST", "/api/reminders/" + newID() + "/snooze"}, {"POST", "/api/reminders/" + newID() + "/done"},
	} {
		if res := e.raw("", r[0], r[1], map[string]any{}); res.code != 401 {
			t.Errorf("%s %s: %d, want 401", r[0], r[1], res.code)
		}
	}
}

func TestPushIsReportedDisabledUntilConfigured(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	var cfg map[string]any
	sam.do("GET", "/api/push/config", nil).json(t, &cfg)
	if cfg["enabled"] != false {
		t.Fatalf("config without keys: %v", cfg)
	}
	if r := sam.do("POST", "/api/push/subscribe", goodSub("fcm.googleapis.com")); r.code != 503 {
		t.Fatalf("subscribe with push off: %d", r.code)
	}
	e.srv.SetPush(&spySender{}, "BKey", 0)
	sam.do("GET", "/api/push/config", nil).json(t, &cfg)
	if cfg["enabled"] != true || cfg["publicKey"] != "BKey" {
		t.Fatalf("config with keys: %v", cfg)
	}
}

func TestSubscribeValidatesWhereAndWhatItWillSendTo(t *testing.T) {
	e, _ := pushEnv(t)
	sam := e.signIn("sam")
	if r := sam.do("POST", "/api/push/subscribe", goodSub("fcm.googleapis.com")); r.code != 204 {
		t.Fatalf("a real push service: %d %s", r.code, r.body)
	}
	for _, host := range []string{"169.254.169.254", "192.168.1.50:5432", "evil.example", "localhost"} {
		if r := sam.do("POST", "/api/push/subscribe", goodSub(host)); r.code != 400 {
			t.Errorf("registering %s accepted (%d): the server would POST to it", host, r.code)
		}
	}
	bad := goodSub("fcm.googleapis.com")
	bad["keys"] = map[string]string{"p256dh": "short", "auth": "x"}
	if r := sam.do("POST", "/api/push/subscribe", bad); r.code != 400 {
		t.Errorf("garbage keys accepted: %d", r.code)
	}
	if r := sam.do("POST", "/api/push/subscribe", map[string]any{"endpoint": "https://fcm.googleapis.com/x"}); r.code != 400 {
		t.Errorf("missing keys accepted: %d", r.code)
	}
	var n int
	rawDB.QueryRow(`SELECT count(*) FROM push_subscriptions`).Scan(&n)
	if n != 1 {
		t.Fatalf("%d subscriptions stored, want just the one valid one", n)
	}
}

func TestSubscribeUnsubscribeAndSharedDevices(t *testing.T) {
	e, spy := pushEnv(t)
	sam, kim := e.signIn("sam"), e.signIn("kim")
	sub := goodSub("fcm.googleapis.com")
	sam.do("POST", "/api/push/subscribe", sub)
	kim.do("POST", "/api/push/subscribe", sub) // Kim signs in on Sam's browser

	var out map[string]int
	sam.do("POST", "/api/push/test", map[string]any{}).json(t, &out)
	if out["devices"] != 0 {
		t.Fatalf("Sam still has the device Kim took over: %v", out)
	}
	kim.do("POST", "/api/push/test", map[string]any{}).json(t, &out)
	if out["devices"] != 1 || out["sent"] != 1 || len(spy.sent) != 1 {
		t.Fatalf("Kim's test push: %v", out)
	}

	// Sam cannot unregister Kim's device.
	sam.do("POST", "/api/push/unsubscribe", map[string]string{"endpoint": sub["endpoint"].(string)})
	kim.do("POST", "/api/push/test", map[string]any{}).json(t, &out)
	if out["devices"] != 1 {
		t.Fatal("one person removed another's device")
	}
	if r := kim.do("POST", "/api/push/unsubscribe", map[string]string{"endpoint": sub["endpoint"].(string)}); r.code != 204 {
		t.Fatalf("unsubscribe: %d", r.code)
	}
	kim.do("POST", "/api/push/test", map[string]any{}).json(t, &out)
	if out["devices"] != 0 {
		t.Fatalf("after unsubscribing: %v", out)
	}
}

func TestTestPushDropsADeadDevice(t *testing.T) {
	e, spy := pushEnv(t)
	sam := e.signIn("sam")
	sam.do("POST", "/api/push/subscribe", goodSub("fcm.googleapis.com"))
	spy.state = 410
	var out map[string]int
	sam.do("POST", "/api/push/test", map[string]any{}).json(t, &out)
	if out["failed"] != 1 {
		t.Fatalf("%v", out)
	}
	spy.state = 0
	sam.do("POST", "/api/push/test", map[string]any{}).json(t, &out)
	if out["devices"] != 0 {
		t.Fatalf("a gone device was kept: %v", out)
	}
}

func (p *person) reminder(task string, at time.Time) string {
	p.e.t.Helper()
	id := newID()
	res := p.push(p.change("reminder", id, "task_id", task, "remind_at", at.UTC().Format(time.RFC3339)))
	if !res[0].OK {
		p.e.t.Fatalf("create reminder: %s", res[0].Error)
	}
	return id
}

func (p *person) remindAt(id string) string {
	for _, e := range p.pull(nil).Entities {
		if e.ID == id {
			var s string
			_ = json.Unmarshal(e.Fields["remind_at"].Value, &s)
			return s
		}
	}
	return ""
}

func TestNotificationButtons(t *testing.T) {
	e, _ := pushEnv(t)
	sam, kim := e.signIn("sam"), e.signIn("kim")
	list := sam.newList("Groceries")
	task := sam.addTask(list, "Milk")
	rem := sam.reminder(task, time.Now().Add(-time.Minute))

	before := sam.remindAt(rem)
	if r := sam.do("POST", "/api/reminders/"+rem+"/snooze", nil); r.code != 204 { // no body, as a notification button sends
		t.Fatalf("snooze with no body: %d %s", r.code, r.body)
	}
	after, _ := time.Parse(time.RFC3339, sam.remindAt(rem))
	if d := time.Until(after); d < 9*time.Minute || d > 11*time.Minute {
		t.Fatalf("default snooze is %v from now (was %s)", d, before)
	}
	if r := sam.do("POST", "/api/reminders/"+rem+"/snooze", map[string]int{"minutes": 60}); r.code != 204 {
		t.Fatalf("snooze 60: %d", r.code)
	}
	if d := time.Until(func() time.Time { x, _ := time.Parse(time.RFC3339, sam.remindAt(rem)); return x }()); d < 59*time.Minute {
		t.Fatalf("explicit snooze: %v", d)
	}
	for _, m := range []int{-5, 100000} {
		if r := sam.do("POST", "/api/reminders/"+rem+"/snooze", map[string]int{"minutes": m}); r.code != 400 {
			t.Errorf("minutes=%d accepted: %d", m, r.code)
		}
	}
	if r := sam.do("POST", "/api/reminders/not-a-uuid/snooze", nil); r.code != 400 {
		t.Errorf("bad id: %d", r.code)
	}

	// Another person's reminder is invisible, so these look like "not found".
	for _, a := range []string{"snooze", "done"} {
		if r := kim.do("POST", "/api/reminders/"+rem+"/"+a, nil); r.code != 404 {
			t.Errorf("kim %s on sam's reminder: %d", a, r.code)
		}
	}

	if r := sam.do("POST", "/api/reminders/"+rem+"/done", nil); r.code != 204 {
		t.Fatalf("done: %d %s", r.code, r.body)
	}
	var done bool
	for _, e := range sam.pull(nil).Entities {
		if e.ID == task {
			_ = json.Unmarshal(e.Fields["completed"].Value, &done)
		}
	}
	if !done {
		t.Fatal("Done did not complete the task")
	}
}

func TestNotificationButtonsRespectPermissions(t *testing.T) {
	e, _ := pushEnv(t)
	sam, kim := e.signIn("sam"), e.signIn("kim")
	list := sam.newList("Shared")
	task := sam.addTask(list, "Milk")
	sam.share(list, kim, "viewer")
	rem := kim.reminder(task, time.Now().Add(time.Hour)) // viewers may set their own reminders
	if r := kim.do("POST", "/api/reminders/"+rem+"/done", nil); r.code != 403 {
		t.Fatalf("a viewer completed the task: %d", r.code)
	}
	if r := kim.do("POST", "/api/reminders/"+rem+"/snooze", nil); r.code != 204 {
		t.Fatalf("a viewer can still snooze their own reminder: %d", r.code)
	}
}

func TestNotificationSettingsAreKeptPerPersonAndValidated(t *testing.T) {
	e := newEnv(t)
	sam, kim := e.signIn("sam"), e.signIn("kim")
	if r := e.raw("", "GET", "/api/settings", nil); r.code != 401 {
		t.Fatalf("settings without a session: %d", r.code)
	}

	var def store.Settings
	if r := sam.do("GET", "/api/settings", nil); r.code != 200 {
		t.Fatalf("get: %d %s", r.code, r.body)
	} else {
		r.json(t, &def)
	}
	if !def.PushEnabled || def.SnoozeMinutes != 10 || def.QuietStart != "" {
		t.Fatalf("defaults = %+v", def)
	}

	mine := store.Settings{PushEnabled: false, QuietStart: "22:00", QuietEnd: "07:00", TZ: "America/New_York", SnoozeMinutes: 30, DigestEnabled: true, DigestTime: "06:30", NagMinutes: 120}
	if r := sam.do("PUT", "/api/settings", mine); r.code != 200 {
		t.Fatalf("put: %d %s", r.code, r.body)
	}
	var back, kims store.Settings
	sam.do("GET", "/api/settings", nil).json(t, &back)
	kim.do("GET", "/api/settings", nil).json(t, &kims)
	if back != mine {
		t.Fatalf("read back %+v, want %+v", back, mine)
	}
	if kims != store.DefaultSettings {
		t.Fatalf("Sam's settings leaked to Kim: %+v", kims)
	}

	// The daily summary: defaults on at 07:00, can be moved, refuses a bad time, and an older copy of the app that
	// does not know the field leaves it alone instead of switching it off.
	if !def.DigestEnabled || def.DigestTime != "07:00" {
		t.Fatalf("the daily summary default is %+v", def)
	}
	bad := map[string]any{"pushEnabled": true, "snoozeMinutes": 10, "digestEnabled": true, "digestTime": "7am"}
	if r := sam.do("PUT", "/api/settings", bad); r.code != 400 {
		t.Fatalf("a bad summary time was accepted: %d %s", r.code, r.body)
	}
	old := map[string]any{"pushEnabled": true, "quietStart": "", "quietEnd": "", "tz": "America/New_York", "snoozeMinutes": 15}
	if r := sam.do("PUT", "/api/settings", old); r.code != 200 {
		t.Fatalf("old client put: %d %s", r.code, r.body)
	}
	var kept store.Settings
	sam.do("GET", "/api/settings", nil).json(t, &kept)
	if !kept.DigestEnabled || kept.DigestTime != "06:30" || kept.SnoozeMinutes != 15 {
		t.Fatalf("an old client changed the summary: %+v", kept)
	}

	// Repeating a reminder until the task is done: on by default, every hour, and an older copy of the app that does
	// not send the fields leaves the person's choice alone.
	if def.NagOff || def.NagMinutes != 60 {
		t.Fatalf("nagging default is %+v, want on every 60 minutes", def)
	}
	if kept.NagOff || kept.NagMinutes != 120 {
		t.Fatalf("an old client changed how often reminders repeat: %+v", kept)
	}
	nagOff := map[string]any{"pushEnabled": true, "snoozeMinutes": 15, "nagOff": true, "nagMinutes": 30}
	if r := sam.do("PUT", "/api/settings", nagOff); r.code != 200 {
		t.Fatalf("turning nagging off: %d %s", r.code, r.body)
	}
	sam.do("GET", "/api/settings", nil).json(t, &kept)
	if !kept.NagOff || kept.NagMinutes != 30 {
		t.Fatalf("nagging settings not kept: %+v", kept)
	}
	if r := sam.do("PUT", "/api/settings", map[string]any{"pushEnabled": true, "snoozeMinutes": 15, "nagMinutes": 2}); r.code != 400 {
		t.Fatalf("a repeat every 2 minutes was accepted: %d %s", r.code, r.body)
	}
	if r := sam.do("PUT", "/api/settings", map[string]any{"pushEnabled": true, "snoozeMinutes": 15, "nagMinutes": 5000}); r.code != 400 {
		t.Fatalf("a repeat every 5000 minutes was accepted: %d %s", r.code, r.body)
	}
	sam.do("GET", "/api/settings", nil).json(t, &kept)
	if kept.NagMinutes != 30 {
		t.Fatalf("a refused save changed the setting: %+v", kept)
	}

	for name, bad := range map[string]any{
		"half a window": store.Settings{PushEnabled: true, QuietStart: "22:00", SnoozeMinutes: 10},
		"bad snooze":    store.Settings{PushEnabled: true, SnoozeMinutes: 0},
		"not json":      "nope",
	} {
		if r := sam.do("PUT", "/api/settings", bad); r.code != 400 {
			t.Errorf("%s: %d, want 400", name, r.code)
		}
	}
}

func TestTheAppReportsItsTimeZone(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	if r := e.raw("", "PUT", "/api/settings/zone", map[string]string{"tz": "Europe/London"}); r.code != 401 {
		t.Fatalf("without a session: %d", r.code)
	}
	var out struct{ Changed bool }
	if r := sam.do("PUT", "/api/settings/zone", map[string]string{"tz": "Europe/London"}); r.code != 200 {
		t.Fatalf("report: %d %s", r.code, r.body)
	} else {
		r.json(t, &out)
	}
	if !out.Changed {
		t.Fatal("a first report should count as a change")
	}
	sam.do("PUT", "/api/settings/zone", map[string]string{"tz": "Europe/London"}).json(t, &out)
	if out.Changed {
		t.Fatal("the same zone again should not count as a change")
	}
	var st store.Settings
	sam.do("GET", "/api/settings", nil).json(t, &st)
	if st.TZ != "Europe/London" {
		t.Fatalf("settings zone = %q", st.TZ)
	}
	for name, body := range map[string]any{"unknown": map[string]string{"tz": "Mars/Olympus"}, "empty": map[string]string{"tz": ""}, "not json": "nope"} {
		if r := sam.do("PUT", "/api/settings/zone", body); r.code != 400 {
			t.Errorf("%s: %d, want 400", name, r.code)
		}
	}
}
