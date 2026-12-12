package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"todone-web-api/internal/api"
	"todone-web-api/internal/reminders"
	"todone-web-api/internal/store"
)

// This file lets the web client's tests ask "what would the server notify at this moment?". It exists only in the
// test harness binary (never in the deployed image), so there is no route in production that can run the scheduler
// at a chosen time.
//
//	POST /__test/pass?now=2026-11-23T19:00:00Z   run one scheduler pass as if it were that moment;
//	                                             replies {"sent":[{"user":"sam","title":"...","id":"...","repeat":false}]}
//	POST /__test/build?id=1.9.0-other            make the server report that build, as if it had just been redeployed
//	                                             (an empty id restores nothing: ask for the real id from /build.json)

// recorder stands in for the push services: it records what would have been delivered, and to whom.
type recorder struct {
	mu   sync.Mutex
	sent []sentNote
}

type sentNote struct {
	User  string `json:"user"`
	Title string `json:"title"`
	ID    string `json:"id"`
	URL   string `json:"url"`
	// Repeat is true for a repeat of a reminder that was already announced (see reminders/nag.go).
	Repeat bool `json:"repeat"`
}

func (r *recorder) Send(_ context.Context, sub store.Subscription, payload []byte) (int, error) {
	var p reminders.Payload
	_ = json.Unmarshal(payload, &p)
	r.mu.Lock()
	r.sent = append(r.sent, sentNote{User: strings.TrimPrefix(sub.Endpoint, endpointPrefix), Title: p.Title, ID: p.ID, URL: p.URL, Repeat: p.Renotify})
	r.mu.Unlock()
	return http.StatusCreated, nil
}

func (r *recorder) take() []sentNote {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := append([]sentNote{}, r.sent...)
	r.sent = nil
	return out
}

const endpointPrefix = "https://push.test/"

// withSchedulerHook returns a handler that serves /__test/pass and passes everything else to next.
func withSchedulerHook(st *store.Store, srv *api.Server, next http.Handler) http.Handler {
	rec := &recorder{}
	var mu sync.Mutex // one pass at a time, and the clock it reads is the one that pass set
	var now time.Time
	sched := &reminders.Scheduler{Store: st, Sender: rec, Now: func() time.Time { return now }, SnoozeMinutes: 10}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /__test/pass", func(w http.ResponseWriter, r *http.Request) {
		at, err := time.Parse(time.RFC3339, r.URL.Query().Get("now"))
		if err != nil {
			http.Error(w, "now must be an RFC 3339 time", http.StatusBadRequest)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		now = at
		if _, err := sched.RunOnce(r.Context()); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"sent": rec.take()})
	})
	mux.HandleFunc("POST /__test/build", func(w http.ResponseWriter, r *http.Request) {
		srv.SetBuild(r.URL.Query().Get("id"))
		w.WriteHeader(http.StatusNoContent)
	})
	mux.Handle("/", next)
	return mux
}
