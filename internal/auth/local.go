package auth

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"todone-web-api/internal/store"
)

// Local sign-in: people with a username and password that ToDone keeps itself, for a server with no identity
// provider. It is the other half of Config.Local; the OIDC code above is untouched by it.

// InviteTTL is how long a link an admin hands out (or the server prints at first run) works.
const InviteTTL = 7 * 24 * time.Hour

const csrfCookie = "todone_csrf"

// LocalUsers is the slice of the store that local sign-in needs, on top of Users.
type LocalUsers interface {
	LocalUserByName(ctx context.Context, username string) (store.LocalUser, error)
	LocalUserByID(ctx context.Context, id string) (store.LocalUser, error)
	CreateLocalUser(ctx context.Context, username, displayName string, isAdmin bool) (store.User, error)
	SetPassword(ctx context.Context, userID, hash string) error
	MarkSignedIn(ctx context.Context, userID string) error
	CreateLink(ctx context.Context, userID, kind, createdBy string, ttl time.Duration) (string, error)
	LinkUser(ctx context.Context, secret string) (store.User, string, error)
	UseLink(ctx context.Context, secret, hash string) (store.User, error)
	HasLocalAdmin(ctx context.Context) (bool, error)
	SetLocalAdmin(ctx context.Context, userID string, admin bool) error
}

type local struct {
	users    LocalUsers
	byName   *throttle // tries per username, from anywhere: the ceiling on guessing one account from many addresses
	byPair   *throttle // tries per username from one address: the tight limit, which one address cannot spend for others
	byAddr   *throttle // tries per address
	signups  *throttle // sign-ups per address
	trustFwd bool
	warnFwd  sync.Once

	// known are username-and-address pairs that signed in properly lately. Such a person is not stopped by the
	// ceiling on a username, so strangers guessing at an account cannot lock its owner out from their usual place.
	knownMu sync.Mutex
	known   map[string]time.Time
}

const (
	knownFor = 30 * 24 * time.Hour
	knownMax = 10000
)

func (l *local) isKnown(pair string) bool {
	l.knownMu.Lock()
	defer l.knownMu.Unlock()
	until, ok := l.known[pair]
	if ok && time.Now().After(until) {
		delete(l.known, pair)
		return false
	}
	return ok
}

func (l *local) remember(pair string) {
	l.knownMu.Lock()
	defer l.knownMu.Unlock()
	if _, ok := l.known[pair]; !ok && len(l.known) >= knownMax {
		for k := range l.known { // full: any one makes way
			delete(l.known, k)
			break
		}
	}
	l.known[pair] = time.Now().Add(knownFor)
}

func newLocal(cfg Config, users Users) (*local, error) {
	lu, ok := users.(LocalUsers)
	if !ok {
		return nil, errors.New("local sign-in needs a store with local accounts")
	}
	return &local{users: lu, trustFwd: cfg.TrustProxy,
		byName: newThrottle(40, 15*time.Minute), byPair: newThrottle(8, 15*time.Minute), byAddr: newThrottle(60, 15*time.Minute),
		signups: newThrottle(10, time.Hour), known: map[string]time.Time{}}, nil
}

