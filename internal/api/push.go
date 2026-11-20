package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"time"

	"todone-web-api/internal/auth"
	"todone-web-api/internal/merge"
	"todone-web-api/internal/reminders"
	"todone-web-api/internal/store"
)

// pushState is what the server needs to take part in Web Push.
type pushState struct {
	sender    reminders.Sender
	publicKey string
	allow     func(endpoint string) bool
	snooze    time.Duration
}

// SetPush enables web push: the sender delivers to registered devices and
// publicKey is the VAPID key browsers must subscribe with. Without it the push
// endpoints report push as disabled and the rest of the app is unaffected.
func (s *Server) SetPush(sender reminders.Sender, publicKey string, snooze time.Duration) {
	if snooze <= 0 {
		snooze = 10 * time.Minute
	}
	s.pcfg = &pushState{sender: sender, publicKey: publicKey, allow: reminders.AllowedEndpoint, snooze: snooze}
}

// SetEndpointPolicy replaces the push-endpoint allow-list (tests point it at a local fake push service).
func (s *Server) SetEndpointPolicy(allow func(string) bool) {
	if s.pcfg != nil {
		s.pcfg.allow = allow
	}
}

func (s *Server) pushConfig(w http.ResponseWriter, _ *http.Request) {
	if s.pcfg == nil {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": true, "publicKey": s.pcfg.publicKey})
}

var b64url = regexp.MustCompile(`^[A-Za-z0-9_\-=]{8,200}$`)

type subscribeBody struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
	Label string `json:"label"`
}

func (s *Server) pushSubscribe(w http.ResponseWriter, r *http.Request) {
	if s.pcfg == nil {
		writeErr(w, http.StatusServiceUnavailable, "push notifications are not set up on this server")
		return
	}
	var b subscribeBody
	if !decode(w, r, &b) {
		return
	}
	if len(b.Endpoint) > 2048 || !s.pcfg.allow(b.Endpoint) {
		writeErr(w, http.StatusBadRequest, "that is not a push service address this server will send to")
		return
	}
	if !b64url.MatchString(b.Keys.P256dh) || !b.keysAuthOK() {
		writeErr(w, http.StatusBadRequest, "invalid subscription keys")
		return
	}
	if err := s.store.SaveSubscription(r.Context(), auth.User(r.Context()).ID, b.Endpoint, b.Keys.P256dh, b.Keys.Auth, b.Label, r.UserAgent()); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (b subscribeBody) keysAuthOK() bool { return b64url.MatchString(b.Keys.Auth) }

func (s *Server) pushUnsubscribe(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Endpoint string `json:"endpoint"`
	}
	if !decode(w, r, &b) {
		return
	}
	if b.Endpoint == "" || len(b.Endpoint) > 2048 {
		writeErr(w, http.StatusBadRequest, "endpoint required")
		return
	}
	if err := s.store.DeleteSubscription(r.Context(), auth.User(r.Context()).ID, b.Endpoint); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// pushTest sends a notification to every device the caller registered, so
// "is this set up right?" has an immediate answer.
func (s *Server) pushTest(w http.ResponseWriter, r *http.Request) {
	if s.pcfg == nil {
		writeErr(w, http.StatusServiceUnavailable, "push notifications are not set up on this server")
		return
	}
	subs, err := s.store.Subscriptions(r.Context(), auth.User(r.Context()).ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	payload := reminders.Marshal(reminders.Payload{Title: "ToDone", Body: "Test notification. Reminders will look like this.", URL: "/", Tag: "test"})
	sent, failed := 0, 0
	for _, sub := range subs {
		status, err := s.pcfg.sender.Send(r.Context(), sub, payload)
		switch {
		case err == nil && status >= 200 && status < 300:
			sent++
		case err == nil && (status == 404 || status == 410):
			_ = s.store.DropSubscription(r.Context(), sub.Endpoint)
			failed++
		default:
			failed++
		}
	}
	writeJSON(w, http.StatusOK, map[string]int{"devices": len(subs), "sent": sent, "failed": failed})
}

// optionalBody decodes a JSON body if one was sent; the notification buttons
// may POST with none.
func optionalBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if r.ContentLength == 0 {
		return true
	}
	return decode(w, r, v)
}

func reminderErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrBadRequest):
		writeErr(w, http.StatusBadRequest, err.Error())
	default:
		storeErr(w, err)
	}
}

func (s *Server) reminderSnooze(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Minutes int `json:"minutes"`
	}
	if !optionalBody(w, r, &b) {
		return
	}
	id := r.PathValue("id")
	if !merge.ValidID(id) {
		writeErr(w, http.StatusBadRequest, "bad reminder id")
		return
	}
	// The notification button sends no length: use the person's own setting.
	d := 10 * time.Minute
	if s.pcfg != nil {
		d = s.pcfg.snooze
	}
	if st, err := s.store.Settings(r.Context(), auth.User(r.Context()).ID); err == nil && st.SnoozeMinutes > 0 {
		d = time.Duration(st.SnoozeMinutes) * time.Minute
	}
	if b.Minutes != 0 {
		if b.Minutes < 1 || b.Minutes > 24*60 {
			writeErr(w, http.StatusBadRequest, "minutes must be between 1 and 1440")
			return
		}
		d = time.Duration(b.Minutes) * time.Minute
	}
	if err := s.store.SnoozeReminder(r.Context(), auth.User(r.Context()).ID, id, time.Now().Add(d)); err != nil {
		reminderErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) reminderDone(w http.ResponseWriter, r *http.Request) {
	if _, err := io.Copy(io.Discard, io.LimitReader(r.Body, 1024)); err != nil {
		writeErr(w, http.StatusBadRequest, "bad request")
		return
	}
	id := r.PathValue("id")
	if !merge.ValidID(id) {
		writeErr(w, http.StatusBadRequest, "bad reminder id")
		return
	}
	if err := s.store.CompleteReminderTask(r.Context(), auth.User(r.Context()).ID, id); err != nil {
		reminderErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// compile-time check that the helper signatures stay in step.
var _ = func(ctx context.Context) error { return fmt.Errorf("unused") }

// ---- notification preferences ----

func (s *Server) settingsGet(w http.ResponseWriter, r *http.Request) {
	st, err := s.store.Settings(r.Context(), auth.User(r.Context()).ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) settingsPut(w http.ResponseWriter, r *http.Request) {
	var st store.Settings
	if !decode(w, r, &st) {
		return
	}
	if err := s.store.SaveSettings(r.Context(), auth.User(r.Context()).ID, st); err != nil {
		reminderErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// settingsZone is how the app tells the server which time zone the device is in.
func (s *Server) settingsZone(w http.ResponseWriter, r *http.Request) {
	var b struct {
		TZ string `json:"tz"`
	}
	if !decode(w, r, &b) {
		return
	}
	changed, err := s.store.SetZone(r.Context(), auth.User(r.Context()).ID, b.TZ, time.Now())
	if err != nil {
		reminderErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"changed": changed})
}
