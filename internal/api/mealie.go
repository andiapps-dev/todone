package api

import (
	"errors"
	"log/slog"
	"net/http"

	"todone-web-api/internal/auth"
	"todone-web-api/internal/mealie"
)

// SetMealie connects the server to a Mealie, so people can import a recipe's ingredients. With none, the app is told
// there is nothing to offer and the endpoints answer 404.
func (s *Server) SetMealie(c *mealie.Client) { s.mealie = c }

// mealieErr says what went wrong in words a person can act on, without passing on anything Mealie said.
func mealieErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, mealie.ErrNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
	case errors.Is(err, mealie.ErrRefused):
		slog.Warn("mealie refused the token")
		writeErr(w, http.StatusBadGateway, "Mealie did not accept this server's access token. Ask whoever runs ToDone to check it.")
	default:
		writeErr(w, http.StatusBadGateway, "Mealie could not be reached. Try again in a moment.")
	}
}

// mealieAllowed is false (and the reply is already written) when there is no Mealie, or this person is asking too fast.
// Each request here becomes a request to Mealie, so it is counted against the person's allowance like a write.
func (s *Server) mealieAllowed(w http.ResponseWriter, r *http.Request) bool {
	if s.mealie == nil {
		writeErr(w, http.StatusNotFound, "Mealie is not set up on this server")
		return false
	}
	if ok, _ := s.writes.take(auth.User(r.Context()).ID); !ok {
		writeErr(w, http.StatusTooManyRequests, "too many requests at once; try again shortly")
		return false
	}
	return true
}

func (s *Server) mealieSearch(w http.ResponseWriter, r *http.Request) {
	if !s.mealieAllowed(w, r) {
		return
	}
	found, err := s.mealie.Search(r.Context(), r.URL.Query().Get("q"))
	if err != nil {
		mealieErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recipes": found})
}

func (s *Server) mealieRecipe(w http.ResponseWriter, r *http.Request) {
	if !s.mealieAllowed(w, r) {
		return
	}
	d, err := s.mealie.Get(r.Context(), r.PathValue("slug"))
	if err != nil {
		mealieErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// mealieImage passes on a recipe's small picture: the app only loads images from this site, and the access token
// must not reach the browser.
func (s *Server) mealieImage(w http.ResponseWriter, r *http.Request) {
	if !s.mealieAllowed(w, r) {
		return
	}
	b, ct, err := s.mealie.Image(r.Context(), r.PathValue("id"))
	if err != nil {
		mealieErr(w, err)
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(b)
}