// clientAddr is who is asking, for throttling only. Behind a proxy that sets X-Forwarded-For (TRUST_PROXY) it is the
// last address in that header, which is the one the proxy itself saw; otherwise it is the connection's own address,
// because a client can write anything it likes in that header.
func (l *local) clientAddr(r *http.Request) string {
	if !l.trustFwd && r.Header.Get("X-Forwarded-For") != "" {
		l.warnFwd.Do(func() {
			slog.Warn("sign-in limits: requests carry X-Forwarded-For but TRUST_PROXY is off, so everyone behind your reverse proxy counts as one address; set TRUST_PROXY=true if a proxy you control sets that header")
		})
	}
	if l.trustFwd {
		if f := r.Header.Get("X-Forwarded-For"); f != "" {
			parts := strings.Split(f, ",")
			return strings.TrimSpace(parts[len(parts)-1])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

var usernameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,31}$`)

// ValidUsername says whether a name can be an account's username: 2 to 32 letters, digits, dots, dashes and
// underscores, starting with a letter or digit, as the sign-in will lower-case it.
func ValidUsername(s string) bool {
	return usernameRe.MatchString(strings.ToLower(strings.TrimSpace(s)))
}

var pageTmpl = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>{{.Title}} · ToDone</title>
<meta name="viewport" content="width=device-width, initial-scale=1"><meta name="color-scheme" content="light dark">
<meta name="robots" content="noindex"><meta name="referrer" content="same-origin">
<style>
:root{--bg:#f1f5f9;--card:#fff;--line:#cbd5e1;--fg:#0f172a;--dim:#64748b;--bad:#b91c1c;--btn:#147a3a;--btnfg:#fff}
@media (prefers-color-scheme:dark){:root{--bg:#0f172a;--card:#1e293b;--line:#334155;--fg:#e2e8f0;--dim:#94a3b8;--bad:#f87171}}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--fg);font:16px/1.45 system-ui,-apple-system,sans-serif;padding:16px}
main{max-width:380px;margin:8vh auto 0;display:grid;gap:14px}h1{margin:0;font-size:1.5rem}h1 span{color:var(--btn)}
form{background:var(--card);border:1px solid var(--line);border-radius:12px;padding:16px;display:grid;gap:12px}
label{display:grid;gap:4px;font-weight:600;font-size:.9rem}
input{font:inherit;font-size:1rem;padding:10px 12px;min-height:44px;border-radius:10px;border:1px solid var(--line);background:var(--bg);color:var(--fg)}
button{font:inherit;font-weight:600;padding:12px 16px;min-height:44px;border-radius:10px;border:0;background:var(--btn);color:var(--btnfg);cursor:pointer}
.bad{color:var(--bad);margin:0}.dim{color:var(--dim);margin:0;font-size:.9rem}a{color:var(--btn)}
</style></head><body><main>
<h1>To<span>Done</span></h1>
<form method="post" action="{{.Action}}">
<strong>{{.Heading}}</strong>
{{if .Error}}<p class="bad" role="alert">{{.Error}}</p>{{end}}
{{if .Note}}<p class="dim">{{.Note}}</p>{{end}}
<input type="hidden" name="csrf" value="{{.CSRF}}">
{{if .Return}}<input type="hidden" name="return" value="{{.Return}}">{{end}}
{{if .Secret}}<input type="hidden" name="token" value="{{.Secret}}">{{end}}
{{if .AskUsername}}<label>Username<input name="username" value="{{.Username}}" autocomplete="username" autocapitalize="none" autocorrect="off" spellcheck="false" required {{if not .Username}}autofocus{{end}}></label>{{end}}
{{if .AskPassword}}<label>{{if .Confirm}}New password{{else}}Password{{end}}<input name="password" type="password" autocomplete="{{if .Confirm}}new-password{{else}}current-password{{end}}" required {{if .Username}}autofocus{{end}}></label>{{end}}
{{if .Confirm}}<label>Type it again<input name="confirm" type="password" autocomplete="new-password" required></label>{{end}}
{{if .Button}}<button type="submit">{{.Button}}</button>{{end}}
{{if .SignupLink}}<p class="dim">New here? <a href="/auth/signup">Create an account</a></p>{{end}}
{{if .LoginLink}}<p class="dim"><a href="/auth/login">Back to sign in</a></p>{{end}}
</form></main></body></html>`))

type page struct {
	Title, Heading, Action, Button, CSRF, Return, Secret, Username, Error, Note string
	AskUsername, AskPassword, Confirm, SignupLink, LoginLink                    bool
}

func (a *Auth) render(w http.ResponseWriter, status int, p page) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	// Not "no-referrer": with that, browsers send "Origin: null" on this page's own form posts (Safari and Chrome both),
	// and the same-origin check refuses them. A link's secret still never leaves the site: nothing here loads or links elsewhere.
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	w.WriteHeader(status)
	if err := pageTmpl.Execute(w, p); err != nil {
		slog.Warn("render sign-in page", "err", err)
	}
}

