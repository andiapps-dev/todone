package api

import (
	"bytes"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	"todone-web-api/internal/attach"
	"todone-web-api/internal/auth"
	"todone-web-api/internal/store"
)

// maxThumbBytes is the largest thumbnail kept: it is a small picture the device made, for lists.
const maxThumbBytes = 256 << 10

// attachmentsConfig is what the app is told it may do: absent when this server keeps no files.
type attachmentsConfig struct {
	MaxBytes   int64 `json:"maxBytes"`
	MaxPerTask int   `json:"maxPerTask"`
}

func (s *Server) attachmentsConfig() *attachmentsConfig {
	a := s.store.Attachments()
	if a.Blobs == nil {
		return nil
	}
	return &attachmentsConfig{MaxBytes: a.MaxBytes, MaxPerTask: a.MaxPerTask}
}

// blobPut keeps the file sent as the body under its hash (checked on the way in) for someone who can add files to the
// list. The row that attaches it to a task is synced separately and is only accepted once the file is here.
func (s *Server) blobPut(w http.ResponseWriter, r *http.Request) {
	a := s.store.Attachments()
	if a.Blobs == nil {
		writeErr(w, http.StatusNotFound, "attachments are not set up on this server")
		return
	}
	hash := r.PathValue("sha")
	if !attach.ValidHash(hash) {
		writeErr(w, http.StatusBadRequest, "not a SHA-256 hash")
		return
	}
	if !s.mayAttach(w, r) {
		return
	}
	max := a.MaxBytes
	if max <= 0 {
		max = 25 << 20
	}
	if r.ContentLength > max {
		writeErr(w, http.StatusRequestEntityTooLarge, "that file is too big")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, max+1)
	n, err := a.Blobs.Put(hash, r.Body, max)
	switch {
	case errors.Is(err, attach.ErrTooBig):
		writeErr(w, http.StatusRequestEntityTooLarge, "that file is too big")
	case errors.Is(err, attach.ErrMismatch):
		writeErr(w, http.StatusBadRequest, "the file does not match its hash")
	case err != nil:
		writeErr(w, http.StatusInternalServerError, "could not keep the file")
	default:
		if err := s.store.RecordBlobUpload(r.Context(), auth.User(r.Context()).ID, hash); err != nil {
			writeErr(w, http.StatusInternalServerError, "could not keep the file")
			return
		}
		writeJSON(w, http.StatusOK, map[string]int64{"size": n})
	}
}

// thumbPut keeps a small picture for the file named by the hash. It must be a real image no bigger than maxThumbBytes.
func (s *Server) thumbPut(w http.ResponseWriter, r *http.Request) {
	a := s.store.Attachments()
	if a.Blobs == nil {
		writeErr(w, http.StatusNotFound, "attachments are not set up on this server")
		return
	}
	hash := r.PathValue("sha")
	if !attach.ValidHash(hash) {
		writeErr(w, http.StatusBadRequest, "not a SHA-256 hash")
		return
	}
	if !s.mayAttach(w, r) {
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxThumbBytes))
	if err != nil {
		writeErr(w, http.StatusRequestEntityTooLarge, "that thumbnail is too big")
		return
	}
	if !inlineImage(http.DetectContentType(b)) {
		writeErr(w, http.StatusBadRequest, "a thumbnail must be a PNG, JPEG, GIF or WebP picture")
		return
	}
	if _, err := a.Blobs.Size(hash, true); err == nil {
		// A thumbnail is shared by every list that holds the file, so the first one stays: nobody can swap what others see.
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if _, err := a.Blobs.PutThumb(hash, bytes.NewReader(b), maxThumbBytes); err != nil {
		writeErr(w, http.StatusInternalServerError, "could not keep the thumbnail")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// mayAttach says no (and writes why) unless the person can add files to the list in the path: a stranger is told the
// list is not there, a viewer that they may only look.
func (s *Server) mayAttach(w http.ResponseWriter, r *http.Request) bool {
	if !validIDs(w, r.PathValue("id")) {
		return false
	}
	role, err := s.store.MemberRole(r.Context(), r.PathValue("id"), auth.User(r.Context()).ID)
	if err != nil {
		storeErr(w, err)
		return false
	}
	switch role {
	case "":
		writeErr(w, http.StatusNotFound, "not found")
		return false
	case "viewer":
		writeErr(w, http.StatusForbidden, "this list is read-only for you")
		return false
	}
	return true
}

// inlineImage reports whether a sniffed type is a picture a browser can show without running anything in it.
func inlineImage(t string) bool {
	switch t {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return true
	}
	return false
}

func (s *Server) attachmentGet(w http.ResponseWriter, r *http.Request) {
	s.serveAttachment(w, r, false)
}
func (s *Server) thumbGet(w http.ResponseWriter, r *http.Request) { s.serveAttachment(w, r, true) }

// serveAttachment sends an attachment (or its thumbnail) to someone on its list. What it is sent as is decided here, from
// the bytes, never from what the uploader said: only a picture or a PDF is shown in the page, and nothing is ever sent
// as something a browser would run. Everything else is a download. The address names one fixed file, so it can be
// cached for good.
func (s *Server) serveAttachment(w http.ResponseWriter, r *http.Request, thumb bool) {
	a := s.store.Attachments()
	if a.Blobs == nil {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	if !validIDs(w, r.PathValue("id"), r.PathValue("att")) {
		return
	}
	info, err := s.store.AttachmentFor(r.Context(), auth.User(r.Context()).ID, r.PathValue("id"), r.PathValue("att"))
	if err != nil || (thumb && !info.HasThumb) {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	s.writeAttachment(w, r, a.Blobs, info, thumb)
}

// writeAttachment sends the file (or its thumbnail) a row names: see serveAttachment for how its type is decided.
func (s *Server) writeAttachment(w http.ResponseWriter, r *http.Request, blobs *attach.Store, info store.AttachmentInfo, thumb bool) {
	f, err := blobs.Open(info.SHA256, thumb)
	if err != nil {
		writeErr(w, http.StatusNotFound, "the file is not available")
		return
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	sniffed := http.DetectContentType(head[:n])
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		writeErr(w, http.StatusInternalServerError, "could not read the file")
		return
	}

	h := w.Header()
	ctype, inline := "application/octet-stream", false
	switch {
	case inlineImage(sniffed):
		ctype, inline = sniffed, true
	case sniffed == "application/pdf" && !thumb:
		ctype, inline = sniffed, true
	}
	name := info.Name
	if thumb {
		name = "thumbnail"
	}
	disp := "attachment"
	if inline {
		disp = "inline"
	}
	h.Set("Content-Disposition", mime.FormatMediaType(disp, map[string]string{"filename": name})) // the name is encoded, so it cannot break the header
	h.Set("Content-Type", ctype)
	h.Set("X-Content-Type-Options", "nosniff")
	// Nothing in a download may load or run anything. A PDF cannot be shown by the browser's own viewer from a sandboxed
	// page, so it is the one thing sent without the sandbox.
	if ctype == "application/pdf" {
		h.Set("Content-Security-Policy", "default-src 'none'")
	} else {
		h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	}
	h.Set("Cache-Control", "private, max-age=31536000, immutable")
	etag := `"` + info.SHA256
	if thumb {
		etag += "-thumb"
	}
	h.Set("ETag", etag+`"`)
	http.ServeContent(w, r, "", time.Time{}, f)
}
