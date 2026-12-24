// Package api is ToDone's HTTP surface: sign-in, the sync endpoints, sharing,
// the conflict inbox, and a server-sent-events stream that tells open apps to
// pull. Everything under /api requires a session and answers with JSON.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"todone-web-api/internal/auth"
	"todone-web-api/internal/devskin"
	"todone-web-api/internal/mealie"
	"todone-web-api/internal/merge"
	"todone-web-api/internal/reminders"
	"todone-web-api/internal/store"
	"todone-web-api/internal/version"
)

const (
	maxBody       = 4 << 20 // 4 MiB per request
	maxChanges    = 5000    // per push
	maxCursors    = 10000
	pingInterval  = 20 * time.Second
	notifyTimeout = 5 * time.Second
)

type Server struct {
	store *store.Store
	// writes holds each person's request allowance (ratelimit.go).
	writes *limiter
	// keyReads and keyWrites are each API key's own allowance of requests (see v1.go).
	keyReads, keyWrites, personKeyReads *limiter
	// reminders is the scheduler's record, when reminders are sent by this server.
	reminders *reminders.Health

	auth      *auth.Auth
	hub       *Hub
	origin    string // scheme://host of the public URL, for the CSRF check
	ping      time.Duration
	pages     fs.FS // optional embedded pages (the sign-in check)
	changelog string
	app       fs.FS // optional built PWA, served at /
	pcfg      *pushState
	mealie    *mealie.Client // nil when this server is not connected to a Mealie
	// httpsSite: the public URL is https, so browsers are told never to use http.
	httpsSite bool
	// dev: this is the dev instance, so the app is served with its own name and red icons (see devskin).
	dev bool
	// build identifies the web app this server serves (see SetApp). Every API reply carries it, so an open page can
	// tell it is not the one the server now serves.
	build atomic.Value // string
}

func New(st *store.Store, a *auth.Auth, baseURL string) (*Server, error) {
	u, err := url.Parse(baseURL)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("bad base URL %q", baseURL)
	}
	s := &Server{writes: newLimiter(writeBurst, writesPerSecond), keyReads: newLimiter(keyReadBurst, keyReadsPerSecond), keyWrites: newLimiter(keyWriteBurst, keyWritesPerSecond), personKeyReads: newLimiter(personKeyReadBurst, personKeyReadsPerSecond), store: st, auth: a, hub: NewHub(), origin: u.Scheme + "://" + u.Host, ping: pingInterval, httpsSite: u.Scheme == "https"}
	st.SetNotifier(func(e store.Event) { go s.fanout(e) })
	return s, nil
}

func (s *Server) Hub() *Hub { return s.hub }

// SetWriteLimit changes each person's allowance (tests).
func (s *Server) SetWriteLimit(burst int, perSecond float64, now func() time.Time) {
	s.writes = newLimiter(burst, perSecond)
	if now != nil {
		s.writes.now = now
	}
}

// SetDev serves the app as the dev instance: its own name and a red tick in the icons, so it is never mistaken
// for the real one. Everything else about it is identical.
func (s *Server) SetDev(dev bool) { s.dev = dev }

// SetApp supplies the built PWA (index.html, assets/, sw.js, manifest...). When
// it contains an index.html it is served at the site root.
func (s *Server) SetApp(fsys fs.FS) {
	s.app = fsys
	s.build.Store(readBuildID(fsys))
}

// readBuildID is the build identity written next to the built app (build.json, by the web build): one value per build,
// compiled into the page as well, so the page and the server can tell whether they came from the same build. It is
// empty when there is no built app or the file is missing or unreadable, and then nothing is compared.
func readBuildID(fsys fs.FS) string {
	b, err := fs.ReadFile(fsys, "build.json")
	if err != nil {
		return ""
	}
	var v struct {
		Build string `json:"build"`
	}
	if json.Unmarshal(b, &v) != nil || len(v.Build) > 64 {
		return ""
	}
	return v.Build
}

// SetBuild overrides the build identity the server reports (tests: it lets a running server look like a newer build).
func (s *Server) SetBuild(id string) { s.build.Store(id) }

func (s *Server) hasApp() bool {
	if s.app == nil {
		return false
	}
	st, err := fs.Stat(s.app, "index.html")
	return err == nil && !st.IsDir()
}

