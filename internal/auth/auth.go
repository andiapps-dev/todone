// Package auth signs people in through Authelia (OpenID Connect, authorization
// code flow with PKCE) and then keeps ToDone's own long-lived session.
//
// Authelia's tokens last 1h/90m, which would log the family out of a PWA
// constantly, so the OIDC login is used once to establish identity and the app
// issues its own opaque, revocable session cookie. API calls without a valid
// session get a plain 401 JSON response (never a redirect), which is what a
// service worker's fetch needs.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"todone-web-api/internal/store"
)

const (
	SessionCookie = "todone_session"
	loginCookie   = "todone_login"
	loginTTL      = 10 * time.Minute
)

type Config struct {
	Issuer       string // e.g. the Authelia base URL
	ClientID     string
	ClientSecret string
	BaseURL      string // public URL of this app, e.g. https://todone.example.org
	SessionTTL   time.Duration
	// HTTPClient is used to reach the provider (tests point it at a fake one).
	HTTPClient *http.Client

	// UserGroup is the LDAP group whose members may use the app; AdminGroup's
	// members are admins (and may use it too). With UserGroup empty there is no
	// group check (development and tests).
	UserGroup  string
	AdminGroup string

	// MaxPendingLogins bounds sign-ins that have been started but not finished
	// (0 = 5000). /auth/login needs no session, so without a bound anyone on the
	// internet could grow this table until the pod runs out of memory.
	MaxPendingLogins int

	// Local turns on sign-in with a username and password that ToDone keeps itself (AUTH_MODE=local), in place of
	// the identity provider above; Issuer, ClientID, ClientSecret and the groups are then unused. AllowSignup lets
	// a stranger make an account; with it off (the default) people are added by an admin. TrustProxy believes the
	// X-Forwarded-For header the proxy in front sets, for telling people apart when throttling guesses.
	Local, AllowSignup, TrustProxy bool
}

// Users is the slice of the store that auth needs.
type Users interface {
	UpsertUserAccess(ctx context.Context, sub, username, displayName string, groups []string, isAdmin bool) (store.User, error)
	DenyAccess(ctx context.Context, sub string) error
	CreateSession(ctx context.Context, userID, userAgent string, ttl time.Duration) (string, error)
	SessionUser(ctx context.Context, token string, ttl time.Duration) (store.User, error)
	DeleteSession(ctx context.Context, token string) error
	TokenUser(ctx context.Context, token string) (store.User, error)
	KeyUser(ctx context.Context, token string) (store.User, store.KeyInfo, error)
}

type pending struct {
	nonce, verifier, returnTo string
	expires                   time.Time
}

type Auth struct {
	cfg    Config
	users  Users
	secure bool

	local *local // nil unless Config.Local

	mu       sync.Mutex
	provider *oidc.Provider
	pending  map[string]pending
}

func New(cfg Config, users Users) (*Auth, error) {
	u, err := url.Parse(cfg.BaseURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, fmt.Errorf("BASE_URL must be an absolute http(s) URL, got %q", cfg.BaseURL)
	}
	if cfg.MaxPendingLogins <= 0 {
		cfg.MaxPendingLogins = 5000
	}
	if cfg.SessionTTL <= 0 {
		cfg.SessionTTL = DefaultSessionTTL
	}
	a := &Auth{cfg: cfg, users: users, secure: u.Scheme == "https", pending: map[string]pending{}}
	if cfg.Local {
		if a.local, err = newLocal(cfg, users); err != nil {
			return nil, err
		}
	}
	return a, nil
}

func (a *Auth) ttl() time.Duration { return a.cfg.SessionTTL }

// DefaultSessionTTL is how long a sign-in lasts without being used.
const DefaultSessionTTL = 60 * 24 * time.Hour

// cookieAge is how long the browser is asked to keep the session cookie: the
// longest browsers allow. It is not what ends a session (the server does), and it
// is set again each time the app starts (Renew), so using the app keeps it.
const cookieAge = 400 * 24 * time.Hour

