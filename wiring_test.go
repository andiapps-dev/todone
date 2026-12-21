package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A check that nothing runs protects nobody. The improvements to how ToDone is tested (docs/TESTING.md) are scripts, and a
// script nobody calls fails silently, by never being noticed. So: the ones that are checks must be in a workflow, and any
// script added later must be called by a workflow or another script, or be named here as a tool run by hand: adding one
// forces that decision.

// Checks that GitHub must run, on every push or on a schedule.
var mustBeInAWorkflow = []string{"coverage.sh", "safari.sh", "lint.sh", "skew.sh", "upgrade.sh", "fuzz.sh", "shuffle.sh", "mutate-auth.sh", "mutation-report.sh"}

// Run by a person, not by a check: setting up, making screenshots and icons, bumping versions, the all-in-one local gate.
var byHand = map[string]bool{"check.sh": true, "setup.sh": true, "version.sh": true, "icons.sh": true, "shots.sh": true, "docshots.sh": true, "e2e.sh": true}

func read(t *testing.T, paths ...string) string {
	t.Helper()
	var sb strings.Builder
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		sb.Write(b)
	}
	return sb.String()
}

func TestEveryCheckIsWiredIntoCI(t *testing.T) {
	flows, _ := filepath.Glob(".github/workflows/*.yml")
	if len(flows) == 0 {
		t.Fatal("no workflows found")
	}
	workflows := read(t, flows...)
	for _, s := range mustBeInAWorkflow {
		if !strings.Contains(workflows, "./"+s) {
			t.Errorf("%s is a check but no workflow runs it", s)
		}
	}

	scripts, _ := filepath.Glob("*.sh")
	for _, s := range scripts {
		if byHand[s] || strings.Contains(workflows, "./"+s) {
			continue
		}
		used := false
		for _, other := range scripts {
			if other != s && strings.Contains(read(t, other), s) {
				used = true
			}
		}
		if !used {
			t.Errorf("%s is called by no workflow and no other script: wire it into CI, or add it to byHand in wiring_test.go if people run it", s)
		}
	}
}

// The scheduled checks only run if their schedule is there.
func TestScheduledChecksHaveASchedule(t *testing.T) {
	for _, f := range []string{"mutation.yml", "rehearsal.yml"} {
		if !strings.Contains(read(t, ".github/workflows/"+f), "schedule:") {
			t.Errorf("%s has no schedule, so it would only run if someone remembered to", f)
		}
	}
}

// Every workflow's jobs must run on a push to main, from the gate, or on a schedule: ci.yml is what the release gate reuses,
// so a job added there is automatically a condition of publishing.
func TestReleaseIsGatedOnCI(t *testing.T) {
	pub := read(t, ".github/workflows/docker-publish.yml")
	if !strings.Contains(pub, "uses: ./.github/workflows/ci.yml") || !strings.Contains(pub, "needs: ci") {
		t.Fatal("publishing is not gated on ci.yml")
	}
	if !strings.Contains(read(t, ".github/workflows/ci.yml"), "workflow_call") {
		t.Fatal("ci.yml cannot be reused by the release")
	}
}
