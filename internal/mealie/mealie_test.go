package mealie

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const (
	idA = "6ff9106b-6dbd-4c12-a4b8-96f699d1b5cd"
	idB = "725f9e8a-f08f-4cb4-9430-68594d7fd42f"
)

// fake is a Mealie with two recipes. It records the token it was shown and counts calls to /api/users/self.
type fake struct {
	srv   *httptest.Server
	token string
	self  atomic.Int32
	paths []string
}

func newFake(t *testing.T) *fake {
	t.Helper()
	f := &fake{token: "good-token"}
	mux := http.NewServeMux()
	auth := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			f.paths = append(f.paths, r.URL.RequestURI())
			if r.Header.Get("Authorization") != "Bearer "+f.token {
				http.Error(w, `{"detail":"Unauthorized"}`, 401)
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("/api/recipes", auth(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"items":[
			{"id":"` + idA + `","slug":"penne-casserole","name":"Penne Casserole","image":"abc","totalTime":"1 hour"},
			{"id":"` + idB + `","slug":"empanadas","name":"Empanadas","image":"","totalTime":null},
			{"id":"not-an-id","slug":"bad","name":"Skipped: id is not one Mealie makes"},
			{"id":"` + idB + `","slug":"../../etc","name":"Skipped: slug could leave the path"},
			{"id":"` + idB + `","slug":"blank","name":"   "}]}`))
	}))
	mux.HandleFunc("/api/recipes/penne-casserole", auth(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"` + idA + `","slug":"penne-casserole","name":"Penne Casserole","image":"abc","recipeServings":4,
			"recipeIngredient":[
				{"display":"1 1/2 cups penne","note":"1 1/2 cups penne"},
				{"display":"","note":"2 tbsp oil"},
				{"display":"","note":"","title":"For the sauce"},
				{"display":"  1 onion  "}]}`))
	}))
	mux.HandleFunc("/api/users/self", auth(func(w http.ResponseWriter, r *http.Request) {
		f.self.Add(1)
		_, _ = w.Write([]byte(`{"groupSlug":"home"}`))
	}))
	mux.HandleFunc("/api/media/recipes/"+idA+"/images/min-original.webp", auth(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/webp")
		_, _ = w.Write([]byte("RIFFxxxxWEBP"))
	}))
	mux.HandleFunc("/api/media/recipes/"+idB+"/images/min-original.webp", auth(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<script>alert(1)</script>"))
	}))
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fake) client(t *testing.T) *Client {
	t.Helper()
	c, err := New(f.srv.URL+"/", f.token)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestNewChecksTheAddressAndToken(t *testing.T) {
	for _, bad := range []string{"", "mealie.example.com", "ftp://x.example", "https://", "https://u:p@x.example", "https://x.example/?a=1", "javascript:alert(1)"} {
		if _, err := New(bad, "t"); err == nil {
			t.Errorf("address %q was accepted", bad)
		}
	}
	if _, err := New("https://x.example", "  "); err == nil {
		t.Error("an empty token was accepted")
	}
	if _, err := New("https://x.example/", "t"); err != nil {
		t.Errorf("a good address was refused: %v", err)
	}
}

func TestSearchListsWhatCanBeFetchedLater(t *testing.T) {
	f := newFake(t)
	got, err := f.client(t).Search(context.Background(), "penne & more")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Slug != "penne-casserole" || got[0].Time != "1 hour" || !got[0].Image || got[1].Image {
		t.Fatalf("results: %+v", got)
	}
	if !strings.Contains(f.paths[0], "search=penne+%26+more") {
		t.Errorf("the words were not sent safely: %s", f.paths[0])
	}
}

func TestGetGivesTheIngredientLinesAndTheRecipePage(t *testing.T) {
	f := newFake(t)
	c := f.client(t)
	d, err := c.Get(context.Background(), "penne-casserole")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"1 1/2 cups penne", "2 tbsp oil", "1 onion"}
	if strings.Join(d.Ingredients, "|") != strings.Join(want, "|") {
		t.Errorf("ingredients %q, want %q (a heading and a blank row are not things to buy)", d.Ingredients, want)
	}
	if d.URL != f.srv.URL+"/g/home/r/penne-casserole" || d.Name != "Penne Casserole" || d.Servings != 4 || !d.Image {
		t.Errorf("detail: %+v", d)
	}
	if _, err := c.Get(context.Background(), "penne-casserole"); err != nil || f.self.Load() != 1 {
		t.Errorf("the group should be asked for once, not for every recipe (asked %d times, err %v)", f.self.Load(), err)
	}
}

func TestGetRefusesAPathThatCouldLeaveTheRecipes(t *testing.T) {
	f := newFake(t)
	c := f.client(t)
	for _, slug := range []string{"../users/self", "a/b", "", "a?b=1", "%2e%2e", ".hidden"} {
		before := len(f.paths)
		if _, err := c.Get(context.Background(), slug); !errors.Is(err, ErrNotFound) {
			t.Errorf("slug %q: %v, want not found", slug, err)
		}
		if len(f.paths) != before {
			t.Errorf("slug %q still made a request to Mealie", slug)
		}
	}
	if _, _, err := c.Image(context.Background(), "../../x"); !errors.Is(err, ErrNotFound) || len(f.paths) != 0 {
		t.Errorf("a bad picture id reached Mealie (%v, %v)", err, f.paths)
	}
}

