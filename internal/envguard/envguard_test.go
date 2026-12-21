package envguard

import (
	"strings"
	"testing"
)

// Each is given the other's values to compare against, as the ENVGUARD_* settings do.
var prodVals = Other{BaseURL: "https://todone.example.org", ClientID: "todone", AccessGroup: "App-ToDone", AdminGroup: "App-ToDone-Admin"}
var devVals = Other{BaseURL: "https://todone-dev.example.org", ClientID: "todone-dev", AccessGroup: "App-ToDone-Dev", AdminGroup: "App-ToDone-Dev-Admin"}
var prodOK = Settings{Database: "todone", BaseURL: prodVals.BaseURL, ClientID: "todone", AccessGroup: "App-ToDone", AdminGroup: "App-ToDone-Admin", Other: devVals}
var devOK = Settings{Env: "dev", Database: "todone_dev", BaseURL: devVals.BaseURL, ClientID: "todone-dev", AccessGroup: "App-ToDone-Dev", AdminGroup: "App-ToDone-Dev-Admin", Other: prodVals}

func with(s Settings, f func(*Settings)) Settings { f(&s); return s }

func TestAgreeingSettingsAreAccepted(t *testing.T) {
	for name, s := range map[string]Settings{
		"production, env unset":    prodOK,
		"production, env spelled":  with(prodOK, func(s *Settings) { s.Env = "prod" }),
		"production, no client id": with(prodOK, func(s *Settings) { s.ClientID = "" }), // main defaults it to "todone"
		"dev":                      devOK,
	} {
		if err := Check(s); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestMixedUpSettingsAreRefused(t *testing.T) {
	cases := []struct {
		name string
		s    Settings
		want string
	}{
		{"dev on the production database", with(devOK, func(s *Settings) { s.Database = "todone" }), "_dev"},
		{"dev on a lookalike database", with(devOK, func(s *Settings) { s.Database = "todone_dev_old" }), "_dev"},
		{"dev on the production address", with(devOK, func(s *Settings) { s.BaseURL = "https://todone.example.org" }), "production address"},
		{"dev on the production address, shouted", with(devOK, func(s *Settings) { s.BaseURL = "https://TODONE.example.org/" }), "production address"},
		{"dev with no address", with(devOK, func(s *Settings) { s.BaseURL = "" }), "production address"},
		{"dev on the production client", with(devOK, func(s *Settings) { s.ClientID = "todone" }), "own sign-in client"},
		{"dev with no client", with(devOK, func(s *Settings) { s.ClientID = "" }), "own sign-in client"},
		{"dev on the production users group", with(devOK, func(s *Settings) { s.AccessGroup = "App-ToDone" }), "LDAP groups"},
		{"dev on the production admin group", with(devOK, func(s *Settings) { s.AdminGroup = "App-ToDone-Admin" }), "LDAP groups"},
		{"production on the dev database", with(prodOK, func(s *Settings) { s.Database = "todone_dev" }), "dev database"},
		{"production on the dev address", with(prodOK, func(s *Settings) { s.BaseURL = "https://todone-dev.example.org" }), "dev address"},
		{"production on the dev client", with(prodOK, func(s *Settings) { s.ClientID = "todone-dev" }), "dev one"},
		{"an unknown environment", with(prodOK, func(s *Settings) { s.Env = "staging" }), "prod or dev"},
	}
	for _, c := range cases {
		err := Check(c.s)
		if err == nil {
			t.Errorf("%s: accepted", c.name)
		} else if !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %q does not mention %q", c.name, err, c.want)
		}
	}
}

func TestNames(t *testing.T) {
	if Name("") != Prod || Name("dev") != Dev || IsDev("") || !IsDev("dev") {
		t.Fatal("environment naming is wrong")
	}
}
