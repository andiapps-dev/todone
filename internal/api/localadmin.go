package api

import (
	"errors"
	"net/http"
	"strings"

	"todone-web-api/internal/auth"
	"todone-web-api/internal/merge"
	"todone-web-api/internal/store"
)

// An admin of a server that signs people in itself (AUTH_MODE=local) adds people and hands them one-time links. None
// of this exists when an identity provider decides who may sign in: those routes answer 404.

func (s *Server) localOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.auth.IsLocal() {
			writeErr(w, http.StatusNotFound, "this server signs people in through an identity provider")
			return
		}
		next(w, r)
	}
}

type newPerson struct {
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	IsAdmin     bool   `json:"isAdmin"`
}

// adminAddPerson makes an account with no password and returns the link its owner opens to choose one.
func (s *Server) adminAddPerson(w http.ResponseWriter, r *http.Request) {
	var in newPerson
	if !decode(w, r, &in) {
		return
	}
	name := strings.ToLower(strings.TrimSpace(in.Username))
	if !auth.ValidUsername(name) {
		writeErr(w, http.StatusBadRequest, "usernames are 2 to 32 letters, numbers, dots, dashes or underscores")
		return
	}
	display := strings.TrimSpace(in.DisplayName)
	if display == "" {
		display = name
	}
	if len([]rune(display)) > 60 {
		writeErr(w, http.StatusBadRequest, "that name is too long")
		return
	}
	u, err := s.store.CreateLocalUser(r.Context(), name, display, in.IsAdmin)
	if errors.Is(err, store.ErrUsernameTaken) {
		writeErr(w, http.StatusConflict, "that username is taken")
		return
	}
	if err != nil {
		storeErr(w, err)
		return
	}
	s.sendLink(w, r, u.ID, store.LinkInvite, http.StatusCreated, map[string]any{"id": u.ID, "username": u.Username})
}

// adminResetLink gives a person who lost their password a fresh link; the old password stops working once it is used.
func (s *Server) adminResetLink(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !merge.ValidID(id) {
		writeErr(w, http.StatusBadRequest, "bad user id")
		return
	}
	lu, err := s.store.LocalUserByID(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	if lu.Disabled {
		// The link would open as "expired" (a blocked person cannot use one), and look like a fault. Unblocking comes first.
		writeErr(w, http.StatusConflict, "this person is blocked; unblock them before sending a link")
		return
	}
	kind := store.LinkReset
	if lu.PasswordHash == "" {
		kind = store.LinkInvite
	}
	s.sendLink(w, r, id, kind, http.StatusOK, map[string]any{"id": id, "username": lu.Username})
}

func (s *Server) sendLink(w http.ResponseWriter, r *http.Request, userID, kind string, code int, out map[string]any) {
	secret, err := s.store.CreateLink(r.Context(), userID, kind, auth.User(r.Context()).ID, auth.InviteTTL)
	if err != nil {
		storeErr(w, err)
		return
	}
	out["link"] = s.auth.LinkURL(secret)
	out["expiresInDays"] = int(auth.InviteTTL.Hours() / 24)
	writeJSON(w, code, out)
}

// adminSetRole makes a local person an admin, or takes that away.
func (s *Server) adminSetRole(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !merge.ValidID(id) {
		writeErr(w, http.StatusBadRequest, "bad user id")
		return
	}
	var in struct {
		IsAdmin bool `json:"isAdmin"`
	}
	if !decode(w, r, &in) {
		return
	}
	switch err := s.store.SetLocalAdmin(r.Context(), id, in.IsAdmin); {
	case errors.Is(err, store.ErrLastAdmin):
		writeErr(w, http.StatusConflict, err.Error())
	case err != nil:
		storeErr(w, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// adminSetName changes the name shown for a local person. An empty name goes back to the username.
func (s *Server) adminSetName(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !merge.ValidID(id) {
		writeErr(w, http.StatusBadRequest, "bad user id")
		return
	}
	var in struct {
		DisplayName string `json:"displayName"`
	}
	if !decode(w, r, &in) {
		return
	}
	lu, err := s.store.LocalUserByID(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	name := strings.TrimSpace(in.DisplayName)
	if name == "" {
		name = lu.Username
	}
	if len([]rune(name)) > 60 {
		writeErr(w, http.StatusBadRequest, "that name is too long")
		return
	}
	if err := s.store.SetLocalDisplayName(r.Context(), id, name); err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"displayName": name})
}
