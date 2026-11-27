package version

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// ./check.sh runs the test scripts side by side. These keep what that depends on.
func readScript(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("../../" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Linux gives outgoing connections ports from 32768 up. A database published on one of those can find it already taken
// by some unrelated connection ("address already in use"), which happened with 55434.
func TestTheTestScriptsListenBelowThePortsLinuxHandsOut(t *testing.T) {
	seen := map[int]string{}
	for _, script := range []string{"test.sh", "test-web.sh", "e2e.sh"} {
		found := regexp.MustCompile(`(?m)^\w*PORT=\$\{\w+:-(\d+)\}`).FindAllStringSubmatch(readScript(t, script), -1)
		if len(found) == 0 {
			t.Fatalf("%s: no port found", script)
		}
		for _, m := range found {
			port, _ := strconv.Atoi(m[1])
			if port >= 32768 {
				t.Errorf("%s listens on %d", script, port)
			}
			if other, taken := seen[port]; taken {
				t.Errorf("%s and %s both listen on %d, so they cannot run together", other, script, port)
			}
			seen[port] = script
		}
	}
}

// Only the dev server needs a port on this machine. Publishing it for every command meant two could not run at once.
func TestOnlyTheDevServerPublishesAPort(t *testing.T) {
	for _, line := range strings.Split(readScript(t, "web.sh"), "\n") {
		if strings.Contains(line, "5173:5173") && !strings.Contains(line, "run dev") {
			t.Errorf("web.sh publishes the dev port for every command: %s", strings.TrimSpace(line))
		}
	}
}

func TestCheckRunsWhatAReleaseNeeds(t *testing.T) {
	check := readScript(t, "check.sh")
	for _, want := range []string{"./coverage.sh", "./web.sh npm run check", "E2E_SKIP_BUILD=1 ./e2e.sh", "./web.sh npm run build"} {
		if !strings.Contains(check, want) {
			t.Errorf("check.sh no longer runs %q", want)
		}
	}
	if !strings.Contains(readScript(t, "e2e.sh"), "E2E_SKIP_BUILD") {
		t.Error("e2e.sh would rebuild the web app while the other steps are compiling it in")
	}
}

// Found when a run was interrupted: Ctrl-C did not reach the background steps at all, and a kill signalled everything
// twice, the second time in the middle of removing the databases. (Checked by hand in a terminal: interrupting a real
// run left no database and no script.)
func TestStoppingTheChecksCleansUp(t *testing.T) {
	check := readScript(t, "check.sh")
	for _, want := range []string{"\nset -m\n", "trap '' INT TERM", `kill -TERM -- "-$g"`, "trap stop INT TERM"} {
		if !strings.Contains(check, want) {
			t.Errorf("check.sh lost %q", want)
		}
	}
	if strings.Contains(check, "kill 0") {
		t.Error("check.sh signals itself and everything again, which can kill the clean-up")
	}
	// A run that is killed outright can clean nothing up, so the next one does.
	for _, script := range []string{"test.sh", "test-web.sh", "e2e.sh"} {
		if !strings.Contains(readScript(t, script), ". ./sweep.sh\nsweep ") {
			t.Errorf("%s does not clear away databases left by a killed run", script)
		}
	}
	if !strings.Contains(readScript(t, "sweep.sh"), `[ -d "/proc/${name##*-}" ] ||`) {
		t.Error("sweep.sh could remove the database of a run that is still going")
	}
}
