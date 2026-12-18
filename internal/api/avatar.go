package api

import (
	"bytes"
	"image"
	"image/jpeg"
	"io"
	"net/http"

	"todone-web-api/internal/auth"
	"todone-web-api/internal/store"
)

// maxAvatarSide is the largest picture accepted; the app sends 128 pixels.
const maxAvatarSide = 512

// avatarGet is the signed-in person's own picture. The app puts the picture's version in the address, so a
// changed picture is a new address and the old one can be cached for good.
func (s *Server) avatarGet(w http.ResponseWriter, r *http.Request) {
	b, err := s.store.Avatar(r.Context(), auth.User(r.Context()).ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(b)
}

// avatarPut keeps the JPEG sent as the body. It is decoded here, so nothing but a real, small JPEG is ever stored
// (and so served back with an image type).
func (s *Server) avatarPut(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, store.MaxAvatarBytes)
	b, err := io.ReadAll(r.Body)
	if err != nil {
		writeErr(w, http.StatusRequestEntityTooLarge, "that picture is too big")
		return
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width > maxAvatarSide || cfg.Height > maxAvatarSide {
		writeErr(w, http.StatusBadRequest, "send a JPEG picture no bigger than 512 pixels")
		return
	}
	if _, _, err := image.Decode(bytes.NewReader(b)); err != nil {
		writeErr(w, http.StatusBadRequest, "send a JPEG picture no bigger than 512 pixels")
		return
	}
	u := auth.User(r.Context())
	v, err := s.store.SetAvatar(r.Context(), u.ID, b)
	if err != nil {
		storeErr(w, err)
		return
	}
	// The user on the request was read before the change, so say the new version here rather than echoing it.
	u.AvatarV = v
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) avatarDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.store.ClearAvatar(r.Context(), auth.User(r.Context()).ID); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