// SetPages supplies embedded HTML pages; signin.html is served at /signin.
func (s *Server) SetPages(fsys fs.FS) { s.pages = fsys }

// SetChangelog supplies the release notes the app's "What's new" page shows (CHANGELOG.md, embedded in the program).
func (s *Server) SetChangelog(md string) { s.changelog = md }

// SetPingInterval shortens the SSE keepalive (tests).
func (s *Server) SetPingInterval(d time.Duration) { s.ping = d }

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	// healthz: the process is up (Kubernetes restarts the pod when it is not). readyz: it can also do its job,
	// which is what monitoring should watch and alert on.
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	mux.HandleFunc("GET /readyz", s.readyz)

	mux.HandleFunc("GET /auth/login", s.auth.Login)
	mux.HandleFunc("GET /auth/callback", s.auth.Callback)
	mux.HandleFunc("POST /auth/logout", s.auth.Logout)
	if s.auth.IsLocal() {
		mux.HandleFunc("POST /auth/login", s.auth.LoginPost)
		mux.HandleFunc("GET /auth/link/{token}", s.auth.Link)
		mux.HandleFunc("POST /auth/link", s.auth.LinkPost)
		mux.HandleFunc("GET /auth/signup", s.auth.SignupPage)
		mux.HandleFunc("POST /auth/signup", s.auth.SignupPost)
	}

	if s.pages != nil {
		mux.HandleFunc("GET /signin", s.signinPage)
		// With no built app, the front door is the sign-in check page.
		if !s.hasApp() {
			mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "/signin", http.StatusFound)
			})
		}
	}
	if s.hasApp() {
		// Lowest-precedence route: every specific route above (api, auth,
		// signin, healthz) wins, and unknown /api paths keep their JSON 404.
		mux.HandleFunc("/{path...}", s.serveApp)
	}

	api := func(pattern string, h http.HandlerFunc) { mux.Handle(pattern, s.auth.Require(s.limit(h))) }
	api("GET /api/me", s.me)
	api("PUT /api/lists/{id}/blobs/{sha}", s.blobPut)
	api("PUT /api/lists/{id}/blobs/{sha}/thumb", s.thumbPut)
	api("GET /api/lists/{id}/attachments/{att}", s.attachmentGet)
	api("GET /api/lists/{id}/attachments/{att}/thumb", s.thumbGet)
	api("GET /api/mealie/recipes", s.mealieSearch)
	api("GET /api/mealie/recipes/{slug}", s.mealieRecipe)
	api("GET /api/mealie/images/{id}", s.mealieImage)
	api("GET /api/me/avatar", s.avatarGet)
	api("PUT /api/me/avatar", s.avatarPut)
	api("DELETE /api/me/avatar", s.avatarDelete)
	api("GET /api/version", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"version": version.Version})
	})
	api("GET /api/changelog", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"markdown": s.changelog})
	})
	api("POST /api/sync/push", s.push)
	api("POST /api/sync/pull", s.pull)
	api("GET /api/events", s.events)
	api("GET /api/people", s.people)
	api("GET /api/lists/{id}/members", s.members)
	api("PUT /api/lists/{id}/members/{username}", s.shareWith)
	api("DELETE /api/lists/{id}/members/{userID}", s.unshare)
	api("GET /api/push/config", s.pushConfig)
	api("POST /api/push/subscribe", s.pushSubscribe)
	api("POST /api/push/unsubscribe", s.pushUnsubscribe)
	api("POST /api/push/test", s.pushTest)
	api("GET /api/settings", s.settingsGet)
	api("PUT /api/settings", s.settingsPut)
	api("PUT /api/settings/zone", s.settingsZone)
	api("GET /api/settings/share", s.shareSettingsGet)
	api("PUT /api/settings/share", s.shareSettingsPut)
	api("POST /api/reminders/{id}/snooze", s.reminderSnooze)
	api("POST /api/reminders/{id}/done", s.reminderDone)
	// Capture: save a link to a list. The one place a personal token works.
	capture := func(pattern string, h http.HandlerFunc) {
		mux.Handle(pattern, s.auth.RequireOrToken(store.ScopeCapture, s.limit(h)))
	}
	capture("GET /api/capture/targets", s.captureTargets)
	capture("POST /api/capture", s.capture)
	capture("POST /api/capture/say", s.say)
	capture("POST /api/capture/say/{id}/undo", s.sayUndo)
	api("GET /api/export", s.export)
	api("GET /api/tokens", s.tokensList)
	api("POST /api/tokens", s.tokensCreate)
	api("DELETE /api/tokens/{id}", s.tokensDelete)
	if s.hasApp() {
		mux.HandleFunc("GET /extension.zip", s.extensionZip)
	}
	admin := func(pattern string, h http.HandlerFunc) { mux.Handle(pattern, s.auth.Require(s.adminOnly(h))) }
	admin("GET /api/admin/users", s.adminUsers)
	admin("POST /api/admin/users/{id}/revoke", s.adminRevoke)
	admin("POST /api/admin/users/{id}/restore", s.adminRestore)
	admin("POST /api/admin/people", s.localOnly(s.adminAddPerson))
	admin("POST /api/admin/users/{id}/link", s.localOnly(s.adminResetLink))
	admin("PUT /api/admin/users/{id}/role", s.localOnly(s.adminSetRole))
	admin("PUT /api/admin/users/{id}/name", s.localOnly(s.adminSetName))
	api("POST /api/me/password", s.auth.ChangePassword)
	api("GET /api/tasks/{id}/history", s.taskHistory)
	api("GET /api/conflicts", s.conflicts)
	api("POST /api/conflicts/{id}/dismiss", s.dismissConflict)

	mux.Handle("/api/v1/", s.v1Handler())

	// The API reference (Swagger UI): signed-in people only. A person who is not is sent to sign in and back here.
	mux.Handle("GET /api/docs", s.auth.RequirePage(http.HandlerFunc(s.docsPage)))
	mux.Handle("GET /api/docs/{file}", s.auth.RequirePage(http.HandlerFunc(s.docsPage)))

	// Unknown /api paths are a JSON 404, not an HTML page.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { writeErr(w, http.StatusNotFound, "not found") })

	return s.guard(mux)
}

