package fracindex

import (
	"math/rand"
	"sort"
	"testing"
)

func mustBetween(t *testing.T, a, b string) string {
	t.Helper()
	k, err := Between(a, b)
	if err != nil {
		t.Fatalf("Between(%q,%q): %v", a, b, err)
	}
	if !Valid(k) {
		t.Fatalf("Between(%q,%q) = %q is not a valid key", a, b, k)
	}
	if a != "" && !(a < k) || b != "" && !(k < b) {
		t.Fatalf("Between(%q,%q) = %q is not strictly between", a, b, k)
	}
	return k
}

func TestBasics(t *testing.T) {
	first := mustBetween(t, "", "")
	mustBetween(t, first, "")
	mustBetween(t, "", first)
	mustBetween(t, "1", "2")
	mustBetween(t, "1", "105")
	mustBetween(t, "z", "")
	mustBetween(t, "", "1")
	mustBetween(t, "Vz", "W")
}

func TestRejectsBadInput(t *testing.T) {
	for _, c := range [][2]string{{"b", "a"}, {"a", "a"}, {"10", ""}, {"", "10"}, {"a!", ""}} {
		if _, err := Between(c[0], c[1]); err == nil {
			t.Errorf("Between(%q,%q) should fail", c[0], c[1])
		}
	}
}

func TestAppendingForeverStaysOrdered(t *testing.T) {
	var keys []string
	last := ""
	for i := 0; i < 500; i++ {
		last = mustBetween(t, last, "")
		keys = append(keys, last)
	}
	if !sort.StringsAreSorted(keys) {
		t.Fatal("appended keys not in order")
	}
}

func TestPrependingForeverStaysOrdered(t *testing.T) {
	first := ""
	var keys []string
	for i := 0; i < 500; i++ {
		first = mustBetween(t, "", first)
		keys = append([]string{first}, keys...)
	}
	if !sort.StringsAreSorted(keys) {
		t.Fatal("prepended keys not in order")
	}
}

// Always inserting into the same gap is the worst case for key growth.
func TestRepeatedInsertIntoSameGap(t *testing.T) {
	a, b := mustBetween(t, "", ""), ""
	b = mustBetween(t, a, "")
	for i := 0; i < 300; i++ {
		b = mustBetween(t, a, b)
	}
	if len(b) > 400 {
		t.Errorf("key grew to %d chars", len(b))
	}
}

// Random inserts at random positions must always leave the list sorted and
// without duplicates.
func TestRandomInsertsKeepOrderAndUniqueness(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	keys := []string{}
	for i := 0; i < 2000; i++ {
		pos := r.Intn(len(keys) + 1)
		a, b := "", ""
		if pos > 0 {
			a = keys[pos-1]
		}
		if pos < len(keys) {
			b = keys[pos]
		}
		k := mustBetween(t, a, b)
		keys = append(keys[:pos], append([]string{k}, keys[pos:]...)...)
	}
	if !sort.StringsAreSorted(keys) {
		t.Fatal("not sorted")
	}
	seen := map[string]bool{}
	for _, k := range keys {
		if seen[k] {
			t.Fatalf("duplicate key %q", k)
		}
		seen[k] = true
	}
}

func TestBetweenNeighbouringDigitsShortensTheUpperKey(t *testing.T) {
	got, err := Between("a", "bz")
	if err != nil || !("a" < got && got < "bz") {
		t.Fatalf("got %q, %v", got, err)
	}
}
