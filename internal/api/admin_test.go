package api

import (
	"context"
	"strings"
	"testing"
	"time"

	"todone-web-api/internal/store"
)

func (e *env) signInAdmin(name string) *person {
	p := e.signIn(name)
	if _, err := rawDB.Exec(`UPDATE users SET is_admin=true WHERE id=$1`, p.user.ID); err != nil {
		e.t.Fatal(err)
	}
	return p
}

type adminUsers struct {
	Users []store.AdminUser `json:"users"`
}

func TestAdminEndpointsAreForAdminsOnly(t *testing.T) {
	e := newEnv(t)
	sam, kim := e.signInAdmin("sam"), e.signIn("kim")
	routes := [][2]string{
		{"GET", "/api/admin/users"},
		{"POST", "/api/admin/users/" + sam.user.ID + "/revoke"},
		{"POST", "/api/admin/users/" + sam.user.ID + "/restore"},
	}
	for _, r := range routes {
		if res := e.raw("", r[0], r[1], map[string]any{}); res.code != 401 {
			t.Errorf("%s %s without a session: %d", r[0], r[1], res.code)
		}
		if res := kim.do(r[0], r[1], map[string]any{}); res.code != 403 {
			t.Errorf("%s %s as a member: %d, want 403", r[0], r[1], res.code)
		}
	}
	if res := sam.do("GET", "/api/admin/users", nil); res.code != 200 {
		t.Errorf("admin list: %d", res.code)
	}
	var me struct {
		IsAdmin bool `json:"isAdmin"`
	}
	sam.do("GET", "/api/me", nil).json(t, &me)
	if !me.IsAdmin {
		t.Error("/api/me does not say the admin is an admin")
	}
	kim.do("GET", "/api/me", nil).json(t, &me)
	if me.IsAdmin {
		t.Error("/api/me says a member is an admin")
	}
}

func TestAdminSeesPeopleAndTheirFootprint(t *testing.T) {
	e := newEnv(t)
	sam, kim := e.signInAdmin("sam"), e.signIn("kim")
	kim.newList("Kim's list")
	if err := testStore.SaveSubscription(context.Background(), kim.user.ID, "https://push.example/k", "a", "b", "phone", "test"); err != nil {
		t.Fatal(err)
	}
	var out adminUsers
	sam.do("GET", "/api/admin/users", nil).json(t, &out)
	if len(out.Users) != 2 {
		t.Fatalf("users: %+v", out.Users)
	}
	var k store.AdminUser
	for _, u := range out.Users {
		if u.Username == "kim" {
			k = u
		}
	}
	if k.Sessions != 1 || k.Devices != 1 || k.Lists != 1 || k.Disabled || k.IsAdmin {
		t.Fatalf("kim = %+v", k)
	}
}

func TestRevokingSomeoneCutsThemOffAtOnce(t *testing.T) {
	e := newEnv(t)
	sam, kim := e.signInAdmin("sam"), e.signIn("kim")
	if err := testStore.SaveSubscription(context.Background(), kim.user.ID, "https://push.example/k", "a", "b", "phone", "test"); err != nil {
		t.Fatal(err)
	}
	if r := kim.do("GET", "/api/me", nil); r.code != 200 {
		t.Fatalf("kim before: %d", r.code)
	}

	if r := sam.do("POST", "/api/admin/users/"+kim.user.ID+"/revoke", nil); r.code != 204 {
		t.Fatalf("revoke: %d %s", r.code, r.body)
	}
	if r := kim.do("GET", "/api/me", nil); r.code != 401 {
		t.Fatalf("kim still signed in after being revoked: %d", r.code)
	}
	subs, _ := testStore.Subscriptions(context.Background(), kim.user.ID)
	if len(subs) != 0 {
		t.Fatal("a revoked person still receives notifications on their devices")
	}
	var out adminUsers
	sam.do("GET", "/api/admin/users", nil).json(t, &out)
	for _, u := range out.Users {
		if u.Username == "kim" && (!u.Disabled || u.Sessions != 0 || u.Devices != 0) {
			t.Fatalf("kim after revoke: %+v", u)
		}
	}

	if r := sam.do("POST", "/api/admin/users/"+kim.user.ID+"/restore", nil); r.code != 204 {
		t.Fatalf("restore: %d", r.code)
	}
	sam.do("GET", "/api/admin/users", nil).json(t, &out)
	for _, u := range out.Users {
		if u.Username == "kim" && u.Disabled {
			t.Fatal("still disabled after restore")
		}
	}
}