// guard applies headers, the CSRF check and panic recovery to everything.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				slog.Error("panic", "path", r.URL.Path, "err", v)
				writeErr(w, http.StatusInternalServerError, "internal error")
			}
		}()
		// Where the request came from, for the audit trail of API keys (see store.Source).
		r = r.WithContext(store.WithSource(r.Context(), requestFrom(r), r.UserAgent()))
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		// Switched off for everyone except what the app itself needs: the microphone is for this site only (add by
		// voice). An empty `microphone=()` would block it even for the page itself, whatever the person allowed.
		h.Set("Permissions-Policy", "camera=(), microphone=(self), geolocation=(), payment=(), usb=()")
		if s.httpsSite {
			// Not includeSubDomains: other hosts on the same domain are plain http on the LAN.
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
			// Which release and build answered, on every reply (errors included), so a page that is not the same build
			// can say so at once instead of carrying on and saving things the way an older version did.
			h.Set("X-ToDone-Version", version.Version)
			if b, _ := s.build.Load().(string); b != "" {
				h.Set("X-ToDone-Build", b)
			}
		}
		// A page that says which build it is, and is not the build this server runs, may look (GET) but not sync or write (any other method): an old page
		// saving to a newer server (or the other way round) is how lists get damaged. Reading is allowed so the page
		// can learn why and tell the person. Pages that do not say (older apps, the extension, the API itself) are not
		// affected.
		if cb := r.Header.Get("X-ToDone-Client-Build"); cb != "" && strings.HasPrefix(r.URL.Path, "/api/") {
			if b, _ := s.build.Load().(string); b != "" && cb != b {
				switch r.Method {
				case http.MethodGet, http.MethodHead, http.MethodOptions:
				default:
					writeErr(w, http.StatusUpgradeRequired, "this page is out of date: reload it")
					return
				}
			}
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			// The session cookie is SameSite=Lax, which already stops browsers
			// sending it on cross-site POSTs. This is the second lock: a
			// browser always sends Origin on cross-site unsafe requests, and
			// Fetch Metadata says outright when a request is cross-site.
			// A capture request carrying a bearer token has no ambient credentials a
			// web page could ride on (a page cannot add that header without a CORS
			// preflight, which this server never grants), so the browser extension,
			// whose origin is chrome-extension://..., is let through. Only capture
			// routes and the public API (/api/v1, where a key is the only way in apart from the person's own
			// cookie, which has no bearer header): everything else still needs the same-origin cookie checks.
			if (strings.HasPrefix(r.URL.Path, "/api/capture") || strings.HasPrefix(r.URL.Path, "/api/v1/")) && auth.BearerToken(r) != "" {
				next.ServeHTTP(w, r)
				return
			}
			// The phone's share sheet POSTs to /share from outside the page. It changes nothing: it only turns the form into
			// the same address a GET would have had, which the app treats as untrusted text either way.
			if r.URL.Path == "/share" {
				next.ServeHTTP(w, r)
				return
			}
			if s.refuseCrossSite(w, r) {
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// refuseCrossSite is the same-origin check for a request that changes something with the person's cookie: it says
// no (and writes the reply) when the browser reports another origin or a cross-site request.
func (s *Server) refuseCrossSite(w http.ResponseWriter, r *http.Request) bool {
	if o := r.Header.Get("Origin"); o != "" && o != s.origin {
		writeErr(w, http.StatusForbidden, "cross-origin request refused")
		return true
	}
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		writeErr(w, http.StatusForbidden, "cross-site request refused")
		return true
	}
	return false
}

func (s *Server) signinPage(w http.ResponseWriter, r *http.Request) {
	b, err := fs.ReadFile(s.pages, "signin.html")
	if err != nil {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	// Inline script/style only; nothing external, never framed.
	h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'unsafe-inline'; frame-ancestors 'none'")
	_, _ = w.Write(b)
}

// appCSP: the app is same-origin only; nothing external, never framed.
const appCSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; connect-src 'self'; " +
	"manifest-src 'self'; worker-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

// sharePost answers a share the phone POSTed to /share when no service worker took it (the worker is what keeps shared
// files, so here they are dropped): the words and link are sent on to the page as an ordinary GET, which is what the
// app has always understood.
func (s *Server) sharePost(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	q := url.Values{}
	if err := r.ParseMultipartForm(1 << 20); err == nil || errors.Is(err, http.ErrNotMultipart) {
		for _, k := range []string{"title", "text", "url"} {
			if v := r.FormValue(k); v != "" && len(v) <= 4096 {
				q.Set(k, v)
			}
		}
	}
	to := "/share"
	if len(q) > 0 {
		to += "?" + q.Encode()
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func (s *Server) serveApp(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost && r.URL.Path == "/share" {
		s.sharePost(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "" || name == "share" { // /share is the app opened by the phone's share sheet
		name = "index.html"
	}
	if s.dev {
		name = devskin.Icon(name, func(n string) bool { st, err := fs.Stat(s.app, n); return err == nil && !st.IsDir() })
	}
	st, err := fs.Stat(s.app, name)
	if err != nil || st.IsDir() {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	switch {
	case strings.HasPrefix(name, "assets/"):
		// Content-hashed file names: safe to cache for a year.
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	case name == "index.html" || name == "sw.js" || name == "manifest.webmanifest":
		// Always revalidate these, or a new release (and its service worker)
		// would never reach installed apps.
		h.Set("Cache-Control", "no-cache")
	default:
		h.Set("Cache-Control", "public, max-age=3600")
	}
	if name == "sw.js" {
		h.Set("Service-Worker-Allowed", "/")
	}
	if name == "manifest.webmanifest" {
		h.Set("Content-Type", "application/manifest+json")
	}
	h.Set("Content-Security-Policy", appCSP)
	if s.dev && (name == "index.html" || name == "manifest.webmanifest") {
		if b, err := fs.ReadFile(s.app, name); err == nil {
			if name == "index.html" {
				b = devskin.Index(b)
			} else if b, err = devskin.Manifest(b); err != nil {
				http.Error(w, "bad manifest", http.StatusInternalServerError)
				return
			}
			h.Set("Content-Length", strconv.Itoa(len(b)))
			if name == "index.html" {
				h.Set("Content-Type", "text/html; charset=utf-8")
			}
			_, _ = w.Write(b)
			return
		}
	}
	http.ServeFileFS(w, r, s.app, name)
}

// ---- helpers ----

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// decode reads a size-limited, strictly-typed JSON body.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields() // a misspelt field must not be silently ignored
	if err := dec.Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeErr(w, http.StatusRequestEntityTooLarge, "request too large")
		} else {
			writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		}
		return false
	}
	if _, err := dec.Token(); err != io.EOF {
		writeErr(w, http.StatusBadRequest, "unexpected data after JSON body")
		return false
	}
	return true
}

func storeErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not found")
	case errors.Is(err, store.ErrForbidden):
		writeErr(w, http.StatusForbidden, "forbidden")
	case errors.Is(err, store.ErrBadRequest):
		writeErr(w, http.StatusBadRequest, err.Error())
	default:
		slog.Error("store", "err", err)
		writeErr(w, http.StatusInternalServerError, "internal error")
	}
}

// ---- handlers ----

// me is what the app asks first each time it starts, so it also renews the cookie.
func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	s.auth.Renew(w, r)
	// Local is only said when true: it tells the app this server keeps passwords (so Settings can offer to change one).
	writeJSON(w, http.StatusOK, struct {
		store.User
		Local bool `json:"local,omitempty"`
		// Attachments is what files on tasks may be like, and is absent when this server keeps none.
		Attachments *attachmentsConfig `json:"attachments,omitempty"`
		// Mealie is true when recipes can be imported from a Mealie this server is connected to.
		Mealie bool `json:"mealie,omitempty"`
	}{auth.User(r.Context()), s.auth.IsLocal(), s.attachmentsConfig(), s.mealie != nil})
}

type pushReq struct {
	Changes []merge.Change `json:"changes"`
}

func (s *Server) push(w http.ResponseWriter, r *http.Request) {
	var req pushReq
	if !decode(w, r, &req) {
		return
	}
	if len(req.Changes) > maxChanges {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("too many changes in one push (max %d)", maxChanges))
		return
	}
	res, err := s.store.Push(r.Context(), auth.User(r.Context()).ID, req.Changes)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": res})
}

