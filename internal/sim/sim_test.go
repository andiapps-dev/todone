package sim

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	_ "github.com/lib/pq"

	"todone-web-api/internal/merge"
	"todone-web-api/internal/store"
)

// Like the store tests, these need a disposable Postgres (PGDATABASE must
// contain "test"); without one they skip.
//
//	SIM_SEEDS=500  go test ./internal/sim     run more seeds
//	SIM_SEED=17    go test ./internal/sim -run TestReplay -v    replay one seed with its log
//
// Each test package owns its own schema inside the disposable database, so
// `go test ./...` (which runs packages in parallel) cannot make them trample
// each other.
const testSchema = "t_sim"

var (
	testStore *store.Store
	rawDB     *sql.DB
)

func TestMain(m *testing.M) {
	if dsn, ok := testDSN(); ok {
		admin, err := sql.Open("postgres", dsn)
		if err == nil {
			_, err = admin.Exec(`DROP SCHEMA IF EXISTS ` + testSchema + ` CASCADE; CREATE SCHEMA ` + testSchema)
			admin.Close()
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "sim: test db reset failed: %v\n", err)
		} else if s, err := store.Open(dsn + " search_path=" + testSchema); err != nil {
			fmt.Fprintf(os.Stderr, "sim: test db open failed: %v\n", err)
		} else if db, err := sql.Open("postgres", dsn+" search_path="+testSchema); err != nil {
			fmt.Fprintf(os.Stderr, "sim: test db open failed: %v\n", err)
		} else {
			testStore, rawDB = s, db
		}
	}
	if testStore == nil {
		fmt.Println("NOTE: simulation tests skipped - set PGHOST/PGUSER/PGPASSWORD/PGDATABASE (PGDATABASE must contain \"test\")")
	}
	code := m.Run()
	if testStore != nil {
		testStore.Close()
		rawDB.Close()
	}
	os.Exit(code)
}

func testDSN() (string, bool) {
	host, user, pw, name := os.Getenv("PGHOST"), os.Getenv("PGUSER"), os.Getenv("PGPASSWORD"), os.Getenv("PGDATABASE")
	if host == "" || user == "" || name == "" {
		return "", false
	}
	if !strings.Contains(strings.ToLower(name), "test") {
		fmt.Fprintf(os.Stderr, "refusing to run against %q: PGDATABASE must contain \"test\"\n", name)
		return "", false
	}
	port, ssl := os.Getenv("PGPORT"), os.Getenv("PGSSLMODE")
	if port == "" {
		port = "5432"
	}
	if ssl == "" {
		ssl = "disable"
	}
	return fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=%s", host, port, user, pw, name, ssl), true
}

func envInt(name string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil && v > 0 {
		return v
	}
	return def
}

func needDB(t *testing.T) {
	t.Helper()
	if testStore == nil {
		t.Skip("no test database configured")
	}
}

func reset(t *testing.T) {
	t.Helper()
	if _, err := rawDB.Exec(`TRUNCATE conflicts, entities, list_members, lists, users CASCADE`); err != nil {
		t.Fatal(err)
	}
}

type outcome struct {
	violations []string
	world      *World
}

