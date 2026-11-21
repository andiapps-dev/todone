package merge

import (
	"os"
	"regexp"
	"strconv"
	"testing"
)

// The server and the web app must agree on how deep tasks may nest, or the app would offer what the server then
// refuses (or refuse what the server would accept).
func TestTheWebAppAgreesOnHowDeepTasksNest(t *testing.T) {
	b, err := os.ReadFile("../../web/src/lib/schema.ts")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`export const MAX_TASK_DEPTH = (\d+);`).FindSubmatch(b)
	if m == nil {
		t.Fatal("web/src/lib/schema.ts has no MAX_TASK_DEPTH")
	}
	if n, _ := strconv.Atoi(string(m[1])); n != MaxTaskDepth {
		t.Fatalf("the web app says %d levels, the server says %d", n, MaxTaskDepth)
	}
}