type pullReq struct {
	Cursors map[string]int64 `json:"cursors"`
}

func (s *Server) pull(w http.ResponseWriter, r *http.Request) {
	var req pullReq
	if !decode(w, r, &req) {
		return
	}
	if len(req.Cursors) > maxCursors {
		writeErr(w, http.StatusBadRequest, "too many cursors")
		return
	}
	res, err := s.store.Pull(r.Context(), auth.User(r.Context()).ID, req.Cursors)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// people suggests who to share a list with (see store.SearchPeople).
func (s *Server) people(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	if len([]rune(q)) > 50 {
		writeErr(w, http.StatusBadRequest, "search text is too long")
		return
	}
	ps, err := s.store.SearchPeople(r.Context(), auth.User(r.Context()).ID, q, s.auth != nil && s.auth.OpenSignup())
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"people": ps})
}

// validIDs answers 404 for an id in the address that is not an id: nothing has that name, and the database would
// call it an error of ours.
func validIDs(w http.ResponseWriter, ids ...string) bool {
	for _, id := range ids {
		if !merge.ValidID(id) {
			writeErr(w, http.StatusNotFound, "not found")
			return false
		}
	}
	return true
}

func (s *Server) members(w http.ResponseWriter, r *http.Request) {
	if !validIDs(w, r.PathValue("id")) {
		return
	}
	ms, err := s.store.ListMembers(r.Context(), auth.User(r.Context()).ID, r.PathValue("id"))
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"members": ms})
}

