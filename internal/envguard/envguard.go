// Package envguard stops two ToDone environments from being mixed up, for someone who runs a real instance and a
// "dev" copy to try new work on. The two are told apart by settings in a manifest, and a copy and paste slip there
// (dev pointed at the real database, or production at the dev one) is the realistic way real data gets touched by
// mistake. So the server refuses to start unless the settings agree with the environment it says it is.
//
// It costs nothing to someone with one instance: with APP_ENV unset, the only rule that applies is that production's
// database does not end in _dev. The other rules compare against the OTHER environment's settings, which are given
// in ENVGUARD_PROD_* (for a dev instance) or ENVGUARD_DEV_* (for production); without them there is nothing to
// compare and those rules are skipped.
package envguard

import (
	"fmt"
	"net/url"
	"strings"
)

const (
	Prod = "prod"
	Dev  = "dev"
)

// Other is what the other environment uses: for a dev instance, production's values; for production, dev's. Any of it
// may be empty, which skips that comparison.
type Other struct {
	BaseURL     string
	ClientID    string
	AccessGroup string
	AdminGroup  string
}

// Settings are the values that tie a running server to an environment.
type Settings struct {
	Env         string // "", "prod" or "dev"; empty means prod
	Database    string // PGDATABASE
	BaseURL     string
	ClientID    string // the OIDC client
	AccessGroup string
	AdminGroup  string
	Other       Other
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

// sameHost says whether two web addresses name the same host, ignoring case and path.
func sameHost(a, b string) bool {
	host := func(v string) string {
		if u, err := url.Parse(v); err == nil {
			return strings.ToLower(u.Hostname())
		}
		return ""
	}
	return host(a) != "" && host(a) == host(b)
}

// Check returns nil when the settings fit the environment, or one plain sentence saying what is wrong.
func Check(s Settings) error {
	switch Name(s.Env) {
	case Dev:
		switch {
		case !strings.HasSuffix(s.Database, "_dev"):
			return fmt.Errorf("APP_ENV=dev needs a database whose name ends in _dev, not %q: refusing to touch a database that might be production's", s.Database)
		case strings.TrimSpace(s.BaseURL) == "" || sameHost(s.BaseURL, s.Other.BaseURL):
			return fmt.Errorf("APP_ENV=dev must not use the production address (BASE_URL %q)", s.BaseURL)
		case s.ClientID == "" || (s.Other.ClientID != "" && s.ClientID == s.Other.ClientID):
			return fmt.Errorf("APP_ENV=dev must use its own sign-in client, not %q", s.ClientID)
		case (s.Other.AccessGroup != "" && s.AccessGroup == s.Other.AccessGroup) || (s.Other.AdminGroup != "" && s.AdminGroup == s.Other.AdminGroup):
			return fmt.Errorf("APP_ENV=dev must use its own LDAP groups, not production's (%q / %q)", s.AccessGroup, s.AdminGroup)
		}
		return nil
	case Prod:
		switch {
		case strings.HasSuffix(s.Database, "_dev"):
			return fmt.Errorf("this is production but the database is %q: refusing to run production on the dev database", s.Database)
		case sameHost(s.BaseURL, s.Other.BaseURL):
			return fmt.Errorf("this is production but BASE_URL is %q: refusing to run production on the dev address", s.BaseURL)
		case s.Other.ClientID != "" && s.ClientID == s.Other.ClientID:
			return fmt.Errorf("this is production but the sign-in client is %q, the dev one", s.ClientID)
		}
		return nil
	default:
		return fmt.Errorf("APP_ENV must be prod or dev, not %q", s.Env)
	}
}
