package version

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// ./e2e.sh is what a release runs, so every browser scenario has to be part of it. One that can only be reached with
// E2E_ONLY is never run unless somebody remembers to: that was true of the live-update scenario.
func TestTheFullBrowserRunIncludesEveryScenario(t *testing.T) {
	files, err := filepath.Glob("../../e2e/*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no browser suite found: %v", err)
	}
	var all strings.Builder
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		all.Write(b)
	}
	src := all.String()
	main, err := os.ReadFile("../../e2e/main.go")
	if err != nil {
		t.Fatal(err)
	}
	// The full run is what follows the E2E_ONLY block, which ends by returning.
	_, full, found := strings.Cut(string(main), "RESULT: all checks passed\")\n\t\treturn\n")
	if !found {
		t.Fatal("could not find where the full run starts in e2e/main.go")
	}
	declared := regexp.MustCompile(`(?m)^func (\w+Scenarios)\(\)`).FindAllStringSubmatch(src, -1)
	if len(declared) < 15 {
		t.Fatalf("only %d scenarios were found", len(declared))
	}
	// Reached from the full run directly, or from a scenario that is itself reached (links runs the popup's).
	calls := regexp.MustCompile(`(?m)^\t(\w+Scenarios)\(\)`)
	reached := map[string]bool{}
	var follow func(body string)
	follow = func(body string) {
		for _, c := range calls.FindAllStringSubmatch(body, -1) {
			if reached[c[1]] {
				continue
			}
			reached[c[1]] = true
			if _, after, ok := strings.Cut(src, "\nfunc "+c[1]+"() {\n"); ok {
				inside, _, _ := strings.Cut(after, "\n}\n")
				follow(inside)
			}
		}
	}
	follow(full)
	for _, m := range declared {
		if !reached[m[1]] {
			t.Errorf("%s is not part of the full browser run (./e2e.sh)", m[1])
		}
	}
}
