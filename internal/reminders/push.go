// Package reminders turns due reminders into Web Push notifications.
package reminders

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"

	"todone-web-api/internal/store"
)

// Payload is what the service worker receives. Field names are shared with
// web/sw.template.js.
type Payload struct {
	Title       string `json:"title"`
	Body        string `json:"body"`
	URL         string `json:"url"`
	Tag         string `json:"tag,omitempty"`
	ID          string `json:"id,omitempty"`          // the reminder id; present => show Done/Snooze
	SnoozeLabel string `json:"snoozeLabel,omitempty"` // e.g. "Snooze 10m"
	NoDone      bool   `json:"noDone,omitempty"`      // read-only list: offer Snooze but not Done
	Renotify    bool   `json:"renotify,omitempty"`    // a repeat of a reminder: replace the earlier notification, but make a sound again
}

// Sender delivers one encrypted payload to one registered device and reports the
// push service's HTTP status.
type Sender interface {
	Send(ctx context.Context, sub store.Subscription, payload []byte) (status int, err error)
}

// WebPush sends through the real push services, signed with the server's VAPID key.
type WebPush struct {
	Public  string
	Private string
	Subject string

	client *http.Client
}

func NewWebPush(public, private, subject string) *WebPush {
	return &WebPush{
		Public: public, Private: private, Subject: subject,
		// Never follow a redirect: a push service has no business sending us elsewhere.
		client: &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
}

func (w *WebPush) Send(ctx context.Context, sub store.Subscription, payload []byte) (int, error) {
	resp, err := webpush.SendNotificationWithContext(ctx, payload, &webpush.Subscription{
		Endpoint: sub.Endpoint,
		Keys:     webpush.Keys{P256dh: sub.P256dh, Auth: sub.Auth},
	}, &webpush.Options{
		Subscriber:      w.Subject,
		VAPIDPublicKey:  w.Public,
		VAPIDPrivateKey: w.Private,
		TTL:             6 * 3600, // a reminder that cannot be delivered within hours is stale
		Urgency:         webpush.UrgencyHigh,
		HTTPClient:      w.client,
	})
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode, nil
}

// pushHosts are the only places a registration may point. The server POSTs to
// whatever endpoint a signed-in user registers, so accepting any URL would let
// someone make it call internal addresses (SSRF).
//
// Google is matched exactly, not as ".googleapis.com": that suffix also covers
// storage.googleapis.com, where anyone can host an endpoint of their own.
var pushHostSuffixes = []string{
	".push.services.mozilla.com", // Firefox
	".push.apple.com",            // Safari / iOS
	".notify.windows.com",        // Edge
}

// AllowedEndpoint reports whether a push endpoint URL points at a real push service over HTTPS.
func AllowedEndpoint(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Host == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if u.Port() != "" && u.Port() != "443" {
		return false
	}
	if host == "fcm.googleapis.com" { // Chrome / Android (FCM)
		return true
	}
	for _, suf := range pushHostSuffixes {
		if strings.HasSuffix(host, suf) {
			return true
		}
	}
	return false
}

func Marshal(p Payload) []byte {
	b, _ := json.Marshal(p)
	return b
}
