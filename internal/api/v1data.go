package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"todone-web-api/internal/auth"
	"todone-web-api/internal/store"
)

// The data routes of the public API: lists, tasks, subtasks, categories, reminders, history and changes. Reads decode
// what the sync stores; writes are turned into the same field changes the apps send and go through the same Push (see
// store/restapi.go), so every rule, history entry, notice and live update is the app's own.

const idempotencySpace = "todone-v1-idempotency"

var idempotencyNS = uuid.NewSHA1(uuid.NameSpaceOID, []byte(idempotencySpace))

// taskFieldNames maps the API's names for a task's fields to the stored ones.
var taskFieldNames = map[string]string{
	"title": "title", "notes": "description", "completed": "completed", "important": "important",
	"categoryId": "category_id", "url": "url", "due": "due_date", "assignee": "assignee",
	"repeat": "repeat", "repeatEvery": "repeat_every", "repeatDays": "repeat_days", "repeatUntil": "repeat_until",
}

var listFieldNames = map[string]string{"name": "name", "color": "color", "icon": "icon"}

var reminderFieldNames = map[string]string{"remindAt": "remind_at", "repeat": "repeat", "repeatDays": "repeat_days", "tz": "tz", "tzMode": "tz_mode", "wall": "wall"}

// readBody reads a JSON object whose keys must all be in names (and, besides, in extra). The values are not looked at
// here: the same checks the app's own changes get decide whether they are right.
func readBody(w http.ResponseWriter, r *http.Request, names map[string]string, extra ...string) (map[string]json.RawMessage, bool) {
	var in map[string]json.RawMessage
	if r.ContentLength == 0 {
		return map[string]json.RawMessage{}, true
	}
	if !decode(w, r, &in) {
		return nil, false
	}
	if in == nil {
		in = map[string]json.RawMessage{}
	}
	for k := range in {
		ok := false
		if _, found := names[k]; found {
			ok = true
		}
		for _, e := range extra {
			ok = ok || k == e
		}
		if !ok {
			writeErr(w, http.StatusBadRequest, "unknown field "+strconv.Quote(k))
			return nil, false
		}
	}
	return in, true
}

// stored turns the API's field names into the stored ones, leaving out the extras.
func stored(in map[string]json.RawMessage, names map[string]string) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	for k, v := range in {
		if n, ok := names[k]; ok {
			out[n] = v
		}
	}
	return out
}

func (s *Server) v1Err(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrPrecondition):
		writeJSON(w, http.StatusPreconditionFailed, map[string]string{"error": err.Error(), "code": "precondition_failed"})
	case errors.Is(err, store.ErrBadRequest):
		msg := strings.TrimPrefix(err.Error(), store.ErrBadRequest.Error()+": ")
		writeErr(w, http.StatusBadRequest, msg)
	case errors.Is(err, store.ErrConflict):
		writeErr(w, http.StatusConflict, strings.TrimPrefix(err.Error(), store.ErrConflict.Error()+": "))
	default:
		storeErr(w, err)
	}
}

// idFor is the id a new thing gets: the one the caller chose, else one made from the Idempotency-Key header so that
// the same request twice is the same thing, else a new one (empty: the store makes it).
func idFor(r *http.Request, in map[string]json.RawMessage, route string) (string, bool) {
	if v, ok := in["id"]; ok {
		var id string
		if json.Unmarshal(v, &id) != nil {
			return "", false
		}
		return id, true
	}
	if k := r.Header.Get("Idempotency-Key"); k != "" {
		if len(k) > 100 {
			return "", false
		}
		return uuid.NewSHA1(idempotencyNS, []byte(auth.User(r.Context()).ID+"|"+route+"|"+k)).String(), true
	}
	return "", true
}

func (s *Server) created(w http.ResponseWriter, r *http.Request, duplicate bool, v any) {
	code := http.StatusCreated
	if duplicate {
		code = http.StatusOK
		w.Header().Set("Idempotent-Replay", "true")
	}
	writeJSON(w, code, v)
}

// ---- reads ----

func (s *Server) v1Lists(w http.ResponseWriter, r *http.Request) {
	ls, err := s.store.APILists(r.Context(), auth.User(r.Context()).ID)
	if err != nil {
		s.v1Err(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"lists": ls})
}

func (s *Server) v1List(w http.ResponseWriter, r *http.Request) {
	l, err := s.store.APIList(r.Context(), auth.User(r.Context()).ID, r.PathValue("id"))
	if err != nil {
		s.v1Err(w, err)
		return
	}
	writeJSON(w, http.StatusOK, l)
}

func (s *Server) v1Categories(w http.ResponseWriter, r *http.Request) {
	cs, err := s.store.APICategories(r.Context(), auth.User(r.Context()).ID, r.PathValue("id"))
	if err != nil {
		s.v1Err(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"categories": cs})
}

