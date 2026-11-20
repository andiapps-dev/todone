package vectors

import (
	"bytes"
	"os"
	"testing"
)

// The committed vectors must be exactly what the Go code produces now. If this
// fails the Go clock/ordering/merge behaviour changed: regenerate with
//
//	go run ./cmd/genvectors > web/testdata/vectors.json
//
// and make sure the TypeScript client (web/src/lib) still passes against them.
func TestCommittedVectorsAreCurrent(t *testing.T) {
	want, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("../../web/testdata/vectors.json")
	if err != nil {
		t.Fatalf("vectors file missing: %v (run: go run ./cmd/genvectors > web/testdata/vectors.json)", err)
	}
	if !bytes.Equal(bytes.TrimSpace(got), bytes.TrimSpace(want)) {
		t.Fatal("web/testdata/vectors.json is out of date with the Go implementation; regenerate it (go run ./cmd/genvectors > web/testdata/vectors.json) and re-run the web tests")
	}
}

func TestGenerationIsDeterministic(t *testing.T) {
	a, _ := Generate()
	b, _ := Generate()
	if !bytes.Equal(a, b) {
		t.Fatal("vector generation is not deterministic")
	}
}
