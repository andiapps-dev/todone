package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"todone-web-api/internal/store"
)

// A store that can be told to fail, to reach the "the database said no" answers of local sign-in.

var errDB = errors.New("database down")

type fakeStore struct {
	fail  map[string]bool // method name -> fail
	user  store.LocalUser
	link  store.User
	admin bool
}

func (f *fakeStore) f(name string) error {
	if f.fail[name] {
		return errDB
	}
	return nil
}

func (f *fakeStore) UpsertUserAccess(context.Context, string, string, string, []string, bool) (store.User, error) {
	return store.User{}, nil
}
func (f *fakeStore) DenyAccess(context.Context, string) error { return nil }
func (f *fakeStore) CreateSession(context.Context, string, string, time.Duration) (string, error) {
	return "tok", f.f("CreateSession")
}
func (f *fakeStore) SessionUser(context.Context, string, time.Duration) (store.User, error) {
	if f.fail["SessionUser"] {
		return store.User{}, errDB
	}
	return f.user.User, nil
}
func (f *fakeStore) DeleteSession(context.Context, string) error           { return nil }
func (f *fakeStore) TokenUser(context.Context, string) (store.User, error) { return store.User{}, nil }
func (f *fakeStore) KeyUser(context.Context, string) (store.User, store.KeyInfo, error) {
	return store.User{}, store.KeyInfo{}, nil
}
func (f *fakeStore) LocalUserByName(context.Context, string) (store.LocalUser, error) {
	if f.fail["LocalUserByName"] {
		return store.LocalUser{}, errDB
	}
	if f.fail["LocalUserByNameMissing"] {
		return store.LocalUser{}, store.ErrNotFound
	}
	return f.user, nil
}
func (f *fakeStore) LocalUserByID(context.Context, string) (store.LocalUser, error) {
	return f.user, f.f("LocalUserByID")
}
func (f *fakeStore) CreateLocalUser(_ context.Context, name, _ string, _ bool) (store.User, error) {
	return store.User{ID: "new", Username: name}, f.f("CreateLocalUser")
}
func (f *fakeStore) SetPassword(context.Context, string, string) error { return f.f("SetPassword") }
func (f *fakeStore) MarkSignedIn(context.Context, string) error        { return nil }
func (f *fakeStore) CreateLink(context.Context, string, string, string, time.Duration) (string, error) {
	return "secret", f.f("CreateLink")
}
func (f *fakeStore) LinkUser(context.Context, string) (store.User, string, error) {
	return f.link, store.LinkInvite, f.f("LinkUser")
}
func (f *fakeStore) UseLink(context.Context, string, string) (store.User, error) {
	return f.link, f.f("UseLink")
}
func (f *fakeStore) HasLocalAdmin(context.Context) (bool, error) {
	return f.admin, f.f("HasLocalAdmin")
}
func (f *fakeStore) SetLocalAdmin(context.Context, string, bool) error { return f.f("SetLocalAdmin") }

func newFake(t *testing.T, mut ...func(*Config)) (*Auth, *fakeStore) {
	t.Helper()
	h, _ := HashPassword("correct horse battery")
	fs := &fakeStore{fail: map[string]bool{}, user: store.LocalUser{User: store.User{ID: "u1", Username: "ada"}, PasswordHash: h}, link: store.User{ID: "u1", Username: "ada"}}
	cfg := Config{BaseURL: "http://x.test", Local: true, AllowSignup: true}
	for _, m := range mut {
		m(&cfg)
	}
	a, err := New(cfg, fs)
	if err != nil {
		t.Fatal(err)
	}
	return a, fs
}

