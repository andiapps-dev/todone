package api

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"todone-web-api/internal/auth"
	"todone-web-api/internal/sim"
	"todone-web-api/internal/store"
)

// The multi-user simulation, with every device talking to the real HTTP API
// as a signed-in user. Everything the store-level simulation checks (convergence,
// privacy, authorization, no silent loss) must still hold with sessions, JSON
// encoding, request limits and routing in the path.

func envInt(name string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil && v > 0 {
		return v
	}
	return def
}

// httpWorld wires a simulation World to the API served by e.
func httpWorld(t *testing.T, e *env, cfg sim.Config) *sim.World {
	t.Helper()
	tokens := map[string]string{}
	usernames := map[string]string{}
	cfg.NewServer = func(u store.User) sim.Server {
		tok, ok := tokens[u.ID]
		if !ok {
			var err error
			tok, err = testStore.CreateSession(context.Background(), u.ID, "sim", 24*time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			tokens[u.ID] = tok
			usernames[u.ID] = u.Username
		}
		return &sim.HTTPServer{Base: e.base, Token: tok, Cookie: auth.SessionCookie}
	}
	cfg.NewAdmin = func(users []store.User) sim.Admin {
		for _, u := range users {
			usernames[u.ID] = u.Username
			if _, ok := tokens[u.ID]; !ok {
				tok, err := testStore.CreateSession(context.Background(), u.ID, "sim-admin", 24*time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				tokens[u.ID] = tok
			}
		}
		return &sim.HTTPAdmin{Base: e.base, Cookie: auth.SessionCookie, Tokens: tokens, Usernames: usernames}
	}
	w, err := sim.NewWorld(context.Background(), testStore, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func finish(t *testing.T, w *sim.World, seed int64) {
	t.Helper()
	ctx := context.Background()
	var v []string
	if err := w.Heal(ctx); err != nil {
		v = append(v, "HEAL: "+err.Error())
	}
	v = append(v, w.Verify(ctx)...)
	if len(v) > 0 {
		var sb strings.Builder
		fmt.Fprintf(&sb, "seed %d FAILED over HTTP\n", seed)
		for _, x := range v {
			fmt.Fprintf(&sb, "  VIOLATION: %s\n", x)
		}
		fmt.Fprintf(&sb, "--- last operations ---\n%s\n", w.Log())
		t.Fatal(sb.String())
	}
}

func TestSimulationOverHTTP(t *testing.T) {
	seeds := envInt("SIM_SEEDS", 25) / 2
	if seeds < 5 {
		seeds = 5
	}
	for seed := int64(1); seed <= int64(seeds); seed++ {
		e := newEnv(t, envOpts{sessionTTL: 24 * time.Hour})
		w := httpWorld(t, e, sim.Config{Seed: seed, Steps: 120, Faults: seed%2 == 0, Share: true, Adversarial: true})
		w.Run(context.Background())
		finish(t, w, seed)
	}
}

func TestSimulationOverHTTPConcurrent(t *testing.T) {
	seeds := envInt("SIM_SEEDS", 25) / 5
	if seeds < 3 {
		seeds = 3
	}
	for seed := int64(1); seed <= int64(seeds); seed++ {
		e := newEnv(t, envOpts{sessionTTL: 24 * time.Hour})
		w := httpWorld(t, e, sim.Config{Seed: 2000 + seed, Users: 4, Steps: 50, Faults: true, Adversarial: true})
		ctx := context.Background()
		if err := w.Setup(ctx); err != nil {
			t.Fatalf("seed %d: setup: %v", seed, err)
		}
		w.RunConcurrent(ctx, 50)
		finish(t, w, 2000+seed)
	}
}
