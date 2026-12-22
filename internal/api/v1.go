package api

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"todone-web-api/internal/auth"
	"todone-web-api/internal/store"
)

// The public API, /api/v1: what a person's own scripts and tools call with an API key. It is described by
// openapi/v1.json (served at /api/v1/openapi.json), and a test fails if that file and the routes below differ.
//
// Every route is listed once, in v1Routes, with what a key needs to use it; the router, the credentials tests and the
// spec check all read that one table.

//go:embed openapi/v1.json
var openAPIV1 []byte

// v1Route is one route of the public API.
type v1Route struct {
	Method, Path string
	// Need is the access a key must hold ("capture", "read" or "write"), "" for any key, or "cookie" for routes only a
	// signed-in browser may use (keys cannot manage keys), or "public" for no sign-in at all.
	Need    string
	Handler func(s *Server) http.HandlerFunc
}

const (
	needAnyKey = ""
	needCookie = "cookie"
	needPublic = "public"
)

// v1Routes is the whole public API.
func (s *Server) v1Routes() []v1Route {
	return []v1Route{
		{"GET", "/api/v1/openapi.json", needPublic, func(s *Server) http.HandlerFunc { return s.v1Spec }},
		{"GET", "/api/v1/me", needAnyKey, func(s *Server) http.HandlerFunc { return s.v1Me }},
		{"GET", "/api/v1/tasks", store.ScopeRead, func(s *Server) http.HandlerFunc { return s.v1AllTasks }},
		{"GET", "/api/v1/trash", store.ScopeRead, func(s *Server) http.HandlerFunc { return s.v1Trash }},
		{"POST", "/api/v1/tasks/{id}/restore", store.ScopeWrite, func(s *Server) http.HandlerFunc { return s.v1RestoreTask }},
		{"POST", "/api/v1/lists/{id}/restore", store.ScopeWrite, func(s *Server) http.HandlerFunc { return s.v1RestoreList }},
		{"GET", "/api/v1/lists/{id}/members", store.ScopeRead, func(s *Server) http.HandlerFunc { return s.v1Members }},
		{"POST", "/api/v1/lists/{id}/categories", store.ScopeWrite, func(s *Server) http.HandlerFunc { return s.v1CreateCategory }},
		{"PATCH", "/api/v1/categories/{id}", store.ScopeWrite, func(s *Server) http.HandlerFunc { return s.v1PatchCategory }},
		{"DELETE", "/api/v1/categories/{id}", store.ScopeWrite, func(s *Server) http.HandlerFunc { return s.v1DeleteCategory }},
		{"GET", "/api/v1/capture/targets", store.ScopeCapture, func(s *Server) http.HandlerFunc { return s.captureTargets }},
		{"POST", "/api/v1/capture", store.ScopeCapture, func(s *Server) http.HandlerFunc { return s.capture }},
		{"POST", "/api/v1/capture/say", store.ScopeCapture, func(s *Server) http.HandlerFunc { return s.say }},
		{"POST", "/api/v1/capture/say/{id}/undo", store.ScopeCapture, func(s *Server) http.HandlerFunc { return s.sayUndo }},
		{"GET", "/api/v1/lists", store.ScopeRead, func(s *Server) http.HandlerFunc { return s.v1Lists }},
		{"POST", "/api/v1/lists", store.ScopeWrite, func(s *Server) http.HandlerFunc { return s.v1CreateList }},
		{"GET", "/api/v1/lists/{id}", store.ScopeRead, func(s *Server) http.HandlerFunc { return s.v1List }},
		{"PATCH", "/api/v1/lists/{id}", store.ScopeWrite, func(s *Server) http.HandlerFunc { return s.v1PatchList }},
		{"DELETE", "/api/v1/lists/{id}", store.ScopeWrite, func(s *Server) http.HandlerFunc { return s.v1DeleteList }},
		{"GET", "/api/v1/lists/{id}/tasks", store.ScopeRead, func(s *Server) http.HandlerFunc { return s.v1Tasks }},
		{"POST", "/api/v1/lists/{id}/tasks", store.ScopeWrite, func(s *Server) http.HandlerFunc { return s.v1CreateTask }},
		{"GET", "/api/v1/lists/{id}/categories", store.ScopeRead, func(s *Server) http.HandlerFunc { return s.v1Categories }},
		{"GET", "/api/v1/tasks/{id}", store.ScopeRead, func(s *Server) http.HandlerFunc { return s.v1Task }},
		{"PATCH", "/api/v1/tasks/{id}", store.ScopeWrite, func(s *Server) http.HandlerFunc { return s.v1PatchTask }},
		{"DELETE", "/api/v1/tasks/{id}", store.ScopeWrite, func(s *Server) http.HandlerFunc { return s.v1DeleteTask }},
		{"POST", "/api/v1/tasks/{id}/complete", store.ScopeWrite, func(s *Server) http.HandlerFunc { return s.v1Complete }},
		{"POST", "/api/v1/tasks/{id}/reopen", store.ScopeWrite, func(s *Server) http.HandlerFunc { return s.v1Reopen }},
		{"GET", "/api/v1/tasks/{id}/subtasks", store.ScopeRead, func(s *Server) http.HandlerFunc { return s.v1Subtasks }},
		{"POST", "/api/v1/tasks/{id}/subtasks", store.ScopeWrite, func(s *Server) http.HandlerFunc { return s.v1CreateSubtask }},
		{"GET", "/api/v1/tasks/{id}/reminders", store.ScopeRead, func(s *Server) http.HandlerFunc { return s.v1Reminders }},
		{"POST", "/api/v1/tasks/{id}/reminders", store.ScopeWrite, func(s *Server) http.HandlerFunc { return s.v1CreateReminder }},
		{"DELETE", "/api/v1/reminders/{id}", store.ScopeWrite, func(s *Server) http.HandlerFunc { return s.v1DeleteReminder }},
		{"GET", "/api/v1/tasks/{id}/attachments", store.ScopeRead, func(s *Server) http.HandlerFunc { return s.v1Attachments }},
		{"POST", "/api/v1/tasks/{id}/attachments", store.ScopeWrite, func(s *Server) http.HandlerFunc { return s.v1AddAttachment }},
		{"GET", "/api/v1/attachments/{id}", store.ScopeRead, func(s *Server) http.HandlerFunc { return s.v1DownloadAttachment }},
		{"DELETE", "/api/v1/attachments/{id}", store.ScopeWrite, func(s *Server) http.HandlerFunc { return s.v1DeleteAttachment }},
		{"GET", "/api/v1/tasks/{id}/history", store.ScopeRead, func(s *Server) http.HandlerFunc { return s.taskHistory }},
		{"GET", "/api/v1/changes", store.ScopeRead, func(s *Server) http.HandlerFunc { return s.v1Changes }},
		{"GET", "/api/v1/keys", needCookie, func(s *Server) http.HandlerFunc { return s.tokensList }},
		{"POST", "/api/v1/keys", needCookie, func(s *Server) http.HandlerFunc { return s.tokensCreate }},
		{"PATCH", "/api/v1/keys/{id}", needCookie, func(s *Server) http.HandlerFunc { return s.tokenRename }},
		{"POST", "/api/v1/keys/{id}/rotate", needCookie, func(s *Server) http.HandlerFunc { return s.tokenRotate }},
		{"GET", "/api/v1/keys/events", needCookie, func(s *Server) http.HandlerFunc { return s.tokenEvents }},
		{"DELETE", "/api/v1/keys/{id}", needCookie, func(s *Server) http.HandlerFunc { return s.tokensDelete }},
	}
}