func runOnce(t *testing.T, cfg Config, concurrent bool) outcome {
	t.Helper()
	reset(t)
	ctx := context.Background()
	w, err := NewWorld(ctx, testStore, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if concurrent {
		if err := w.Setup(ctx); err != nil {
			t.Fatalf("seed %d: setup: %v", cfg.Seed, err)
		}
		w.RunConcurrent(ctx, cfg.Steps)
	} else {
		w.Run(ctx)
	}
	// Verify even if healing fails: a failure to settle is itself a finding,
	// and the state at that point may show why.
	var healErr string
	if err := w.Heal(ctx); err != nil {
		healErr = "HEAL: " + err.Error()
	}
	v := w.Verify(ctx)
	if healErr != "" {
		v = append([]string{healErr}, v...)
	}
	return outcome{v, w}
}

func report(t *testing.T, cfg Config, o outcome) {
	t.Helper()
	var sb strings.Builder
	fmt.Fprintf(&sb, "seed %d FAILED (replay: SIM_SEED=%d go test ./internal/sim -run TestReplay -v)\n", cfg.Seed, cfg.Seed)
	for _, v := range o.violations {
		fmt.Fprintf(&sb, "  VIOLATION: %s\n", v)
	}
	fmt.Fprintf(&sb, "--- last operations ---\n%s\n", o.world.Log())
	t.Fatal(sb.String())
}

func TestSimulation(t *testing.T) {
	needDB(t)
	seeds := envInt("SIM_SEEDS", 25)
	type variant struct {
		name string
		cfg  Config
	}
	variants := []variant{
		{"clean-network", Config{Share: true, Adversarial: true}},
		{"flaky-network", Config{Faults: true, Share: true, Adversarial: true}},
		{"no-sharing", Config{Faults: true}},
	}
	for _, v := range variants {
		t.Run(v.name, func(t *testing.T) {
			for seed := 1; seed <= seeds; seed++ {
				cfg := v.cfg
				cfg.Seed, cfg.Steps = int64(seed), 150
				if o := runOnce(t, cfg, false); len(o.violations) > 0 {
					report(t, cfg, o)
				}
			}
		})
	}
}

// Real parallelism: every device on its own goroutine against the real DB.
// Run with -race to also check the harness itself.
func TestSimulationConcurrent(t *testing.T) {
	needDB(t)
	seeds := envInt("SIM_SEEDS", 25) / 2
	if seeds < 5 {
		seeds = 5
	}
	for seed := 1; seed <= seeds; seed++ {
		cfg := Config{Seed: int64(1000 + seed), Users: 4, Steps: 60, Faults: true, Adversarial: true}
		if o := runOnce(t, cfg, true); len(o.violations) > 0 {
			report(t, cfg, o)
		}
	}
}

func TestReplay(t *testing.T) {
	needDB(t)
	s := os.Getenv("SIM_SEED")
	if s == "" {
		t.Skip("set SIM_SEED to replay one seed")
	}
	seed, _ := strconv.Atoi(s)
	cfg := Config{Seed: int64(seed), Steps: envInt("SIM_STEPS", 150), Faults: os.Getenv("SIM_FAULTS") != "0", Share: true, Adversarial: true}
	o := runOnce(t, cfg, false)
	t.Logf("--- operations ---\n%s", o.world.LogAll())
	for _, v := range o.violations {
		t.Errorf("VIOLATION: %s", v)
	}
	for _, c := range o.world.Clients {
		t.Logf("%s: pushes=%d pulls=%d rejected=%d failed=%d", c.Name, c.Pushes, c.Pulls, c.Rejected, c.Failed)
	}
}

// A test framework is only worth trusting if it fails when it should. Each of
// these plugs in a deliberately broken server and requires the matching
// invariant to catch it within a modest number of seeds.
func TestChecksCatchBrokenServers(t *testing.T) {
	needDB(t)
	cases := []struct {
		name string
		cfg  Config
		want string // substring that must appear in some violation
	}{
		{"server silently drops writes", Config{Wrap: func(s Server) Server { return &Lossy{Inner: s, Every: 7} }}, "DIVERGED"},
		{"server leaks other users' lists", Config{Share: true, Wrap: func(s Server) Server { return &Leaky{Inner: s} }}, "PRIVACY"},
		{"server never reports conflicts", Config{Share: true, WrapAdmin: func(a Admin) Admin { return NoConflicts{a} }}, "SILENT LOSS"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for seed := 1; seed <= 40; seed++ {
				cfg := tc.cfg
				cfg.Seed, cfg.Steps = int64(seed), 150
				o := runOnce(t, cfg, false)
				for _, v := range o.violations {
					if strings.Contains(v, tc.want) {
						t.Logf("caught on seed %d: %s", seed, v)
						return
					}
				}
			}
			t.Fatalf("the checks never noticed %q in 40 seeds: the invariants are not doing their job", tc.name)
		})
	}
}

// Losing the "what had you seen" hint must degrade safely: it can only make
// the server report MORE conflicts, never hide one, so the invariants must
// still hold.
func TestMissingBaseHintOnlyOverReportsConflicts(t *testing.T) {
	needDB(t)
	for seed := 1; seed <= 15; seed++ {
		cfg := Config{Seed: int64(seed), Steps: 150, Share: true, Wrap: func(s Server) Server { return &StripBase{Inner: s} }}
		if o := runOnce(t, cfg, false); len(o.violations) > 0 {
			report(t, cfg, o)
		}
	}
}

// The nesting limit is only really tested if the simulation builds trees as deep as the limit and then tries to
// go one level further. This checks it does both, and that the server ends up with tasks at the deepest level and
// nothing deeper (and nothing else wrong with how tasks point at each other).
func TestTheSimulationBuildsTheDeepestLevelAndTriesOneMore(t *testing.T) {
	needDB(t)
	builtDeepest, triedTooDeep := 0, 0
	for seed := 1; seed <= 30; seed++ {
		cfg := Config{Share: true, Adversarial: true, Deep: true, Seed: int64(seed), Steps: 400}
		o := runOnce(t, cfg, false)
		if len(o.violations) > 0 {
			report(t, cfg, o)
		}
		log := o.world.LogAll()
		builtDeepest += strings.Count(log, fmt.Sprintf("(depth %d) ok=true", merge.MaxTaskDepth))
		triedTooDeep += strings.Count(log, "tries a forbidden change: too-deep")

		a, err := testStore.AuditStructure(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if a.Anomalies() != 0 || a.MaxDepth > merge.MaxTaskDepth {
			t.Fatalf("seed %d left the server with a bad structure: %s", seed, a)
		}
	}
	if builtDeepest == 0 {
		t.Error("no seed ever built a task at the deepest level, so the limit is not being exercised")
	}
	if triedTooDeep == 0 {
		t.Error("no seed ever tried to nest one level too deep, so the refusal is not being exercised")
	}
	t.Logf("built %d tasks at depth %d and tried %d too-deep changes over 30 seeds", builtDeepest, merge.MaxTaskDepth, triedTooDeep)
}