type shareReq struct {
	Role string `json:"role"`
}

func (s *Server) shareWith(w http.ResponseWriter, r *http.Request) {
	var req shareReq
	if !decode(w, r, &req) {
		return
	}
	if req.Role != "editor" && req.Role != "helper" && req.Role != "viewer" {
		writeErr(w, http.StatusBadRequest, "role must be editor, helper or viewer")
		return
	}
	me := auth.User(r.Context())
	target, err := s.store.UserByUsername(r.Context(), r.PathValue("username"))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "no such user (they need to sign in to ToDone once first)")
		return
	}
	if err != nil {
		storeErr(w, err)
		return
	}
	if target.ID == me.ID {
		writeErr(w, http.StatusBadRequest, "you already own this list")
		return
	}
	listID := r.PathValue("id")
	was, _ := s.store.MemberRole(r.Context(), listID, target.ID) // "" when this is a new person on the list
	if err := s.store.SetMember(r.Context(), me.ID, listID, target.ID, req.Role); err != nil {
		storeErr(w, err)
		return
	}
	if was == "" {
		go s.notifyShared(me, target, listID, req.Role) // after the answer: a slow push service must not slow sharing
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) unshare(w http.ResponseWriter, r *http.Request) {
	if !validIDs(w, r.PathValue("id"), r.PathValue("userID")) {
		return
	}
	if err := s.store.RemoveMember(r.Context(), auth.User(r.Context()).ID, r.PathValue("id"), r.PathValue("userID")); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// taskHistory is what happened to one task. It is asked for when someone opens History, and never synced.
func (s *Server) taskHistory(w http.ResponseWriter, r *http.Request) {
	if !validIDs(w, r.PathValue("id")) {
		return
	}
	h, err := s.store.History(r.Context(), auth.User(r.Context()).ID, r.PathValue("id"), r.URL.Query().Get("before"))
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h)
}

