package todonecli

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A list or a feed longer than one page is read to its end, with each page asked for by the cursor the last one gave.
func TestTasksAreReadPageByPageToTheEnd(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path+"?cursor="+r.URL.Query().Get("cursor"))
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Query().Get("cursor") {
		case "":
			fmt.Fprint(w, `{"tasks":[{"id":"a","title":"one"}],"next":"c2"}`)
		case "c2":
			fmt.Fprint(w, `{"tasks":[{"id":"b","title":"two"}],"next":null}`)
		default:
			w.WriteHeader(400)
		}
	}))
	defer srv.Close()
	c := New(srv.URL, "tdn_x")
	for name, read := range map[string]func() ([]Task, error){
		"a list":     func() ([]Task, error) { return c.Tasks(context.Background(), "L", TaskQuery{}) },
		"every list": func() ([]Task, error) { return c.AllTasks(context.Background(), TaskQuery{Q: "x"}) },
	} {
		asked = nil
		ts, err := read()
		if err != nil || len(ts) != 2 || ts[0].ID != "a" || ts[1].ID != "b" {
			t.Errorf("%s: %v %v", name, ts, err)
		}
		if len(asked) != 2 {
			t.Errorf("%s asked %v", name, asked)
		}
	}
}