func TestAdminGuardrails(t *testing.T) {
	e := newEnv(t)
	sam := e.signInAdmin("sam")
	if r := sam.do("POST", "/api/admin/users/"+sam.user.ID+"/revoke", nil); r.code != 400 {
		t.Errorf("revoking yourself: %d, want 400 (an admin must not lock themselves out)", r.code)
	}
	if r := sam.do("POST", "/api/admin/users/"+newID()+"/revoke", nil); r.code != 404 {
		t.Errorf("unknown user: %d", r.code)
	}
	if r := sam.do("POST", "/api/admin/users/not-a-uuid/revoke", nil); r.code != 400 {
		t.Errorf("bad id: %d", r.code)
	}
	if r := sam.do("POST", "/api/admin/users/"+newID()+"/restore", nil); r.code != 404 {
		t.Errorf("restore unknown: %d", r.code)
	}
	_ = strings.TrimSpace
	_ = time.Now
}

func TestAdminSeesWhenAndOnWhatSomeoneLastUsedTheApp(t *testing.T) {
	e := newEnv(t)
	sam, kim, lee := e.signInAdmin("sam"), e.signIn("kim"), e.signIn("lee")
	if _, err := rawDB.Exec(`UPDATE sessions SET user_agent=$2, last_seen=now() - interval '3 days' WHERE user_id=$1`, kim.user.ID,
		"Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Mobile Safari/537.36"); err != nil {
		t.Fatal(err)
	}
	if _, err := rawDB.Exec(`INSERT INTO user_settings(user_id, push_enabled) VALUES($1, false) ON CONFLICT (user_id) DO UPDATE SET push_enabled=false`, lee.user.ID); err != nil {
		t.Fatal(err)
	}
	if err := testStore.SaveSubscription(context.Background(), kim.user.ID, "https://push.example/k", "a", "b", "phone", "test"); err != nil {
		t.Fatal(err)
	}
	var out adminUsers
	sam.do("GET", "/api/admin/users", nil).json(t, &out)
	by := map[string]store.AdminUser{}
	for _, u := range out.Users {
		by[u.Username] = u
	}
	k, l := by["kim"], by["lee"]
	if k.LastSeenAt == nil || time.Since(*k.LastSeenAt) < 71*time.Hour || time.Since(*k.LastSeenAt) > 73*time.Hour {
		t.Errorf("kim last seen = %v, want about three days ago", k.LastSeenAt)
	}
	if len(k.Platforms) != 1 || k.Platforms[0] != "Android · Chrome" {
		t.Errorf("kim platforms = %v", k.Platforms)
	}
	if !k.NotificationsOn || k.Devices != 1 {
		t.Errorf("kim notifications: on=%v devices=%d", k.NotificationsOn, k.Devices)
	}
	if l.NotificationsOn || l.Devices != 0 {
		t.Errorf("lee turned notifications off and has no device: %+v", l)
	}
	if k.CreatedAt.IsZero() {
		t.Error("no joined date")
	}
	if k.Platforms == nil || by["sam"].Platforms == nil {
		t.Error("platforms must be a list, never null")
	}
}

func TestAdminSeesSomeoneWhoNeverSignedInAndOneWhoseSessionEnded(t *testing.T) {
	e := newEnv(t)
	sam, kim := e.signInAdmin("sam"), e.signIn("kim")
	if _, err := rawDB.Exec(`UPDATE sessions SET expires_at = now() - interval '1 day', last_seen = now() - interval '40 days' WHERE user_id=$1`, kim.user.ID); err != nil {
		t.Fatal(err)
	}
	var out adminUsers
	sam.do("GET", "/api/admin/users", nil).json(t, &out)
	for _, u := range out.Users {
		if u.Username != "kim" {
			continue
		}
		if u.Sessions != 0 || len(u.Platforms) != 0 {
			t.Errorf("an ended session still counts: %+v", u)
		}
		if u.LastSeenAt == nil {
			t.Error("the last time kim was seen is still known after the session ended")
		}
	}
}
