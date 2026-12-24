package main

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"todone-web-api/internal/auth"
)

func TestHealthcheck(t *testing.T) {
	status := http.StatusOK
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			t.Errorf("asked %s", r.URL.Path)
		}
		w.WriteHeader(status)
	}))
	defer ts.Close()
	_, port, _ := net.SplitHostPort(ts.Listener.Addr().String())
	if rc := healthcheck(":" + port); rc != 0 {
		t.Fatalf("a healthy server: %d", rc)
	}
	if rc := healthcheck("0.0.0.0:" + port); rc != 0 {
		t.Fatalf("0.0.0.0: %d", rc)
	}
	status = http.StatusServiceUnavailable
	if rc := healthcheck(":" + port); rc != 1 {
		t.Fatalf("an unwell server: %d", rc)
	}
	ts.Close()
	if rc := healthcheck(":" + port); rc != 1 {
		t.Fatalf("nothing listening: %d", rc)
	}
	if rc := healthcheck("nonsense"); rc != 1 {
		t.Fatalf("bad address: %d", rc)
	}
}

func settings(kv map[string]string) func(string) string {
	return func(k string) string { return kv[k] }
}

func TestGroupsDefaultAndCanBeSet(t *testing.T) {
	a, b := groupSettings(settings(nil))
	if a != "todone" || b != "todone-admin" {
		t.Fatalf("defaults: %q %q", a, b)
	}
	a, b = groupSettings(settings(map[string]string{"ACCESS_GROUP": "family", "ADMIN_GROUP": "parents"}))
	if a != "family" || b != "parents" {
		t.Fatalf("set: %q %q", a, b)
	}
	// Setting one leaves the other at its default, and an empty value (a blank line in .env) means "not set".
	a, b = groupSettings(settings(map[string]string{"ACCESS_GROUP": "family", "ADMIN_GROUP": ""}))
	if a != "family" || b != "todone-admin" {
		t.Fatalf("one set, one blank: %q %q", a, b)
	}
}

