package main

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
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