func queryFilter(w http.ResponseWriter, r *http.Request, me string) (store.TaskFilter, int, string, bool) {
	q := r.URL.Query()
	var f store.TaskFilter
	switch q.Get("done") {
	case "":
	case "true", "false":
		d := q.Get("done") == "true"
		f.Done = &d
	default:
		writeErr(w, http.StatusBadRequest, "done must be true or false")
		return f, 0, "", false
	}
	for name, dst := range map[string]*string{"due_before": &f.DueBefore, "due_after": &f.DueAfter} {
		v := q.Get(name)
		if v != "" && !validDate(v) {
			writeErr(w, http.StatusBadRequest, name+" must be a date like 2026-12-31")
			return f, 0, "", false
		}
		*dst = v
	}
	f.Assignee, f.Category, f.Parent, f.Q = q.Get("assignee"), q.Get("category"), q.Get("parent"), q.Get("q")
	if f.Assignee == "me" {
		f.Assignee = me
	}
	limit := 50
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > store.MaxPage {
			writeErr(w, http.StatusBadRequest, "limit must be a number from 1 to "+strconv.Itoa(store.MaxPage))
			return f, 0, "", false
		}
		limit = n
	}
	return f, limit, q.Get("cursor"), true
}

func validDate(v string) bool {
	if len(v) != 10 {
		return false
	}
	_, err := time.Parse("2006-01-02", v)
	return err == nil
}

