package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"todone-web-api/internal/mealie"
)

const mealieIDa = "6ff9106b-6dbd-4c12-a4b8-96f699d1b5cd"

// fakeMealie answers like a Mealie for one recipe and counts how often it was asked.
func fakeMealie(t *testing.T, asked *int) *mealie.Client {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*asked++
		switch {
		case r.URL.Path == "/api/recipes":
			_, _ = w.Write([]byte(`{"items":[{"id":"` + mealieIDa + `","slug":"soup","name":"Soup","image":"x"}]}`))
		case r.URL.Path == "/api/recipes/soup":
			_, _ = w.Write([]byte(`{"id":"` + mealieIDa + `","slug":"soup","name":"Soup","image":"x","recipeIngredient":[{"display":"2 leeks"}]}`))
		case r.URL.Path == "/api/users/self":
			_, _ = w.Write([]byte(`{"groupSlug":"home"}`))
		case strings.HasPrefix(r.URL.Path, "/api/media/"):
			w.Header().Set("Content-Type", "image/webp")
			_, _ = w.Write([]byte("RIFFxxxxWEBP"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)
	c, err := mealie.New(ts.URL, "tok")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestMealieEndpointsNeedASignInAndAServerThatHasOne(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	for _, p := range []string{"/api/mealie/recipes?q=soup", "/api/mealie/recipes/soup", "/api/mealie/images/" + mealieIDa} {
		if r := sam.do("GET", p, nil); r.code != 404 {
			t.Errorf("%s with no Mealie set up: %d, want 404", p, r.code)
		}
		if r := e.raw("", "GET", p, nil); r.code != 401 {
			t.Errorf("%s without a session: %d, want 401", p, r.code)
		}
	}
	var me struct {
		Mealie bool `json:"mealie"`
	}
	sam.do("GET", "/api/me", nil).json(t, &me)
	if me.Mealie {
		t.Error("the app is told Mealie is there when it is not, so it would offer an import that cannot work")
	}
}

func TestMealieSearchRecipeAndPicture(t *testing.T) {
	e := newEnv(t)
	asked := 0
	e.srv.SetMealie(fakeMealie(t, &asked))
	sam := e.signIn("sam")

	var me struct {
		Mealie bool `json:"mealie"`
	}
	sam.do("GET", "/api/me", nil).json(t, &me)
	if !me.Mealie {
		t.Error("the app is not told Mealie is there")
	}

	var found struct {
		Recipes []mealie.Recipe `json:"recipes"`
	}
	r := sam.do("GET", "/api/mealie/recipes?q=soup", nil)
	r.json(t, &found)
	if r.code != 200 || len(found.Recipes) != 1 || found.Recipes[0].Slug != "soup" {
		t.Fatalf("search: %d %s", r.code, r.body)
	}
	var d mealie.Detail
	r = sam.do("GET", "/api/mealie/recipes/soup", nil)
	r.json(t, &d)
	if r.code != 200 || d.Name != "Soup" || len(d.Ingredients) != 1 || !strings.HasSuffix(d.URL, "/g/home/r/soup") {
		t.Fatalf("recipe: %d %s", r.code, r.body)
	}
	img := sam.do("GET", "/api/mealie/images/"+mealieIDa, nil)
	if img.code != 200 || img.h.Get("Content-Type") != "image/webp" || img.h.Get("X-Content-Type-Options") != "nosniff" || strings.Contains(img.h.Get("Cache-Control"), "public") {
		t.Fatalf("picture: %d %v", img.code, img.h)
	}
	if r := sam.do("GET", "/api/mealie/recipes/nothing", nil); r.code != 404 {
		t.Errorf("unknown recipe: %d, want 404", r.code)
	}
	if r := sam.do("GET", "/api/mealie/images/not-an-id", nil); r.code != 404 {
		t.Errorf("a bad picture id: %d, want 404", r.code)
	}
}

func TestMealieFailuresAreSaidPlainlyAndNeverPassOnMealiesWords(t *testing.T) {
	e := newEnv(t)
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "secret internal detail", 401)
	}))
	c, _ := mealie.New(down.URL, "tok")
	e.srv.SetMealie(c)
	sam := e.signIn("sam")
	r := sam.do("GET", "/api/mealie/recipes?q=x", nil)
	if r.code != 502 || !strings.Contains(string(r.body), "access token") || strings.Contains(string(r.body), "secret internal detail") {
		t.Errorf("a refused token: %d %s", r.code, r.body)
	}
	down.Close()
	r = sam.do("GET", "/api/mealie/recipes?q=x", nil)
	if r.code != 502 || !strings.Contains(string(r.body), "could not be reached") {
		t.Errorf("a server that is gone: %d %s", r.code, r.body)
	}
}

func TestMealieRequestsCountAgainstThePersonsAllowance(t *testing.T) {
	e := newEnv(t)
	asked := 0
	e.srv.SetMealie(fakeMealie(t, &asked))
	e.srv.SetWriteLimit(2, 0.001, nil)
	sam := e.signIn("sam")
	var codes []int
	for i := 0; i < 5; i++ {
		codes = append(codes, sam.do("GET", "/api/mealie/recipes?q=soup", nil).code)
	}
	if codes[len(codes)-1] != 429 || asked > 3 {
		t.Errorf("replies %v after %d calls to Mealie: a person can hammer Mealie through this server", codes, asked)
	}
}