// csrf returns this browser's token for the sign-in forms, making one on the first visit. The form carries the same
// value, and a post is only believed if both agree: a page on another site can make the browser send the cookie but
// cannot read it to put it in the form.
func (a *Auth) csrf(w http.ResponseWriter, r *http.Request) string {
	if c, err := r.Cookie(csrfCookie); err == nil && len(c.Value) >= 20 {
		return c.Value
	}
	v := random(24)
	http.SetCookie(w, &http.Cookie{Name: csrfCookie, Value: v, Path: "/auth", HttpOnly: true, Secure: a.secure, SameSite: http.SameSiteStrictMode})
	return v
}

// problem answers a failed sign-in step with a page of the same look as the others and a way back, instead of a bare line
// of text that leaves a person at a dead end. msg says what happened and what to do.
func (a *Auth) problem(w http.ResponseWriter, status int, msg string) {
	a.render(w, status, page{Title: "Sign in", Heading: "That didn't work", Action: "/auth/login", Note: msg, LoginLink: true})
}

// checkPost parses a form post and refuses one from another site or without the right token.
func (a *Auth) checkPost(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if o := r.Header.Get("Origin"); o != "" {
		ou, err := url.Parse(o)
		bu, _ := url.Parse(a.cfg.BaseURL)
		if err != nil || bu == nil || !strings.EqualFold(ou.Scheme+"://"+ou.Host, bu.Scheme+"://"+bu.Host) {
			a.problem(w, http.StatusForbidden, "This request came from another site.")
			return false
		}
	}
	if err := r.ParseForm(); err != nil {
		a.problem(w, http.StatusBadRequest, "That form was not understood.")
		return false
	}
	c, err := r.Cookie(csrfCookie)
	if err != nil || c.Value == "" || subtle.ConstantTimeCompare([]byte(c.Value), []byte(r.PostFormValue("csrf"))) != 1 {
		a.problem(w, http.StatusForbidden, "This page has expired. Go back, reload it and try again.")
		return false
	}
	return true
}

func (a *Auth) loginPage(w http.ResponseWriter, r *http.Request, status int, username, errMsg, ret string) {
	a.render(w, status, page{Title: "Sign in", Heading: "Sign in", Action: "/auth/login", Button: "Sign in", CSRF: a.csrf(w, r),
		Return: ret, Username: username, Error: errMsg, AskUsername: true, AskPassword: true, SignupLink: a.cfg.AllowSignup})
}

// localLogin shows the sign-in form: GET /auth/login in local mode.
func (a *Auth) localLogin(w http.ResponseWriter, r *http.Request) {
	a.loginPage(w, r, http.StatusOK, "", "", safeReturn(r.URL.Query().Get("return")))
}

const wrongLogin = "That username and password don't match."

// LoginPost checks a username and password: POST /auth/login in local mode.
func (a *Auth) LoginPost(w http.ResponseWriter, r *http.Request) {
	if a.local == nil {
		http.NotFound(w, r)
		return
	}
	if !a.checkPost(w, r) {
		return
	}
	l := a.local
	name := strings.ToLower(strings.TrimSpace(r.PostFormValue("username")))
	ret := safeReturn(r.PostFormValue("return"))
	addr := l.clientAddr(r)
	pair := name + "|" + addr
	// Each try is counted before the password is checked and handed back if it was good, so requests sent together
	// cannot all slip under the limit. The ceiling on a username does not apply to an address that signed in lately.
	taken := []struct {
		th  *throttle
		key string
	}{}
	giveBack := func() {
		for _, t := range taken {
			t.th.give(t.key)
		}
	}
	checks := []struct {
		th  *throttle
		key string
	}{{l.byPair, "p:" + pair}, {l.byAddr, "a:" + addr}}
	if !l.isKnown(pair) {
		checks = append(checks, struct {
			th  *throttle
			key string
		}{l.byName, "u:" + name})
	}
	for _, t := range checks {
		if blocked, wait := t.th.take(t.key); blocked {
			giveBack()
			w.Header().Set("Retry-After", fmt.Sprint(int(wait.Seconds())+1))
			a.loginPage(w, r, http.StatusTooManyRequests, name, fmt.Sprintf("Too many tries. Wait %d minutes and try again.", int(wait.Minutes())+1), ret)
			return
		}
		taken = append(taken, t)
	}
	password := r.PostFormValue("password")
	u, err := l.users.LocalUserByName(r.Context(), name)
	hash := u.PasswordHash
	if err != nil || hash == "" {
		hash = dummyHash // the same work as a real check, so the answer does not tell whether the name exists
	}
	good := fitsToTry(password) && VerifyPassword(password, hash) && err == nil && u.PasswordHash != ""
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		giveBack()
		slog.Error("local sign-in lookup", "err", err)
		a.loginPage(w, r, http.StatusInternalServerError, name, "Something went wrong. Try again.", ret)
		return
	}
	if !good {
		slog.Info("local sign-in refused", "user", name)
		a.loginPage(w, r, http.StatusUnauthorized, name, wrongLogin, ret)
		return
	}
	if u.Disabled {
		giveBack()
		a.loginPage(w, r, http.StatusForbidden, name, "An admin has turned off your access to ToDone.", ret)
		return
	}
	if !a.startSession(w, r, u.ID) {
		return
	}
	l.byAddr.give("a:" + addr)
	l.byPair.clear("p:" + pair)
	l.byName.clear("u:" + name)
	l.remember(pair)
	http.Redirect(w, r, ret, http.StatusSeeOther)
}