func (s *Server) conflicts(w http.ResponseWriter, r *http.Request) {
	cs, err := s.store.Conflicts(r.Context(), auth.User(r.Context()).ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"conflicts": cs})
}

func (s *Server) dismissConflict(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad id")
		return
	}
	if err := s.store.DismissConflict(r.Context(), auth.User(r.Context()).ID, id); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- live updates ----

// fanout turns a store event into nudges for the people who can see the list
// (and, for access changes, the person whose access changed: they may no
// longer be in the audience).
func (s *Server) fanout(e store.Event) {
	ctx, cancel := context.WithTimeout(context.Background(), notifyTimeout)
	defer cancel()
	users := map[string]bool{}
	if e.UserID != "" {
		users[e.UserID] = true
	}
	aud, err := s.store.Audience(ctx, e.ListID)
	if err != nil {
		slog.Warn("audience lookup", "list", e.ListID, "err", err)
	}
	for _, u := range aud {
		users[u] = true
	}
	kind := "list"
	if e.UserID != "" {
		kind = "access"
	}
	msg, _ := json.Marshal(map[string]any{"type": kind, "list": e.ListID, "version": e.Version})
	for u := range users {
		s.hub.Publish(u, msg)
	}
}

// events is a server-sent-events stream. It carries no data, only "something
// changed, pull": the pull endpoint stays the single source of truth, so a
// dropped or missed event can only delay an update.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	sub, cancel := s.hub.Subscribe(auth.User(r.Context()).ID)
	if sub == nil {
		writeErr(w, http.StatusTooManyRequests, "too many open streams")
		return
	}
	defer cancel()

	// A stream outlives any server write timeout.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("X-Accel-Buffering", "no")
	fmt.Fprint(w, "retry: 3000\nevent: hello\ndata: {}\n\n")
	flusher.Flush()

	// A stream is opened once and can live for days. Re-check the session on
	// every keepalive so signing out, an admin's revoke or expiry ends it.
	token := ""
	if c, err := r.Cookie(auth.SessionCookie); err == nil {
		token = c.Value
	}
	t := time.NewTicker(s.ping)
	defer t.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case msg := <-sub.C:
			fmt.Fprintf(w, "event: sync\ndata: %s\n\n", msg)
			flusher.Flush()
		case <-t.C:
			if !s.auth.StillValid(r.Context(), token) {
				return
			}
			fmt.Fprint(w, ": ping\n\n") // keeps idle proxies from closing the stream
			flusher.Flush()
		}
	}
}

// requestFrom is the address a request came from as the proxies in front report it (X-Forwarded-For, which a client can
// add to), else the connection's own. It is written down for a person to read, never used to allow or refuse anything.
func requestFrom(r *http.Request) string {
	if f := r.Header.Get("X-Forwarded-For"); f != "" {
		return f
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