func TestImageIsOnlyPassedOnWhenItIsAPicture(t *testing.T) {
	f := newFake(t)
	c := f.client(t)
	b, ct, err := c.Image(context.Background(), idA)
	if err != nil || ct != "image/webp" || string(b) != "RIFFxxxxWEBP" {
		t.Fatalf("image: %q %q %v", b, ct, err)
	}
	if _, _, err := c.Image(context.Background(), idB); !errors.Is(err, ErrNotFound) {
		t.Errorf("an html reply was passed on as a picture: %v", err)
	}
}

func TestEachWayOfFailingIsToldApart(t *testing.T) {
	f := newFake(t)
	c := f.client(t)
	c.token = "wrong"
	if _, err := c.Search(context.Background(), "x"); !errors.Is(err, ErrRefused) {
		t.Errorf("a wrong token: %v", err)
	}
	c.token = f.token
	if _, err := c.Get(context.Background(), "nothing-here"); !errors.Is(err, ErrNotFound) {
		t.Errorf("an unknown recipe: %v", err)
	}
	f.srv.Close()
	if _, err := c.Search(context.Background(), "x"); !errors.Is(err, ErrUnreachable) {
		t.Errorf("a server that is gone: %v", err)
	}
}

func TestNeitherTheTokenNorARedirectIsFollowedElsewhere(t *testing.T) {
	var leaked atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			leaked.Store(true)
		}
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	defer other.Close()
	redirecting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/api/recipes", http.StatusFound)
	}))
	defer redirecting.Close()
	c, _ := New(redirecting.URL, "secret")
	if _, err := c.Search(context.Background(), "x"); !errors.Is(err, ErrUnreachable) {
		t.Errorf("a redirect: %v, want unreachable", err)
	}
	if leaked.Load() {
		t.Error("the token was sent to the address a redirect pointed at")
	}
}

func TestOddRepliesAreNotTrusted(t *testing.T) {
	for name, body := range map[string]string{
		"not json":       "<html>sign in</html>",
		"too big":        `{"items":[],"pad":"` + strings.Repeat("x", maxJSON) + `"}`,
		"recipe no id":   `{"id":"x","slug":"s","recipeIngredient":[]}`,
		"recipe is text": `"hello"`,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(body)) }))
		c, _ := New(srv.URL, "t")
		// ("recipe no id" is a fine search reply, with nothing in it, so only the first two are searches that fail.)
		if _, err := c.Search(context.Background(), "x"); (name == "not json" || name == "too big") && !errors.Is(err, ErrUnreachable) {
			t.Errorf("%s: search gave %v", name, err)
		}
		if _, err := c.Get(context.Background(), "s"); !errors.Is(err, ErrUnreachable) {
			t.Errorf("%s: get gave %v", name, err)
		}
		srv.Close()
	}
	// The group is needed for the recipe's address: a reply without one is unusable.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/users/self") {
			_, _ = w.Write([]byte(`{}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"` + idA + `","slug":"s","name":"S","recipeIngredient":[]}`))
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "t")
	if _, err := c.Get(context.Background(), "s"); !errors.Is(err, ErrUnreachable) {
		t.Errorf("no group: %v", err)
	}
}

func TestLongRecipesAndLinesAreCut(t *testing.T) {
	var lines []string
	for i := 0; i < MaxIngredients+20; i++ {
		lines = append(lines, `{"display":"`+strings.Repeat("é", maxLine+50)+`"}`)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/users/self") {
			_, _ = w.Write([]byte(`{"groupSlug":"home"}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"` + idA + `","slug":"s","name":"S","recipeIngredient":[` + strings.Join(lines, ",") + `]}`))
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "t")
	d, err := c.Get(context.Background(), "s")
	if err != nil || len(d.Ingredients) != MaxIngredients || len([]rune(d.Ingredients[0])) != maxLine {
		t.Fatalf("%d lines, first %d letters, %v", len(d.Ingredients), len([]rune(d.Ingredients[0])), err)
	}
}

func TestALongSearchIsCutAndTheOtherCallsReportRefusal(t *testing.T) {
	f := newFake(t)
	c := f.client(t)
	if _, err := c.Search(context.Background(), strings.Repeat("a", 5000)); err != nil {
		t.Fatal(err)
	}
	if len(f.paths[0]) > 400 {
		t.Errorf("a %d-character address was sent to Mealie for a 5000-letter search", len(f.paths[0]))
	}
	c.token = "wrong"
	if _, _, err := c.Image(context.Background(), idA); !errors.Is(err, ErrRefused) {
		t.Errorf("picture with a wrong token: %v", err)
	}
	// The recipe is fine but the group lookup is refused: the whole fetch fails rather than giving a link with no group.
	only := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/users/self") {
			http.Error(w, "no", 403)
			return
		}
		_, _ = w.Write([]byte(`{"id":"` + idA + `","slug":"s","name":"S","recipeIngredient":[]}`))
	}))
	defer only.Close()
	c2, _ := New(only.URL, "t")
	if _, err := c2.Get(context.Background(), "s"); !errors.Is(err, ErrRefused) {
		t.Errorf("group refused: %v", err)
	}
}
