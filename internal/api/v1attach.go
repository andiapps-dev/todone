package api

import (
	"mime"
	"net/http"
	"strings"
	"time"

	"todone-web-api/internal/attach"
	"todone-web-api/internal/auth"
	"todone-web-api/internal/merge"
)

// The public API's files on tasks: list them, attach one (the bytes are the request body, the name is in the address),
// download one, remove one. They go through the same checks as the app's: the person's role on the list, the size limit
// and how many a task may have. A key limited to some lists reaches only those.

func (s *Server) v1Attachments(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.APIAttachments(r.Context(), auth.User(r.Context()).ID, r.PathValue("id"))
	if err != nil {
		s.v1Err(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"attachments": list})
}

func (s *Server) v1AddAttachment(w http.ResponseWriter, r *http.Request) {
	a := s.store.Attachments()
	if a.Blobs == nil {
		writeErr(w, http.StatusNotFound, "attachments are not set up on this server")
		return
	}
	u := auth.User(r.Context())
	taskID := r.PathValue("id")
	t, err := s.store.APITask(r.Context(), u.ID, taskID)
	if err != nil {
		s.v1Err(w, err)
		return
	}
	if ok, err := s.store.CanAttach(r.Context(), u.ID, t.ListID); err != nil {
		s.v1Err(w, err)
		return
	} else if !ok {
		writeErr(w, http.StatusForbidden, "this list is read-only for you")
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if name == "" {
		name = "file"
	}
	if len(name) > merge.MaxAttachmentName {
		writeErr(w, http.StatusBadRequest, "the name is too long")
		return
	}
	max := a.MaxBytes
	if r.ContentLength > max {
		writeErr(w, http.StatusRequestEntityTooLarge, "that file is too big")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, max+1)
	hash, size, err := a.Blobs.PutAny(r.Body, max)
	switch {
	case err == attach.ErrTooBig:
		writeErr(w, http.StatusRequestEntityTooLarge, "that file is too big")
		return
	case err != nil:
		writeErr(w, http.StatusInternalServerError, "could not keep the file")
		return
	case size == 0:
		writeErr(w, http.StatusBadRequest, "the file is empty")
		return
	}
	if err := s.store.RecordBlobUpload(r.Context(), u.ID, hash); err != nil {
		writeErr(w, http.StatusInternalServerError, "could not keep the file")
		return
	}
	kind := "application/octet-stream"
	if m, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err == nil && m != "" && len(m) <= 255 {
		kind = m
	}
	added, err := s.store.APIAddAttachment(r.Context(), u.ID, taskID, hash, size, kind, name, time.Now().UTC().Format("2006-01-02T15:04:05.000Z"), false)
	if err != nil {
		s.v1Err(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, added)
}

func (s *Server) v1DownloadAttachment(w http.ResponseWriter, r *http.Request) {
	a := s.store.Attachments()
	if a.Blobs == nil {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	info, err := s.store.APIAttachment(r.Context(), auth.User(r.Context()).ID, r.PathValue("id"))
	if err != nil {
		s.v1Err(w, err)
		return
	}
	s.writeAttachment(w, r, a.Blobs, info, false)
}

func (s *Server) v1DeleteAttachment(w http.ResponseWriter, r *http.Request) {
	if err := s.store.APIDeleteAttachment(r.Context(), auth.User(r.Context()).ID, r.PathValue("id")); err != nil {
		s.v1Err(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