func (s *Server) v1Handler() http.Handler {
	sub := http.NewServeMux()
	for _, r := range s.v1Routes() {
		h := r.Handler(s)
		var next http.Handler
		switch r.Need {
		case needPublic:
			next = h
		case needCookie:
			// Only the cookie opens these, so the guard's exemption for a request that carries a bearer header must not
			// apply: a page could add a junk Authorization header to ride the cookie. Same-origin rules apply, always.
			next = s.crossSiteGuard(s.auth.Require(s.limit(h)))
		default:
			next = s.auth.RequireOrToken(r.Need, s.keyLimit(s.limit(h)))
		}
		sub.Handle(r.Method+" "+r.Path, next)
	}
	return v1Envelope(sub)
}

// keyLimit counts a request against the key that made it: reads and writes have their own allowance, so a script that
// polls cannot use up what it needs to write, and neither slows the person's own app, which has no key. Reads are also
// counted against everything the person's keys read between them. Every answer says what is left (RateLimit-*).
func (s *Server) keyLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id, ok := auth.KeyID(r.Context()); ok {
			l := s.keyWrites
			read := r.Method == http.MethodGet || r.Method == http.MethodHead
			if read {
				l = s.keyReads
			}
			ok, wait, left := l.takeInfo(strconv.FormatInt(id, 10))
			h := w.Header()
			h.Set("RateLimit-Limit", strconv.Itoa(int(l.burst)))
			h.Set("RateLimit-Remaining", strconv.Itoa(int(left)))
			h.Set("RateLimit-Reset", strconv.Itoa(l.untilFull(left)))
			if ok && read {
				ok, wait, _ = s.personKeyReads.takeInfo(auth.User(r.Context()).ID)
			}
			if !ok {
				h.Set("RateLimit-Remaining", "0")
				h.Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
				writeErr(w, http.StatusTooManyRequests, "too many requests from this key; try again shortly")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) v1Spec(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "public, max-age=300")
	_, _ = w.Write(openAPIV1)
}

