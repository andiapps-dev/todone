package when

import (
	"testing"
	"time"
)

// FuzzExtract throws arbitrary text at the date parser. Whatever is typed or dictated, it must not panic, and what it
// reports must be well-formed: a real date, a repeat with a sensible count, weekdays in range.
func FuzzExtract(f *testing.F) {
	for _, s := range []string{"", "buy milk tomorrow at 5pm", "call mom every 2 weeks", "monday plans", "on the 31st every month",
		"in 99999999999 days", "every 0 days", "at 25:61", "feb 30", "every day at noon and midnight", "\x00\xff", "12/12/12/12"} {
		f.Add(s)
	}
	loc, _ := time.LoadLocation("America/New_York")
	now := time.Date(2026, 3, 8, 1, 30, 0, 0, loc) // the night clocks change, so odd local times are in reach
	f.Fuzz(func(t *testing.T, s string) {
		r := Extract(s, now, loc, []string{"Monday plans"})
		if r.Due != "" {
			if _, err := time.Parse("2006-01-02", r.Due); err != nil {
				t.Fatalf("%q: due %q is not a date", s, r.Due)
			}
		}
		if r.Repeat != "" && r.Every < 1 {
			t.Fatalf("%q: repeat %q with count %d", s, r.Repeat, r.Every)
		}
		for _, d := range r.Days {
			if d < 0 || d > 31 {
				t.Fatalf("%q: day %d out of range", s, d)
			}
		}
	})
}