func (a *Auth) setSession(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{Name: SessionCookie, Value: token, Path: "/", MaxAge: int(cookieAge.Seconds()),
		HttpOnly: true, Secure: a.secure, SameSite: http.SameSiteLaxMode})
}

// Renew sends the request's session cookie again, with a fresh lifetime. Call it
// only behind Require.
func (a *Auth) Renew(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(SessionCookie); err == nil && c.Value != "" {
		a.setSession(w, c.Value)
	}
}

func (a *Auth) ctx(r *http.Request) context.Context {
	ctx := r.Context()
	if a.cfg.HTTPClient != nil {
		ctx = oidc.ClientContext(ctx, a.cfg.HTTPClient)
	}
	return ctx
}

// oauth lazily discovers the provider, so a briefly unreachable Authelia at
// start-up does not crash-loop the pod; login simply retries next time.
func (a *Auth) oauth(ctx context.Context) (*oauth2.Config, *oidc.Provider, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.provider == nil {
		p, err := oidc.NewProvider(ctx, a.cfg.Issuer)
		if err != nil {
			return nil, nil, fmt.Errorf("contacting the identity provider: %w", err)
		}
		a.provider = p
	}
	return &oauth2.Config{
		ClientID:     a.cfg.ClientID,
		ClientSecret: a.cfg.ClientSecret,
		Endpoint:     a.provider.Endpoint(),
		RedirectURL:  strings.TrimRight(a.cfg.BaseURL, "/") + "/auth/callback",
		Scopes:       []string{oidc.ScopeOpenID, "profile", "email", "groups"},
	}, a.provider, nil
}

func random(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// safeReturn only ever allows a local path: anything else would be an open
// redirect after login.
func safeReturn(s string) string {
	if s == "" || !strings.HasPrefix(s, "/") || strings.HasPrefix(s, "//") || strings.HasPrefix(s, "/\\") || strings.ContainsAny(s, "\r\n") {
		return "/"
	}
	return s
}

// putPending records a started sign-in. When the table is full (see
// Config.MaxPendingLogins) the oldest unfinished one makes way: refusing new ones
// instead would let anyone on the internet stop everybody signing in by starting
// sign-ins and leaving them.
func (a *Auth) putPending(state string, p pending) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.pending) >= a.cfg.MaxPendingLogins { // only sweep when we would refuse
		now := time.Now()
		for k, v := range a.pending { // expire abandoned logins
			if now.After(v.expires) {
				delete(a.pending, k)
			}
		}
		for len(a.pending) >= a.cfg.MaxPendingLogins {
			oldest := ""
			for k, v := range a.pending {
				if oldest == "" || v.expires.Before(a.pending[oldest].expires) {
					oldest = k
				}
			}
			delete(a.pending, oldest)
		}
	}
	a.pending[state] = p
}

// PendingLogins is how many sign-ins have been started and not finished.
func (a *Auth) PendingLogins() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.pending)
}

func (a *Auth) takePending(state string) (pending, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	p, ok := a.pending[state]
	delete(a.pending, state) // one-time: a replayed callback finds nothing
	if !ok || time.Now().After(p.expires) {
		return pending{}, false
	}
	return p, true
}

// Login starts the flow: GET /auth/login[?return=/path]
func (a *Auth) Login(w http.ResponseWriter, r *http.Request) {
	if a.local != nil {
		a.localLogin(w, r)
		return
	}
	oc, _, err := a.oauth(a.ctx(r))
	if err != nil {
		slog.Error("oidc discovery", "err", err)
		http.Error(w, "The sign-in service is unavailable right now. Try again shortly.", http.StatusBadGateway)
		return
	}
	state, nonce, verifier := random(24), random(24), oauth2.GenerateVerifier()
	a.putPending(state, pending{nonce: nonce, verifier: verifier, returnTo: safeReturn(r.URL.Query().Get("return")), expires: time.Now().Add(loginTTL)})

	// Bind the flow to this browser: otherwise an attacker could start a login
	// and trick a victim's browser into completing it (login CSRF).
	http.SetCookie(w, &http.Cookie{Name: loginCookie, Value: state, Path: "/auth", MaxAge: int(loginTTL.Seconds()),
		HttpOnly: true, Secure: a.secure, SameSite: http.SameSiteLaxMode})
	http.Redirect(w, r, oc.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier)), http.StatusFound)
}