// v1Me says whose key this is: the one call that works with any key, to check it before doing anything else.
func (s *Server) v1Me(w http.ResponseWriter, r *http.Request) {
	u := auth.User(r.Context())
	scopes, viaKey := auth.KeyScopes(r.Context())
	if !viaKey {
		scopes = store.Scopes // a signed-in browser is not limited
	}
	var lists []string // the lists a limited key is confined to; null is all of them
	if viaKey {
		lists = auth.KeyLists(r.Context())
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": u.ID, "username": u.Username, "displayName": u.DisplayName, "scopes": scopes, "lists": lists})
}

// v1Envelope gives every error of the public API one shape, whoever wrote it (a handler, the sign-in check, the
// router's own 404 and 405): {"error": {"code": "not_found", "message": "..."}}.
func v1Envelope(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &bufferedResponse{header: http.Header{}, code: http.StatusOK}
		next.ServeHTTP(rec, r)
		h := w.Header()
		for k, v := range rec.header {
			h[k] = v
		}
		body := rec.body.Bytes()
		if rec.code >= 400 {
			body = envelopeBody(rec.code, body)
			h.Set("Content-Type", "application/json")
			h.Del("Content-Length")
		}
		w.WriteHeader(rec.code)
		_, _ = w.Write(body)
	})
}

// bufferedResponse holds a reply until v1Envelope has seen it.
type bufferedResponse struct {
	header http.Header
	code   int
	body   bytes.Buffer
}

func (b *bufferedResponse) Header() http.Header         { return b.header }
func (b *bufferedResponse) WriteHeader(c int)           { b.code = c }
func (b *bufferedResponse) Write(p []byte) (int, error) { return b.body.Write(p) }

var errorCodes = map[int]string{
	400: "invalid", 401: "unauthorized", 403: "forbidden", 404: "not_found", 405: "method_not_allowed",
	408: "timeout", 409: "conflict", 412: "precondition_failed", 413: "too_large", 422: "invalid", 426: "client_outdated", 429: "rate_limited",
}

func envelopeBody(status int, body []byte) []byte {
	var in struct {
		Error any    `json:"error"`
		Code  string `json:"code"`
	}
	msg := "" // the router's own plain-text replies ("404 page not found") say nothing more than the status
	if json.Unmarshal(body, &in) == nil {
		if m, ok := in.Error.(string); ok {
			msg = m
		}
		if _, ok := in.Error.(map[string]any); ok {
			return body // already in the shape
		}
	}
	code := in.Code
	if code == "" {
		code = errorCodes[status]
	}
	if code == "" {
		code = "internal_error"
		if status < 500 {
			code = "invalid"
		}
	}
	if status >= 500 {
		msg = "internal error"
	}
	if msg == "" {
		msg = strings.ToLower(http.StatusText(status))
	}
	out, _ := json.Marshal(map[string]any{"error": map[string]string{"code": code, "message": msg}})
	return append(out, '\n')
}

// crossSiteGuard applies the same-origin check to a request that changes something, whatever headers it carries.
func (s *Server) crossSiteGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if s.refuseCrossSite(w, r) {
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