func (s *Server) v1Tasks(w http.ResponseWriter, r *http.Request) {
	u := auth.User(r.Context())
	f, limit, cursor, ok := queryFilter(w, r, u.ID)
	if !ok {
		return
	}
	ts, next, err := s.store.APITasks(r.Context(), u.ID, r.PathValue("id"), f, cursor, limit)
	if err != nil {
		s.v1Err(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": ts, "next": nilIfEmpty(next)})
}

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (s *Server) v1Task(w http.ResponseWriter, r *http.Request) {
	t, err := s.store.APITask(r.Context(), auth.User(r.Context()).ID, r.PathValue("id"))
	if err != nil {
		s.v1Err(w, err)
		return
	}
	w.Header().Set("ETag", t.ETag)
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) v1Subtasks(w http.ResponseWriter, r *http.Request) {
	u := auth.User(r.Context())
	parent, err := s.store.APITask(r.Context(), u.ID, r.PathValue("id"))
	if err != nil {
		s.v1Err(w, err)
		return
	}
	f, limit, cursor, ok := queryFilter(w, r, u.ID)
	if !ok {
		return
	}
	f.Parent = parent.ID
	ts, next, err := s.store.APITasks(r.Context(), u.ID, parent.ListID, f, cursor, limit)
	if err != nil {
		s.v1Err(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": ts, "next": nilIfEmpty(next)})
}

func (s *Server) v1Reminders(w http.ResponseWriter, r *http.Request) {
	rs, err := s.store.APIReminders(r.Context(), auth.User(r.Context()).ID, r.PathValue("id"))
	if err != nil {
		s.v1Err(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"reminders": rs})
}

func (s *Server) v1Changes(w http.ResponseWriter, r *http.Request) {
	c, err := s.store.APIChanges(r.Context(), auth.User(r.Context()).ID, r.URL.Query().Get("cursor"))
	if err != nil {
		s.v1Err(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

// ---- writes ----

func (s *Server) v1CreateList(w http.ResponseWriter, r *http.Request) {
	in, ok := readBody(w, r, listFieldNames, "id")
	if !ok {
		return
	}
	id, ok := idFor(r, in, "lists")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad id or Idempotency-Key")
		return
	}
	done, ok := s.idemBegin(w, r, "lists", in)
	if !ok {
		return
	}
	var name, color, icon string
	_ = json.Unmarshal(in["name"], &name)
	_ = json.Unmarshal(in["color"], &color)
	_ = json.Unmarshal(in["icon"], &icon)
	l, dup, err := s.store.APICreateList(r.Context(), auth.User(r.Context()).ID, store.NewListIn{ID: id, Name: name, Color: color, Icon: icon})
	if err != nil {
		s.v1Err(w, err)
		return
	}
	done()
	s.created(w, r, dup, l) // a repeat of an earlier request answers with that list
}

func (s *Server) v1PatchList(w http.ResponseWriter, r *http.Request) {
	in, ok := readBody(w, r, listFieldNames)
	if !ok {
		return
	}
	l, err := s.store.APIPatchList(r.Context(), auth.User(r.Context()).ID, r.PathValue("id"), stored(in, listFieldNames))
	if err != nil {
		s.v1Err(w, err)
		return
	}
	writeJSON(w, http.StatusOK, l)
}

func (s *Server) v1DeleteList(w http.ResponseWriter, r *http.Request) {
	if err := s.store.APIDeleteList(r.Context(), auth.User(r.Context()).ID, r.PathValue("id")); err != nil {
		s.v1Err(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// newTask makes a task in a list, or under a parent.
func (s *Server) newTask(w http.ResponseWriter, r *http.Request, listID, parentID, route string) {
	u := auth.User(r.Context())
	in, ok := readBody(w, r, taskFieldNames, "id", "position")
	if !ok {
		return
	}
	id, ok := idFor(r, in, route)
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad id or Idempotency-Key")
		return
	}
	atTop := false
	if v, has := in["position"]; has {
		var p string
		if json.Unmarshal(v, &p) != nil || (p != "top" && p != "bottom") {
			writeErr(w, http.StatusBadRequest, `position must be "top" or "bottom"`)
			return
		}
		atTop = p == "top"
	}
	if _, has := in["title"]; !has {
		writeErr(w, http.StatusBadRequest, "title is required")
		return
	}
	fields := stored(in, taskFieldNames)
	meAssignee(fields, u.ID)
	done, ok := s.idemBegin(w, r, route, in)
	if !ok {
		return
	}
	t, dup, err := s.store.APICreateTask(r.Context(), u.ID, listID, store.NewTaskIn{ID: id, ParentID: parentID, AtTop: atTop, Fields: fields})
	if err != nil {
		s.v1Err(w, err)
		return
	}
	done()
	w.Header().Set("ETag", t.ETag)
	s.created(w, r, dup, t)
}

// meAssignee lets a caller say "me" for the person the key belongs to.
func meAssignee(fields map[string]json.RawMessage, me string) {
	var a string
	if v, ok := fields["assignee"]; ok && json.Unmarshal(v, &a) == nil && a == "me" {
		b, _ := json.Marshal(me)
		fields["assignee"] = b
	}
}

func (s *Server) v1CreateTask(w http.ResponseWriter, r *http.Request) {
	s.newTask(w, r, r.PathValue("id"), "", "tasks:"+r.PathValue("id"))
}

func (s *Server) v1CreateSubtask(w http.ResponseWriter, r *http.Request) {
	parent, err := s.store.APITask(r.Context(), auth.User(r.Context()).ID, r.PathValue("id"))
	if err != nil {
		s.v1Err(w, err)
		return
	}
	s.newTask(w, r, parent.ListID, parent.ID, "subtasks:"+parent.ID)
}

func (s *Server) v1PatchTask(w http.ResponseWriter, r *http.Request) {
	u := auth.User(r.Context())
	in, ok := readBody(w, r, taskFieldNames)
	if !ok {
		return
	}
	fields := stored(in, taskFieldNames)
	meAssignee(fields, u.ID)
	t, err := s.store.APIPatchTask(r.Context(), u.ID, r.PathValue("id"), r.Header.Get("If-Match"), fields)
	if err != nil {
		s.v1Err(w, err)
		return
	}
	w.Header().Set("ETag", t.ETag)
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) v1DeleteTask(w http.ResponseWriter, r *http.Request) {
	if err := s.store.APIDeleteTask(r.Context(), auth.User(r.Context()).ID, r.PathValue("id")); err != nil {
		s.v1Err(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) v1Complete(w http.ResponseWriter, r *http.Request) {
	s.setCompleted(w, r, true)
}

func (s *Server) v1Reopen(w http.ResponseWriter, r *http.Request) {
	s.setCompleted(w, r, false)
}

func (s *Server) setCompleted(w http.ResponseWriter, r *http.Request, done bool) {
	t, err := s.store.APIPatchTask(r.Context(), auth.User(r.Context()).ID, r.PathValue("id"), "", map[string]json.RawMessage{"completed": json.RawMessage(strconv.FormatBool(done))})
	if err != nil {
		s.v1Err(w, err)
		return
	}
	w.Header().Set("ETag", t.ETag)
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) v1CreateReminder(w http.ResponseWriter, r *http.Request) {
	in, ok := readBody(w, r, reminderFieldNames, "id")
	if !ok {
		return
	}
	id, ok := idFor(r, in, "reminders:"+r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad id or Idempotency-Key")
		return
	}
	if _, has := in["remindAt"]; !has {
		writeErr(w, http.StatusBadRequest, "remindAt is required")
		return
	}
	done, ok := s.idemBegin(w, r, "reminders:"+r.PathValue("id"), in)
	if !ok {
		return
	}
	rem, err := s.store.APICreateReminder(r.Context(), auth.User(r.Context()).ID, r.PathValue("id"), id, stored(in, reminderFieldNames))
	if err != nil {
		s.v1Err(w, err)
		return
	}
	done()
	writeJSON(w, http.StatusCreated, rem)
}

func (s *Server) v1DeleteReminder(w http.ResponseWriter, r *http.Request) {
	if err := s.store.APIDeleteReminder(r.Context(), auth.User(r.Context()).ID, r.PathValue("id")); err != nil {
		s.v1Err(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
