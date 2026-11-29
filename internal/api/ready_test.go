package api

import (
	"testing"
	"time"

	"todone-web-api/internal/reminders"
	"todone-web-api/internal/store"
)

func TestReadyzSaysWhetherTheServerCanDoItsJob(t *testing.T) {
	e := newEnv(t)
	check := func(code int, body string) {
		t.Helper()
		if r := e.raw("", "GET", "/readyz", nil); r.code != code || string(r.body) != body {
			t.Errorf("/readyz: %d %q, want %d %q", r.code, r.body, code, body)
		}
	}
	check(200, "ready") // without push configured, only the database matters
	e.srv.SetReminderHealth(reminders.NewHealth(time.Now()))
	check(200, "ready")
	e.srv.SetReminderHealth(reminders.NewHealth(time.Now().Add(-time.Hour)))
	check(503, "not ready: reminders")
	dsn, _ := testDSN()
	dead, err := store.Open(dsn + " search_path=" + testSchema)
	if err != nil {
		t.Fatal(err)
	}
	dead.Close()
	live := e.srv.store
	e.srv.store = dead
	e.srv.SetReminderHealth(nil)
	check(503, "not ready: database")
	e.srv.store = live
	if r := e.raw("", "GET", "/healthz", nil); r.code != 200 {
		t.Errorf("/healthz must stay up so the pod is not restarted: %d", r.code)
	}
}
