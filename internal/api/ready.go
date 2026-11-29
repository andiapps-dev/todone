package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"todone-web-api/internal/reminders"
)

// SetReminderHealth supplies the scheduler's record for /readyz. Without it (push not configured) only the
// database is checked.
func (s *Server) SetReminderHealth(h *reminders.Health) { s.reminders = h }

// readyz answers 200 "ready", or 503 naming the parts that are not working. It is open to anyone, so it says no
// more than that.
func (s *Server) readyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	var problems []string
	if err := s.store.Ping(ctx); err != nil {
		problems = append(problems, "database")
	}
	problems = append(problems, s.reminders.Problems(time.Now())...)
	w.Header().Set("Cache-Control", "no-store")
	if len(problems) > 0 {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("not ready: " + strings.Join(problems, ", ")))
		return
	}
	_, _ = w.Write([]byte("ready"))
}
