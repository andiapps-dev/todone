package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealthcheck(t *testing.T) {
	status := http.StatusOK
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			t.Errorf("asked %s", r.URL.Path)
		}
		w.WriteHeader(status)
	}))
	defer ts.Close()
	_, port, _ := net.SplitHostPort(ts.Listener.Addr().String())
	if rc := healthcheck(":" + port); rc != 0 {
		t.Fatalf("a healthy server: %d", rc)
	}
	if rc := healthcheck("0.0.0.0:" + port); rc != 0 {
		t.Fatalf("0.0.0.0: %d", rc)
	}
	status = http.StatusServiceUnavailable
	if rc := healthcheck(":" + port); rc != 1 {
		t.Fatalf("an unwell server: %d", rc)
	}
	ts.Close()
	if rc := healthcheck(":" + port); rc != 1 {
		t.Fatalf("nothing listening: %d", rc)
	}
	if rc := healthcheck("nonsense"); rc != 1 {
		t.Fatalf("bad address: %d", rc)
	}
}
