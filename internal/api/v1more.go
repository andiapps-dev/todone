package api

import (
	"encoding/json"
	"net/http"
	"strconv"

	"todone-web-api/internal/auth"
	"todone-web-api/internal/store"
)

// More of the public API: tasks across lists, the Trash, members, categories, and the Idempotency-Key guard.

var categoryFieldNames = map[string]string{"name": "name", "color": "color"}

// idemBegin guards a request that makes something. Without an Idempotency-Key header (or with the caller's own id) it does
// nothing. With one, the same key sent again for a different request is refused (422) instead of answering with what the
// first one made; otherwise it returns what to call once the thing is made, which remembers the request for a day.
func (s *Server) idemBegin(w http.ResponseWriter, r *http.Request, route string, in map[string]json.RawMessage) (done func(), ok bool) {
	key := r.Header.Get("Idempotency-Key")
	if _, own := in["id"]; key == "" || own {
		return func() {}, true
	}
	u := auth.User(r.Context())
	canon, _ := json.Marshal(in) // keys are written in order, so the same request is the same bytes
	hash := store.RequestHash(r.Method, route, string(canon))
	seen, same, err := s.store.IdempotencyCheck(r.Context(), u.ID, route, key, hash)
	if err != nil {
		s.v1Err(w, err)
		return nil, false
	}
	if seen && !same {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{
			"error": "this Idempotency-Key was already used for a different request; use a new key for a new request",
			"code":  "idempotency_mismatch",
		})
		return nil, false
	}
	return func() {
		if err := s.store.IdempotencyRecord(r.Context(), u.ID, route, key, hash); err != nil {
			s.v1Err(w, err) // too late to change the answer; it is logged
		}
	}, true
}

func (s *Server) v1AllTasks(w http.ResponseWriter, r *http.Request) {
	u := auth.User(r.Context())
	f, limit, cursor, ok := queryFilter(w, r, u.ID)
	if !ok {
		return
	}
	ts, next, err := s.store.APITasksAll(r.Context(), u.ID, f, cursor, limit)
	if err != nil {
		s.v1Err(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": ts, "next": nilIfEmpty(next)})
}

func (s *Server) v1Trash(w http.ResponseWriter, r *http.Request) {
	t, err := s.store.APITrash(r.Context(), auth.User(r.Context()).ID)
	if err != nil {
		s.v1Err(w, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) v1RestoreTask(w http.ResponseWriter, r *http.Request) {
	t, err := s.store.APIRestoreTask(r.Context(), auth.User(r.Context()).ID, r.PathValue("id"))
	if err != nil {
		s.v1Err(w, err)
		return
	}
	w.Header().Set("ETag", t.ETag)
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) v1RestoreList(w http.ResponseWriter, r *http.Request) {
	l, err := s.store.APIRestoreList(r.Context(), auth.User(r.Context()).ID, r.PathValue("id"))
	if err != nil {
		s.v1Err(w, err)
		return
	}
	writeJSON(w, http.StatusOK, l)
}

// v1Members says who a list is shared with, so an assignee can be named by id. Anyone who can see the list may ask.
func (s *Server) v1Members(w http.ResponseWriter, r *http.Request) {
	u := auth.User(r.Context())
	l, err := s.store.APIList(r.Context(), u.ID, r.PathValue("id"))
	if err != nil {
		s.v1Err(w, err)
		return
	}
	ms, err := s.store.ListMembers(r.Context(), u.ID, l.ID)
	if err != nil {
		s.v1Err(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"owner": l.Owner, "members": ms})
}

func (s *Server) v1CreateCategory(w http.ResponseWriter, r *http.Request) {
	in, ok := readBody(w, r, categoryFieldNames, "id")
	if !ok {
		return
	}
	id, ok := idFor(r, in, "categories:"+r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad id or Idempotency-Key")
		return
	}
	if _, has := in["name"]; !has {
		writeErr(w, http.StatusBadRequest, "name is required")
		return
	}
	done, ok := s.idemBegin(w, r, "categories:"+r.PathValue("id"), in)
	if !ok {
		return
	}
	c, dup, err := s.store.APICreateCategory(r.Context(), auth.User(r.Context()).ID, r.PathValue("id"), id, stored(in, categoryFieldNames))
	if err != nil {
		s.v1Err(w, err)
		return
	}
	done()
	s.created(w, r, dup, c)
}

func (s *Server) v1PatchCategory(w http.ResponseWriter, r *http.Request) {
	in, ok := readBody(w, r, categoryFieldNames)
	if !ok {
		return
	}
	c, err := s.store.APIPatchCategory(r.Context(), auth.User(r.Context()).ID, r.PathValue("id"), stored(in, categoryFieldNames))
	if err != nil {
		s.v1Err(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) v1DeleteCategory(w http.ResponseWriter, r *http.Request) {
	if err := s.store.APIDeleteCategory(r.Context(), auth.User(r.Context()).ID, r.PathValue("id")); err != nil {
		s.v1Err(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- keys: rename and rotate (a signed-in browser only) ----

func (s *Server) tokenRename(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad id")
		return
	}
	var b struct {
		Label string `json:"label"`
	}
	if !decode(w, r, &b) {
		return
	}
	t, err := s.store.RenameToken(r.Context(), auth.User(r.Context()).ID, id, b.Label)
	if err != nil {
		s.v1Err(w, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

// tokenRotate gives a key a new secret and ends the old one: the same name, access and lists, the secret shown once.
func (s *Server) tokenRotate(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad id")
		return
	}
	secret, t, err := s.store.RotateToken(r.Context(), auth.User(r.Context()).ID, id)
	if err != nil {
		s.v1Err(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": secret, "item": t})
}