var oauthErrorCode = regexp.MustCompile(`^(invalid_request|unauthorized_client|access_denied|unsupported_response_type|invalid_scope|server_error|temporarily_unavailable|login_required|consent_required|interaction_required|account_selection_required)$`)

func fail(w http.ResponseWriter, code int, msg string) { http.Error(w, msg, code) }

// Callback completes the flow: GET /auth/callback?code=...&state=...
func (a *Auth) Callback(w http.ResponseWriter, r *http.Request) {
	if a.local != nil {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	if e := q.Get("error"); e != "" {
		// The text comes from the URL, so anyone can put words in our mouth by
		// sending someone a link. Only repeat a real OAuth error code.
		if !oauthErrorCode.MatchString(e) {
			e = "unknown_error"
		}
		fail(w, http.StatusBadRequest, "Sign-in was refused: "+e)
		return
	}
	state, code := q.Get("state"), q.Get("code")
	c, err := r.Cookie(loginCookie)
	if err != nil || state == "" || subtle.ConstantTimeCompare([]byte(c.Value), []byte(state)) != 1 {
		fail(w, http.StatusBadRequest, "This sign-in was not started in this browser. Please try again.")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: loginCookie, Value: "", Path: "/auth", MaxAge: -1, HttpOnly: true, Secure: a.secure, SameSite: http.SameSiteLaxMode})
	p, ok := a.takePending(state)
	if !ok || code == "" {
		fail(w, http.StatusBadRequest, "This sign-in expired or was already used. Please try again.")
		return
	}

	ctx := a.ctx(r)
	oc, provider, err := a.oauth(ctx)
	if err != nil {
		fail(w, http.StatusBadGateway, "The sign-in service is unavailable right now.")
		return
	}
	tok, err := oc.Exchange(ctx, code, oauth2.VerifierOption(p.verifier))
	if err != nil {
		slog.Warn("oidc code exchange failed", "err", err)
		fail(w, http.StatusBadGateway, "Sign-in failed.")
		return
	}
	raw, _ := tok.Extra("id_token").(string)
	if raw == "" {
		fail(w, http.StatusBadGateway, "Sign-in failed: no identity returned.")
		return
	}
	// Verify checks signature, issuer, audience (our client id) and expiry.
	idt, err := provider.Verifier(&oidc.Config{ClientID: a.cfg.ClientID}).Verify(ctx, raw)
	if err != nil {
		slog.Warn("oidc id_token rejected", "err", err)
		fail(w, http.StatusBadGateway, "Sign-in failed: identity could not be verified.")
		return
	}
	if subtle.ConstantTimeCompare([]byte(idt.Nonce), []byte(p.nonce)) != 1 {
		fail(w, http.StatusBadGateway, "Sign-in failed: identity did not match this request.")
		return
	}
	type profile struct {
		Username string          `json:"preferred_username"`
		Name     string          `json:"name"`
		Groups   json.RawMessage `json:"groups"`
	}
	hasGroups := func(p profile) bool { return len(p.Groups) > 0 && string(p.Groups) != "null" }
	var claims profile
	if err := idt.Claims(&claims); err != nil {
		fail(w, http.StatusBadGateway, "Sign-in failed: identity could not be read.")
		return
	}
	// Authelia (and OIDC in general) may keep profile and group claims out of
	// the ID token and serve them from the userinfo endpoint instead. Ask there
	// when the token lacks the username, or the groups we need to decide access.
	if strings.TrimSpace(claims.Username) == "" || (a.gated() && !hasGroups(claims)) {
		ui, err := provider.UserInfo(ctx, oauth2.StaticTokenSource(tok))
		if err != nil {
			slog.Warn("oidc userinfo failed", "err", err)
			fail(w, http.StatusBadGateway, "Sign-in failed: could not read your profile.")
			return
		}
		// The spec requires the userinfo subject to equal the ID token's;
		// otherwise a profile for someone else could be spliced in.
		if ui.Subject != idt.Subject {
			slog.Warn("oidc userinfo subject mismatch")
			fail(w, http.StatusBadGateway, "Sign-in failed: profile did not match the identity.")
			return
		}
		var fromInfo profile
		if err := ui.Claims(&fromInfo); err != nil {
			fail(w, http.StatusBadGateway, "Sign-in failed: could not read your profile.")
			return
		}
		if strings.TrimSpace(claims.Username) == "" {
			claims.Username, claims.Name = fromInfo.Username, fromInfo.Name
		}
		if !hasGroups(claims) {
			claims.Groups = fromInfo.Groups
		}
	}
	if strings.TrimSpace(claims.Username) == "" {
		fail(w, http.StatusBadRequest, "Your account has no username, so ToDone cannot sign you in.")
		return
	}

	var groups []string
	if hasGroups(claims) {
		_ = json.Unmarshal(claims.Groups, &groups)
	}
	isAdmin := a.cfg.AdminGroup != "" && inGroup(groups, a.cfg.AdminGroup)
	// Group names are not secret, and "why am I not an admin" is otherwise unanswerable from the server's side.
	slog.Info("sign-in", "user", claims.Username, "groups", groups, "admin", isAdmin, "admin_group", a.cfg.AdminGroup)
	if a.gated() {
		// Fail closed: if the provider told us nothing about groups we cannot
		// tell a family member from a stranger, so nobody gets in.
		if !hasGroups(claims) {
			slog.Error("identity provider sent no groups claim; add the groups scope to the client")
			fail(w, http.StatusForbidden, "ToDone could not check which groups you belong to, so it cannot let you in. Please tell an admin.")
			return
		}
		if !isAdmin && !inGroup(groups, a.cfg.UserGroup) {
			// They may hold sessions from when they were still in the group.
			_ = a.users.DenyAccess(r.Context(), idt.Subject)
			fail(w, http.StatusForbidden, fmt.Sprintf("You're signed in to Authelia, but your account isn't allowed to use ToDone. Ask an admin to add you to the %s group.", a.cfg.UserGroup))
			return
		}
	}
	user, err := a.users.UpsertUserAccess(r.Context(), idt.Subject, claims.Username, claims.Name, groups, isAdmin)
	if err != nil {
		slog.Error("upsert user", "err", err)
		fail(w, http.StatusInternalServerError, "Could not create your account.")
		return
	}
	if user.Disabled {
		fail(w, http.StatusForbidden, "An admin has turned off your access to ToDone.")
		return
	}
	token, err := a.users.CreateSession(r.Context(), user.ID, r.UserAgent(), a.ttl())
	if err != nil {
		slog.Error("create session", "err", err)
		fail(w, http.StatusInternalServerError, "Could not start your session.")
		return
	}
	a.setSession(w, token)
	http.Redirect(w, r, p.returnTo, http.StatusFound)
}

