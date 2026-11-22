// Package envguard stops the two ToDone environments from being mixed up. The family's phones run the production
// instance; "dev" is a copy to try new work on. The two are told apart by settings in a manifest, and a copy and
// paste slip there (dev pointed at the real database, or production at the dev one) is the realistic way real data
// gets touched by mistake. So the server refuses to start unless the settings agree with the environment it says it is.
package envguard

import (
	"fmt"
	"net/url"
	"strings"
)

const (
	Prod = "prod"
	Dev  = "dev"

	// What production uses; dev must never be pointed at any of these.
	prodHost        = "todone.example.org"
	prodClientID    = "todone"
	prodAccessGroup = "App-ToDone"
	prodAdminGroup  = "App-ToDone-Admin"
)

// Settings are the values that tie a running server to an environment.
type Settings struct {
	Env         string // "", "prod" or "dev"; empty means prod
	Database    string // PGDATABASE
	BaseURL     string
	ClientID    string // the OIDC client
	AccessGroup string
	AdminGroup  string
}

// Name is the environment, with the empty default spelled out.
func Name(env string) string {
	if env == "" {
		return Prod
	}
	return env
}

// IsDev says whether this is the dev environment.
func IsDev(env string) bool { return Name(env) == Dev }

// Check returns nil when the settings fit the environment, or one plain sentence saying what is wrong.
func Check(s Settings) error {
	host := ""
	if u, err := url.Parse(s.BaseURL); err == nil {
		host = strings.ToLower(u.Hostname())
	}
	switch Name(s.Env) {
	case Dev:
		switch {
		case !strings.HasSuffix(s.Database, "_dev"):
			return fmt.Errorf("APP_ENV=dev needs a database whose name ends in _dev, not %q: refusing to touch a database that might be production's", s.Database)
		case host == "" || host == prodHost:
			return fmt.Errorf("APP_ENV=dev must not use the production address (BASE_URL %q)", s.BaseURL)
		case s.ClientID == "" || s.ClientID == prodClientID:
			return fmt.Errorf("APP_ENV=dev must use its own sign-in client, not %q", s.ClientID)
		case s.AccessGroup == prodAccessGroup || s.AdminGroup == prodAdminGroup:
			return fmt.Errorf("APP_ENV=dev must use its own LDAP groups, not production's (%q / %q)", s.AccessGroup, s.AdminGroup)
		}
		return nil
	case Prod:
		switch {
		case strings.HasSuffix(s.Database, "_dev"):
			return fmt.Errorf("this is production but the database is %q: refusing to run production on the dev database", s.Database)
		case strings.Contains(host, "-dev"):
			return fmt.Errorf("this is production but BASE_URL is %q: refusing to run production on the dev address", s.BaseURL)
		case s.ClientID != "" && s.ClientID != prodClientID:
			return fmt.Errorf("this is production but the sign-in client is %q, not %q", s.ClientID, prodClientID)
		}
		return nil
	default:
		return fmt.Errorf("APP_ENV must be prod or dev, not %q", s.Env)
	}
}