func TestOIDCSettingsReachTheAuthConfig(t *testing.T) {
	cfg, err := authConfig(settings(map[string]string{"OIDC_ISSUER": "https://id.example", "OIDC_CLIENT_SECRET": "s",
		"ACCESS_GROUP": "family", "ADMIN_GROUP": "parents", "OIDC_CLIENT_ID": "app"}), "https://todo.example", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Local || cfg.Issuer != "https://id.example" || cfg.ClientID != "app" || cfg.ClientSecret != "s" ||
		cfg.UserGroup != "family" || cfg.AdminGroup != "parents" || cfg.BaseURL != "https://todo.example" || cfg.SessionTTL != time.Hour {
		t.Fatalf("%+v", cfg)
	}
	// With nothing else said, oidc is the mode, the client is "todone" and the groups are the defaults.
	cfg, err = authConfig(settings(map[string]string{"OIDC_ISSUER": "i", "OIDC_CLIENT_SECRET": "s"}), "b", 0)
	if err != nil || cfg.ClientID != "todone" || cfg.UserGroup != "todone" || cfg.AdminGroup != "todone-admin" {
		t.Fatalf("%+v %v", cfg, err)
	}
}

func TestOIDCNeedsItsProviderSettings(t *testing.T) {
	for name, kv := range map[string]map[string]string{
		"nothing":   {},
		"no secret": {"OIDC_ISSUER": "i"},
		"no issuer": {"OIDC_CLIENT_SECRET": "s"},
		"explicit":  {"AUTH_MODE": "oidc"},
	} {
		if _, err := authConfig(settings(kv), "b", 0); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestLocalSettings(t *testing.T) {
	cfg, err := authConfig(settings(map[string]string{"AUTH_MODE": "local"}), "b", 0)
	if err != nil || !cfg.Local || cfg.AllowSignup || cfg.TrustProxy || cfg.Issuer != "" || cfg.UserGroup != "" || cfg.AdminGroup != "" {
		t.Fatalf("defaults: %+v %v", cfg, err)
	}
	cfg, err = authConfig(settings(map[string]string{"AUTH_MODE": "local", "ALLOW_SIGNUP": "true", "TRUST_PROXY": "true"}), "b", 0)
	if err != nil || !cfg.AllowSignup || !cfg.TrustProxy {
		t.Fatalf("set: %+v %v", cfg, err)
	}
	// Only the word "true" turns these on.
	cfg, _ = authConfig(settings(map[string]string{"AUTH_MODE": "local", "ALLOW_SIGNUP": "yes", "TRUST_PROXY": "1"}), "b", 0)
	if cfg.AllowSignup || cfg.TrustProxy {
		t.Fatalf("a loose value turned something on: %+v", cfg)
	}
}

func TestUnknownAuthModeIsRefused(t *testing.T) {
	if _, err := authConfig(settings(map[string]string{"AUTH_MODE": "ldap"}), "b", 0); err == nil {
		t.Fatal("accepted an unknown mode")
	}
}

func TestOnlyUnfixableFirstRunProblemsStopTheServer(t *testing.T) {
	if firstRunIsFatal(nil) {
		t.Fatal("no error stops the server")
	}
	if firstRunIsFatal(fmt.Errorf("%w: \"admin\" is taken", auth.ErrAdminNameTaken)) {
		t.Fatal("a taken admin name stops the server, which then restarts into the same message for ever")
	}
	if !firstRunIsFatal(errors.New("database is down")) || !firstRunIsFatal(errors.New("ADMIN_USER \"bad name\" is not a valid username")) {
		t.Fatal("a real failure was ignored")
	}
}

func TestAttachmentSettings(t *testing.T) {
	dir := t.TempDir()
	// asked for a folder: used, with the defaults
	s, note, err := attachmentSettings(settings(map[string]string{"ATTACHMENTS_DIR": dir}))
	if err != nil || note != "" || s.Blobs == nil || s.Blobs.Dir() != dir || s.MaxBytes != 25<<20 || s.MaxPerTask != 5 {
		t.Fatalf("defaults: %+v %q %v", s, note, err)
	}
	// the limits can be set
	s, _, err = attachmentSettings(settings(map[string]string{"ATTACHMENTS_DIR": dir, "ATTACHMENT_MAX_MB": "100", "ATTACHMENT_MAX_PER_TASK": "9"}))
	if err != nil || s.MaxBytes != 100<<20 || s.MaxPerTask != 9 {
		t.Fatalf("limits: %+v %v", s, err)
	}
	// nonsense limits stop the server rather than being ignored
	for _, bad := range []map[string]string{
		{"ATTACHMENT_MAX_MB": "lots"}, {"ATTACHMENT_MAX_MB": "0"}, {"ATTACHMENT_MAX_MB": "5000"},
		{"ATTACHMENT_MAX_PER_TASK": "0"}, {"ATTACHMENT_MAX_PER_TASK": "many"}, {"ATTACHMENT_MAX_PER_TASK": "101"},
	} {
		bad["ATTACHMENTS_DIR"] = dir
		if _, _, err := attachmentSettings(settings(bad)); err == nil {
			t.Errorf("%v was accepted", bad)
		}
	}
	// switched off
	if s, note, err := attachmentSettings(settings(map[string]string{"ATTACHMENTS": "off", "ATTACHMENTS_DIR": dir})); err != nil || s.Blobs != nil || note == "" {
		t.Fatalf("off: %+v %q %v", s, note, err)
	}
	// a folder that was asked for and cannot be used is an error; the default one that cannot be is only a note, so a
	// server with no volume still starts
	file := dir + "/afile"
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := attachmentSettings(settings(map[string]string{"ATTACHMENTS_DIR": file + "/sub"})); err == nil {
		t.Error("a folder that cannot be used was accepted")
	}
	if defaultAttachmentsDir == "/data/attachments" {
		if _, err := os.Stat("/data"); err != nil { // only where /data is not there to be written
			s, note, err := attachmentSettings(settings(nil))
			if err != nil || s.Blobs != nil || note == "" {
				t.Fatalf("no volume: %+v %q %v", s, note, err)
			}
		}
	}
}

func TestMealieSettings(t *testing.T) {
	if c, err := mealieSettings(settings(nil)); c != nil || err != nil {
		t.Fatalf("with nothing set the feature is off, quietly: %v %v", c, err)
	}
	if c, err := mealieSettings(settings(map[string]string{"MEALIE_URL": "https://mealie.example.com", "MEALIE_TOKEN": "t"})); c == nil || err != nil {
		t.Fatalf("both set: %v %v", c, err)
	}
	for _, bad := range []map[string]string{
		{"MEALIE_URL": "https://mealie.example.com"}, // a token forgotten
		{"MEALIE_TOKEN": "t"},                        // an address forgotten
		{"MEALIE_URL": "not a url", "MEALIE_TOKEN": "t"},
	} {
		if _, err := mealieSettings(settings(bad)); err == nil {
			t.Errorf("%v was accepted", bad)
		}
	}
}