// StillValid reports whether a session token still signs someone in. Long-lived
// connections use it to end themselves when the session is revoked or expires.
func (a *Auth) StillValid(ctx context.Context, token string) bool {
	if token == "" {
		return false
	}
	_, err := a.users.SessionUser(ctx, token, a.ttl())
	return err == nil
}

// Logout deletes the session server-side (so a stolen cookie dies too).
func (a *Auth) Logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(SessionCookie); err == nil {
		_ = a.users.DeleteSession(r.Context(), c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: SessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: a.secure, SameSite: http.SameSiteLaxMode})
	w.WriteHeader(http.StatusNoContent)
}

type ctxKey struct{}

// User returns the signed-in user from a request that passed Require.
func User(ctx context.Context) store.User {
	u, _ := ctx.Value(ctxKey{}).(store.User)
	return u
}

// Require lets a request through only with a valid session, otherwise a plain
// 401 JSON (never a redirect: a service worker's fetch cannot follow a login
// page and an expired session must be a clean, detectable signal).
func (a *Auth) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(SessionCookie)
		if err != nil || c.Value == "" {
			unauthorized(w)
			return
		}
		u, err := a.users.SessionUser(r.Context(), c.Value, a.ttl())
		if errors.Is(err, store.ErrNotFound) {
			unauthorized(w)
			return
		}
		if err != nil {
			slog.Error("session lookup", "err", err)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "internal error"})
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, u)))
	})
}

