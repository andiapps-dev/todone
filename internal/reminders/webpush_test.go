package reminders

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	webpush "github.com/SherClockHolmes/webpush-go"

	"todone-web-api/internal/store"
)

func clientKeys(t *testing.T) (p256dh, auth string) {
	t.Helper()
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	a := make([]byte, 16)
	_, _ = rand.Read(a)
	return base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes()), base64.RawURLEncoding.EncodeToString(a)
}

func TestWebPushSendsASignedEncryptedRequest(t *testing.T) {
	priv, pub, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	var got *http.Request
	var bodyLen int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Clone(r.Context())
		b := make([]byte, 8192)
		n, _ := r.Body.Read(b)
		bodyLen = n
		w.WriteHeader(201)
	}))
	defer srv.Close()

	p, a := clientKeys(t)
	w := NewWebPush(pub, priv, "https://todone.example")
	status, err := w.Send(context.Background(), store.Subscription{Endpoint: srv.URL + "/send/abc", P256dh: p, Auth: a}, Marshal(Payload{Title: "Milk", Body: "Groceries"}))
	if err != nil || status != 201 {
		t.Fatalf("send: %d %v", status, err)
	}
	if !strings.HasPrefix(got.Header.Get("Authorization"), "vapid ") {
		t.Errorf("not VAPID-signed: %q", got.Header.Get("Authorization"))
	}
	if got.Header.Get("Content-Encoding") != "aes128gcm" || bodyLen < 40 {
		t.Errorf("payload not encrypted: encoding %q, %d bytes", got.Header.Get("Content-Encoding"), bodyLen)
	}
	if got.Header.Get("Urgency") != "high" || got.Header.Get("TTL") == "" {
		t.Errorf("urgency/ttl: %v", got.Header)
	}
}

func TestWebPushNeverFollowsARedirect(t *testing.T) {
	priv, pub, _ := webpush.GenerateVAPIDKeys()
	var hitInternal atomic.Bool
	internal := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hitInternal.Store(true) }))
	defer internal.Close()
	push := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, internal.URL, http.StatusTemporaryRedirect)
	}))
	defer push.Close()

	p, a := clientKeys(t)
	status, err := NewWebPush(pub, priv, "https://x").Send(context.Background(), store.Subscription{Endpoint: push.URL, P256dh: p, Auth: a}, []byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	if status != 307 || hitInternal.Load() {
		t.Fatalf("followed a redirect (status %d, internal address hit: %v)", status, hitInternal.Load())
	}
}

func TestOnlyRealPushServicesAreAllowed(t *testing.T) {
	ok := []string{
		"https://fcm.googleapis.com/fcm/send/abc123",
		"https://updates.push.services.mozilla.com/wpush/v2/gAAAAA",
		"https://web.push.apple.com/QAbc-xyz",
		"https://wns2-par02p.notify.windows.com/w/?token=abc",
		"https://fcm.googleapis.com:443/fcm/send/x",
	}
	bad := []string{
		"", "javascript:alert(1)", "ftp://fcm.googleapis.com/x",
		"http://fcm.googleapis.com/fcm/send/abc", // not HTTPS
		"https://127.0.0.1/send", "https://localhost/send", "https://192.168.1.50:5432/", "https://[::1]/x",
		"https://metadata.google.internal/computeMetadata/v1/", "https://169.254.169.254/latest/meta-data/",
		"https://evil.example/fcm.googleapis.com", "https://fcm.googleapis.com.evil.example/x", "https://notgoogleapis.com/x",
		"https://googleapis.com/x", "https://user:pw@fcm.googleapis.com/x", "https://fcm.googleapis.com:8443/x",
		"https://postgres-host.example.internal/", "https://todone.example.org/api/me",
		// Google-owned names that anyone can host content on: still not a push service.
		"https://storage.googleapis.com/some-bucket/hook", "https://evil-bucket.storage.googleapis.com/x",
		"https://run.googleapis.com/x", "https://www.googleapis.com/x",
	}
	for _, u := range ok {
		if !AllowedEndpoint(u) {
			t.Errorf("legitimate push service rejected: %s", u)
		}
	}
	for _, u := range bad {
		if AllowedEndpoint(u) {
			t.Errorf("dangerous endpoint accepted: %q", u)
		}
	}
}
