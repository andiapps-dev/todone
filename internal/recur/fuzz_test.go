package recur

import (
	"testing"
	"time"
)

// FuzzNextDue feeds the due-date arithmetic any combination of dates, repeats and counts. It must never panic or loop
// forever, and when it says there is a next date that must be a real date after the one it started from.
func FuzzNextDue(f *testing.F) {
	f.Add("2026-01-31", "monthly", 1, "2026-02-01")
	f.Add("2026-02-28", "yearly", 1, "2026-03-01")
	f.Add("2024-02-29", "yearly", 1, "2024-03-01")
	f.Add("2026-03-08", "weekly", 2, "2026-03-09")
	f.Add("", "daily", 0, "")
	f.Add("9999-12-31", "daily", 1, "9999-12-31")
	f.Add("2026-01-01", "daily", -5, "2026-01-01")
	f.Fuzz(func(t *testing.T, due, repeat string, every int, today string) {
		next, ok := NextDue(due, repeat, every, nil, today)
		if !ok {
			return
		}
		n, err := time.Parse("2006-01-02", next)
		if err != nil {
			t.Fatalf("next %q is not a date (due %q repeat %q every %d)", next, due, repeat, every)
		}
		if d, err := time.Parse("2006-01-02", due); err == nil && !n.After(d) {
			t.Fatalf("next %q is not after due %q (repeat %q every %d)", next, due, repeat, every)
		}
	})
}
