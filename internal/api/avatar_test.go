package api

import (
	"bytes"
	"image"
	"image/jpeg"
	"testing"
)

func jpegOf(t *testing.T, side int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, side, side)), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestAvatarRoundTripAndRules(t *testing.T) {
	e := newEnv(t)
	sam, kim := e.signIn("sam"), e.signIn("kim")

	if r := sam.do("GET", "/api/me/avatar", nil); r.code != 404 {
		t.Fatalf("no picture yet: %d, want 404", r.code)
	}
	if r := e.raw("", "GET", "/api/me/avatar", nil); r.code != 401 {
		t.Fatalf("without a session: %d, want 401", r.code)
	}

	pic := jpegOf(t, 64)
	r := sam.do("PUT", "/api/me/avatar", pic)
	if r.code != 200 {
		t.Fatalf("put: %d %s", r.code, r.body)
	}
	var me struct {
		AvatarV int64 `json:"avatarV"`
	}
	r.json(t, &me)
	if me.AvatarV == 0 {
		t.Error("the reply to the upload does not carry the new picture version, so the app would show no picture until a reload")
	}
	me.AvatarV = 0
	sam.do("GET", "/api/me", nil).json(t, &me)
	if me.AvatarV == 0 {
		t.Error("/api/me does not say there is a picture, so devices would never fetch it")
	}
	got := sam.do("GET", "/api/me/avatar", nil)
	if got.code != 200 || !bytes.Equal(got.body, pic) || got.h.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("get: %d type %q, same bytes %v", got.code, got.h.Get("Content-Type"), bytes.Equal(got.body, pic))
	}
	if r := kim.do("GET", "/api/me/avatar", nil); r.code != 404 {
		t.Fatalf("someone else's picture must not be visible through mine: %d", r.code)
	}

	for name, body := range map[string][]byte{
		"not an image":   []byte("<script>alert(1)</script>"),
		"too many px":    jpegOf(t, 600),
		"too many bytes": append(jpegOf(t, 64), make([]byte, 300<<10)...),
	} {
		if r := sam.do("PUT", "/api/me/avatar", body); r.code < 400 || r.code >= 500 {
			t.Errorf("%s: %d, want a 4xx", name, r.code)
		}
	}
	if got := sam.do("GET", "/api/me/avatar", nil); !bytes.Equal(got.body, pic) {
		t.Error("a refused upload replaced the picture")
	}

	if r := sam.do("DELETE", "/api/me/avatar", nil); r.code != 204 {
		t.Fatalf("delete: %d", r.code)
	}
	if r := sam.do("GET", "/api/me/avatar", nil); r.code != 404 {
		t.Fatalf("after delete: %d, want 404", r.code)
	}
}