// startSession signs the person in as a new session (never one that existed before, so a cookie planted before
// sign-in is worthless) and reports whether it worked, having already answered if it did not.
func (a *Auth) startSession(w http.ResponseWriter, r *http.Request, userID string) bool {
	token, err := a.users.CreateSession(r.Context(), userID, r.UserAgent(), a.ttl())
	if err != nil {
		slog.Error("create session", "err", err)
		a.problem(w, http.StatusInternalServerError, "Could not start your session. Nothing was lost: try signing in again in a moment.")
		return false
	}
	_ = a.local.users.MarkSignedIn(r.Context(), userID)
	a.setSession(w, token)
	return true
}

func (a *Auth) linkPage(w http.ResponseWriter, r *http.Request, status int, secret string, u store.User, kind, errMsg string) {
	heading, note, button := "Choose a password", "Pick something only you know. At least "+fmt.Sprint(MinPassword)+" characters; a few words strung together is fine.", "Save and sign in"
	if kind == store.LinkInvite {
		heading = "Welcome, " + firstNonEmpty(u.DisplayName, u.Username)
	} else {
		heading = "Reset your password"
	}
	a.render(w, status, page{Title: heading, Heading: heading, Action: "/auth/link", Button: button, CSRF: a.csrf(w, r), Secret: secret,
		Username: u.Username, Error: errMsg, Note: note, AskPassword: true, Confirm: true})
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (a *Auth) badLink(w http.ResponseWriter) {
	a.render(w, http.StatusGone, page{Title: "Link expired", Heading: "This link has expired", Action: "/auth/login",
		Note: "It may have been used already, or it is older than a week. Ask an admin for a new one.", LoginLink: true})
}

// Link shows the page where someone chooses a password from a link an admin gave them: GET /auth/link/{token}.
func (a *Auth) Link(w http.ResponseWriter, r *http.Request) {
	if a.local == nil {
		http.NotFound(w, r)
		return
	}
	secret := r.PathValue("token")
	u, kind, err := a.local.users.LinkUser(r.Context(), secret)
	if err != nil {
		a.badLink(w)
		return
	}
	a.linkPage(w, r, http.StatusOK, secret, u, kind, "")
}

// LinkPost sets the password: POST /auth/link.
func (a *Auth) LinkPost(w http.ResponseWriter, r *http.Request) {
	if a.local == nil {
		http.NotFound(w, r)
		return
	}
	if !a.checkPost(w, r) {
		return
	}
	secret := r.PostFormValue("token")
	u, kind, err := a.local.users.LinkUser(r.Context(), secret)
	if err != nil {
		a.badLink(w)
		return
	}
	password := r.PostFormValue("password")
	if r.PostFormValue("confirm") != password {
		a.linkPage(w, r, http.StatusBadRequest, secret, u, kind, "The two passwords are different.")
		return
	}
	if err := CheckPassword(password, u.Username); err != nil {
		a.linkPage(w, r, http.StatusBadRequest, secret, u, kind, err.Error())
		return
	}
	hash, err := HashPassword(password)
	if err != nil {
		a.problem(w, http.StatusInternalServerError, "Could not save the password. Try again in a moment.")
		return
	}
	got, err := a.local.users.UseLink(r.Context(), secret, hash)
	if err != nil {
		a.badLink(w) // used by someone else between the two checks
		return
	}
	if !a.startSession(w, r, got.ID) {
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// SignupPage and SignupPost let a stranger make an account, only where the person running the server has allowed it.
func (a *Auth) SignupPage(w http.ResponseWriter, r *http.Request) {
	if a.local == nil || !a.cfg.AllowSignup {
		http.NotFound(w, r)
		return
	}
	a.signupForm(w, r, http.StatusOK, "", "")
}

func (a *Auth) signupForm(w http.ResponseWriter, r *http.Request, status int, username, errMsg string) {
	a.render(w, status, page{Title: "Create an account", Heading: "Create an account", Action: "/auth/signup", Button: "Create account", CSRF: a.csrf(w, r),
		Username: username, Error: errMsg, AskUsername: true, AskPassword: true, Confirm: true, LoginLink: true,
		Note: "Letters, numbers, dots, dashes and underscores. At least " + fmt.Sprint(MinPassword) + " characters for the password."})
}

func (a *Auth) SignupPost(w http.ResponseWriter, r *http.Request) {
	if a.local == nil || !a.cfg.AllowSignup {
		http.NotFound(w, r)
		return
	}
	if !a.checkPost(w, r) {
		return
	}
	key := "a:" + a.local.clientAddr(r)
	if blocked, _ := a.local.signups.blocked(key); blocked {
		a.signupForm(w, r, http.StatusTooManyRequests, "", "Too many accounts made from here. Try again later.")
		return
	}
	name := strings.ToLower(strings.TrimSpace(r.PostFormValue("username")))
	password := r.PostFormValue("password")
	switch {
	case !ValidUsername(name):
		a.signupForm(w, r, http.StatusBadRequest, name, "Usernames are 2 to 32 letters, numbers, dots, dashes or underscores.")
		return
	case r.PostFormValue("confirm") != password:
		a.signupForm(w, r, http.StatusBadRequest, name, "The two passwords are different.")
		return
	}
	if err := CheckPassword(password, name); err != nil {
		a.signupForm(w, r, http.StatusBadRequest, name, err.Error())
		return
	}
	hash, err := HashPassword(password)
	if err != nil {
		a.problem(w, http.StatusInternalServerError, "Could not save the password. Try again in a moment.")
		return
	}
	if blocked, _ := a.local.signups.take(key); blocked {
		a.signupForm(w, r, http.StatusTooManyRequests, "", "Too many accounts made from here. Try again later.")
		return
	}
	u, err := a.local.users.CreateLocalUser(r.Context(), name, name, false)
	if errors.Is(err, store.ErrUsernameTaken) {
		a.signupForm(w, r, http.StatusConflict, name, "That username is taken.")
		return
	}
	if err == nil {
		err = a.local.users.SetPassword(r.Context(), u.ID, hash)
	}
	if err != nil {
		slog.Error("sign-up", "err", err)
		a.problem(w, http.StatusInternalServerError, "Could not create the account. Try again in a moment.")
		return
	}
	if !a.startSession(w, r, u.ID) {
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// ChangePassword lets a signed-in person change their own password: POST /api/me/password {current, new}. Every other
// session of theirs ends, and this browser gets a fresh one.
func (a *Auth) ChangePassword(w http.ResponseWriter, r *http.Request) {
	reply := func(code int, msg string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		if msg != "" {
			_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
		}
	}
	if a.local == nil {
		reply(http.StatusNotFound, "this server signs people in another way")
		return
	}
	var in struct{ Current, New string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&in); err != nil {
		reply(http.StatusBadRequest, "bad request")
		return
	}
	me := User(r.Context())
	u, err := a.local.users.LocalUserByID(r.Context(), me.ID)
	if err != nil {
		reply(http.StatusNotFound, "this account signs in another way")
		return
	}
	// A signed-in person guessing their own current password is held to the tight limit for one name from one place,
	// and to the ceiling for the name from anywhere.
	pairKey, nameKey := "p:"+u.Username+"|"+a.local.clientAddr(r), "u:"+u.Username
	if blocked, _ := a.local.byPair.take(pairKey); blocked {
		reply(http.StatusTooManyRequests, "too many tries, wait a few minutes")
		return
	}
	if blocked, _ := a.local.byName.take(nameKey); blocked {
		a.local.byPair.give(pairKey)
		reply(http.StatusTooManyRequests, "too many tries, wait a few minutes")
		return
	}
	if !fitsToTry(in.Current) || !VerifyPassword(in.Current, u.PasswordHash) {
		reply(http.StatusForbidden, "the current password is not right")
		return
	}
	if err := CheckPassword(in.New, u.Username); err != nil {
		reply(http.StatusBadRequest, err.Error())
		return
	}
	hash, err := HashPassword(in.New)
	if err == nil {
		err = a.local.users.SetPassword(r.Context(), u.ID, hash)
	}
	if err != nil {
		slog.Error("change password", "err", err)
		reply(http.StatusInternalServerError, "could not change the password")
		return
	}
	a.local.byPair.clear(pairKey)
	a.local.byName.clear(nameKey)
	if !a.startSession(w, r, u.ID) {
		return
	}
	reply(http.StatusNoContent, "")
}

// ErrAdminNameTaken is ADMIN_USER naming an account that already exists and signs in through an identity provider (the
// server used to run in oidc mode). That account cannot be made the local admin, and the name cannot be used twice.
var ErrAdminNameTaken = errors.New("ADMIN_USER names an account that signs in through an identity provider")

// FirstRun makes sure a new local server can be signed in to. With no admin account yet it makes one named admin: with
// a password, if the person running the server gave one, otherwise with no password and a one-time link, which it
// returns for the log. When an admin exists it does nothing and returns "".
func (a *Auth) FirstRun(ctx context.Context, admin, password string) (string, error) {
	if a.local == nil {
		return "", nil
	}
	has, err := a.local.users.HasLocalAdmin(ctx)
	if err != nil || has {
		return "", err
	}
	admin = strings.ToLower(strings.TrimSpace(admin))
	if admin == "" {
		admin = "admin"
	}
	if !ValidUsername(admin) {
		return "", fmt.Errorf("ADMIN_USER %q is not a valid username", admin)
	}
	var hash string
	if password != "" {
		if err := CheckPassword(password, admin); err != nil {
			return "", fmt.Errorf("ADMIN_PASSWORD: %w", err)
		}
		if hash, err = HashPassword(password); err != nil {
			return "", err
		}
	}
	u, err := a.local.users.LocalUserByName(ctx, admin)
	if errors.Is(err, store.ErrNotFound) {
		var created store.User
		if created, err = a.local.users.CreateLocalUser(ctx, admin, admin, true); errors.Is(err, store.ErrUsernameTaken) {
			return "", fmt.Errorf("%w: %q is taken by someone who signs in another way; set ADMIN_USER to a different name", ErrAdminNameTaken, admin)
		} else if err != nil {
			return "", err
		}
		u.User = created
	} else if err != nil {
		return "", err
	} else if !u.IsAdmin {
		// An account of that name that someone made by hand: the person running the server asked for it to be the admin.
		if err := a.local.users.SetLocalAdmin(ctx, u.ID, true); err != nil {
			return "", err
		}
	}
	if hash != "" {
		return "", a.local.users.SetPassword(ctx, u.ID, hash)
	}
	secret, err := a.local.users.CreateLink(ctx, u.ID, store.LinkInvite, "", InviteTTL)
	if err != nil {
		return "", err
	}
	return a.LinkURL(secret), nil
}

// LinkURL is the address a link's secret is opened at.
func (a *Auth) LinkURL(secret string) string {
	return strings.TrimRight(a.cfg.BaseURL, "/") + "/auth/link/" + secret
}

// IsLocal is whether this server signs people in itself rather than through an identity provider.
func (a *Auth) IsLocal() bool { return a.local != nil }

// OpenSignup is whether strangers may register themselves, so what one person can see of the others is limited.
func (a *Auth) OpenSignup() bool { return a.local != nil && a.cfg.AllowSignup }
