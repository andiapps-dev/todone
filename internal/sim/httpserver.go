package sim

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"todone-web-api/internal/merge"
	"todone-web-api/internal/store"
)

// HTTPServer is a Server that talks to the real API over HTTP as one signed-in
// user (the session cookie identifies them; the userID argument is ignored).
// Running the simulation through it exercises sessions, JSON encoding, request
// limits and routing, not just the store.
type HTTPServer struct {
	Base   string
	Token  string
	Cookie string // session cookie name
	Client *http.Client
}

func (h *HTTPServer) client() *http.Client {
	if h.Client != nil {
		return h.Client
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (h *HTTPServer) call(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, h.Base+path, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.AddCookie(&http.Cookie{Name: h.Cookie, Value: h.Token})
	res, err := h.client().Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode == http.StatusNoContent {
		return nil
	}
	if res.StatusCode != http.StatusOK {
		return &HTTPError{Status: res.StatusCode, Body: string(b)}
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

// HTTPError carries the status so callers can tell "refused" from "unreachable".
type HTTPError struct {
	Status int
	Body   string
}

func (e *HTTPError) Error() string { return fmt.Sprintf("HTTP %d: %s", e.Status, e.Body) }

func (h *HTTPServer) Push(ctx context.Context, _ string, cs []merge.Change) ([]store.ChangeResult, error) {
	var out struct {
		Results []store.ChangeResult `json:"results"`
	}
	if err := h.call(ctx, "POST", "/api/sync/push", map[string]any{"changes": cs}, &out); err != nil {
		return nil, err
	}
	return out.Results, nil
}

func (h *HTTPServer) Pull(ctx context.Context, _ string, cur map[string]int64) (store.PullResult, error) {
	if cur == nil {
		cur = map[string]int64{}
	}
	var out store.PullResult
	err := h.call(ctx, "POST", "/api/sync/pull", map[string]any{"cursors": cur}, &out)
	return out, err
}

// HTTPAdmin is an Admin over the API. It needs each actor's session and each
// user's username (sharing is addressed by username).
type HTTPAdmin struct {
	Base      string
	Cookie    string
	Tokens    map[string]string // user id -> session token
	Usernames map[string]string // user id -> username
}

func (a *HTTPAdmin) as(userID string) *HTTPServer {
	return &HTTPServer{Base: a.Base, Cookie: a.Cookie, Token: a.Tokens[userID]}
}

func (a *HTTPAdmin) SetMember(ctx context.Context, ownerID, listID, userID, role string) error {
	return a.as(ownerID).call(ctx, "PUT", "/api/lists/"+listID+"/members/"+url.PathEscape(a.Usernames[userID]), map[string]string{"role": role}, nil)
}

func (a *HTTPAdmin) RemoveMember(ctx context.Context, actorID, listID, userID string) error {
	return a.as(actorID).call(ctx, "DELETE", "/api/lists/"+listID+"/members/"+userID, nil, nil)
}

func (a *HTTPAdmin) Conflicts(ctx context.Context, userID string) ([]store.Conflict, error) {
	var out struct {
		Conflicts []store.Conflict `json:"conflicts"`
	}
	err := a.as(userID).call(ctx, "GET", "/api/conflicts", nil, &out)
	return out.Conflicts, err
}