// post sends a form with a matching CSRF cookie and field.
func post(h http.HandlerFunc, path string, form url.Values) *httptest.ResponseRecorder {
	form.Set("csrf", "csrf-token-csrf-token-1234")
	r := httptest.NewRequest("POST", path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(&http.Cookie{Name: csrfCookie, Value: "csrf-token-csrf-token-1234"})
	w := httptest.NewRecorder()
	h(w, r)
	return w
}

func TestLocalSignInWhenTheStoreFails(t *testing.T) {
	login := url.Values{"username": {"ada"}, "password": {"correct horse battery"}}
	a, fs := newFake(t)
	if w := post(a.LoginPost, "/auth/login", login); w.Code != 303 {
		t.Fatalf("baseline: %d", w.Code)
	}
	fs.fail["LocalUserByName"] = true
	if w := post(a.LoginPost, "/auth/login", login); w.Code != 500 || !strings.Contains(w.Body.String(), "Something went wrong") {
		t.Fatalf("lookup failure: %d", w.Code)
	}
	fs.fail["LocalUserByName"] = false
	fs.fail["CreateSession"] = true
	// A failure that stops a sign-in is a page like the others, saying what to do and the way back, not a bare line of text.
	if w := post(a.LoginPost, "/auth/login", login); w.Code != 500 || !strings.Contains(w.Header().Get("Content-Type"), "text/html") ||
		!strings.Contains(w.Body.String(), "try signing in again") || !strings.Contains(w.Body.String(), "Back to sign in") {
		t.Fatalf("session failure: %d %q", w.Code, w.Body.String())
	}
}

func TestLinkAndSignupWhenTheStoreFails(t *testing.T) {
	pw := "a long enough password"
	link := url.Values{"token": {"secret"}, "password": {pw}, "confirm": {pw}}
	signup := url.Values{"username": {"newbie"}, "password": {pw}, "confirm": {pw}}
	for _, c := range []struct {
		name, fail string
		h          func(*Auth) http.HandlerFunc
		form       url.Values
		want       int
	}{
		{"link, gone between the checks", "UseLink", func(a *Auth) http.HandlerFunc { return a.LinkPost }, link, 410},
		{"link, session", "CreateSession", func(a *Auth) http.HandlerFunc { return a.LinkPost }, link, 500},
		{"signup, create", "CreateLocalUser", func(a *Auth) http.HandlerFunc { return a.SignupPost }, signup, 500},
		{"signup, password", "SetPassword", func(a *Auth) http.HandlerFunc { return a.SignupPost }, signup, 500},
		{"signup, session", "CreateSession", func(a *Auth) http.HandlerFunc { return a.SignupPost }, signup, 500},
	} {
		a, fs := newFake(t)
		fs.fail[c.fail] = true
		w := post(c.h(a), "/x", c.form)
		if w.Code != c.want {
			t.Fatalf("%s: %d", c.name, w.Code)
		}
		if c.want == 500 && (!strings.Contains(w.Body.String(), "Back to sign in") || !strings.Contains(w.Body.String(), "again")) {
			t.Fatalf("%s: a dead end of plain text, not a page with a way back: %q", c.name, w.Body.String())
		}
	}
}

func TestChangePasswordWhenTheStoreFails(t *testing.T) {
	run := func(fail string) int {
		a, fs := newFake(t)
		if fail != "" {
			fs.fail[fail] = true
		}
		r := httptest.NewRequest("POST", "/api/me/password", strings.NewReader(`{"current":"correct horse battery","new":"a new password!"}`))
		r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, store.User{ID: "u1"}))
		w := httptest.NewRecorder()
		a.ChangePassword(w, r)
		return w.Code
	}
	if c := run(""); c != 204 {
		t.Fatalf("baseline: %d", c)
	}
	if c := run("SetPassword"); c != 500 {
		t.Fatalf("set password: %d", c)
	}
	if c := run("CreateSession"); c != 500 {
		t.Fatalf("session: %d", c)
	}
	if c := run("LocalUserByID"); c != 404 {
		t.Fatalf("lookup: %d", c)
	}
}

func TestFirstRunWhenTheStoreFails(t *testing.T) {
	for _, c := range []struct {
		fail, pw string
		missing  bool
	}{
		{"HasLocalAdmin", "", false},
		{"LocalUserByName", "", false},
		{"CreateLocalUser", "", true},
		{"SetLocalAdmin", "", false},
		{"SetPassword", "a long enough password", false},
		{"CreateLink", "", false},
	} {
		a, fs := newFake(t)
		fs.fail[c.fail] = true
		fs.fail["LocalUserByNameMissing"] = c.missing
		if c.fail == "SetLocalAdmin" {
			fs.user.IsAdmin = false
		} else {
			fs.user.IsAdmin = true
		}
		if _, err := a.FirstRun(context.Background(), "root", c.pw); err == nil {
			t.Fatalf("%s: no error", c.fail)
		}
	}
}

func TestClientAddrAndBadForms(t *testing.T) {
	a, _ := newFake(t)
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "no-port"
	if got := a.local.clientAddr(r); got != "no-port" {
		t.Fatalf("%q", got)
	}
	// A form that cannot be read.
	req := httptest.NewRequest("POST", "/auth/login", strings.NewReader("a=%zz"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	a.LoginPost(w, req)
	if w.Code != 400 {
		t.Fatalf("unreadable form: %d", w.Code)
	}
	// Signing in with an unknown name (the store says not found) is the plain wrong-password answer.
	a, fs := newFake(t)
	fs.fail["LocalUserByNameMissing"] = true
	if w := post(a.LoginPost, "/auth/login", url.Values{"username": {"ghost"}, "password": {"whatever it is"}}); w.Code != 401 {
		t.Fatalf("unknown name: %d", w.Code)
	}
}