// RequirePage is Require for a page a person opens in the browser: with no valid session they are sent to sign in and
// then back to the page, instead of being shown a JSON 401. (Require stays a plain 401 for the app's own requests.)
func (a *Auth) RequirePage(next http.Handler) http.Handler {
	signedIn := a.Require(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(SessionCookie)
		if err != nil || c.Value == "" {
			a.toSignIn(w, r)
			return
		}
		if _, err := a.users.SessionUser(r.Context(), c.Value, a.ttl()); errors.Is(err, store.ErrNotFound) {
			a.toSignIn(w, r)
			return
		}
		signedIn.ServeHTTP(w, r)
	})
}

func (a *Auth) toSignIn(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/auth/login?return="+url.QueryEscape(r.URL.Path), http.StatusFound)
}

// BearerToken returns the capture token in an Authorization header, if any.
func BearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// RequireOrToken is Require for the endpoints an API key may use: it accepts either the browser's session cookie or
// "Authorization: Bearer tdn_...", and a key must hold `need` (see store.ScopeAllows). Keys work nowhere else
// (Require never looks at them), and a key never makes anyone an admin. A person signed in with the cookie is
// not limited by scopes: those limit keys.
func (a *Auth) RequireOrToken(need string, next http.Handler) http.Handler {
	viaCookie := a.Require(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := BearerToken(r)
		if tok == "" {
			viaCookie.ServeHTTP(w, r)
			return
		}
		u, key, err := a.users.KeyUser(r.Context(), tok)
		if errors.Is(err, store.ErrNotFound) {
			unauthorized(w)
			return
		}
		if errors.Is(err, store.ErrOwnerSignIn) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error(), "code": "owner_signin_required"})
			return
		}
		if err != nil {
			slog.Error("token lookup", "err", err)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "internal error"})
			return
		}
		if need != "" && !store.ScopeAllows(key.Scopes, need) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "this key does not have " + need + " access"})
			return
		}
		ctx := context.WithValue(r.Context(), ctxKey{}, u)
		ctx = context.WithValue(ctx, scopesKey{}, key)
		ctx = store.WithListScope(ctx, key.Lists) // a key limited to some lists reaches no others, wherever it asks
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

type scopesKey struct{}

// KeyScopes is what the API key that made this request may do, and whether it was made with a key at all.
func KeyScopes(ctx context.Context) ([]string, bool) {
	k, ok := ctx.Value(scopesKey{}).(store.KeyInfo)
	return k.Scopes, ok
}

// KeyLists is the lists the key that made this request is limited to; nil is every list the person can see.
func KeyLists(ctx context.Context) []string {
	k, _ := ctx.Value(scopesKey{}).(store.KeyInfo)
	return k.Lists
}

// KeyID is which API key made this request, and whether one did.
func KeyID(ctx context.Context) (int64, bool) {
	k, ok := ctx.Value(scopesKey{}).(store.KeyInfo)
	return k.ID, ok
}

func unauthorized(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": "not signed in"})
}

// gated reports whether sign-in is restricted to an LDAP group.
func (a *Auth) gated() bool { return a.cfg.UserGroup != "" }

func inGroup(groups []string, want string) bool {
	for _, g := range groups {
		if strings.EqualFold(strings.TrimSpace(g), want) {
			return true
		}
	}
	return false
}

// Issuer returns the configured identity provider URL.
func (a *Auth) Issuer() string { return a.cfg.Issuer }

// CookieDescription reports the attributes session cookies are issued with
// (for tests and diagnostics).
func (a *Auth) CookieDescription() string {
	c := &http.Cookie{Name: SessionCookie, Value: "x", Path: "/", HttpOnly: true, Secure: a.secure, SameSite: http.SameSiteLaxMode}
	return c.String()
}
