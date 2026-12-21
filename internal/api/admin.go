package api

import (
	"errors"
	"net/http"

	"todone-web-api/internal/auth"
	"todone-web-api/internal/merge"
	"todone-web-api/internal/store"
)

// adminOnly lets a request through only for administrators. Run it after auth.Require, which supplies the user.
func (s *Server) adminOnly(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !auth.User(r.Context()).IsAdmin {
			writeErr(w, http.StatusForbidden, "admins only")
			return
		}
		next(w, r)
	})
}

func (s *Server) adminUsers(w http.ResponseWriter, r *http.Request) {
	us, err := s.store.AdminUsers(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": us})
}

func (s *Server) adminRevoke(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !merge.ValidID(id) {
		writeErr(w, http.StatusBadRequest, "bad user id")
		return
	}
	if id == auth.User(r.Context()).ID {
		writeErr(w, http.StatusBadRequest, "you cannot revoke your own access")
		return
	}
	if err := s.store.RevokeUser(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrLastAdmin) {
			writeErr(w, http.StatusConflict, err.Error())
			return
		}
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) adminRestore(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !merge.ValidID(id) {
		writeErr(w, http.StatusBadRequest, "bad user id")
		return
	}
	if err := s.store.RestoreUser(r.Context(), id); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
