package when

import (
	"strings"
	"testing"
)

// The less common ways people say a time: spelled-out and fractional amounts, every unit, noon and midnight,
// 24-hour clocks, and the "at 12" / "at 9:30" cases where the answer is a stated guess.
func TestRelativeAmountsAndUnits(t *testing.T) {
	for _, c := range []struct{ in, due, remind string }{
		{"call mom in half an hour", "2026-11-18", at(2026, 11, 18, 15, 30)},
		{"call mom in 30 minutes", "2026-11-18", at(2026, 11, 18, 15, 30)},
		{"call mom in an hour", "2026-11-18", at(2026, 11, 18, 16, 0)},
		{"call mom in 3 days", "2026-11-21", at(2026, 11, 21, 15, 0)},
		{"call mom in two weeks", "2026-12-02", at(2026, 12, 2, 15, 0)},
	} {
		r := run(c.in)
		if r.Text != "call mom" || r.Due != c.due || remind(r) != c.remind || len(r.Doubts) != 0 {
			t.Errorf("%q -> text=%q due=%s remind=%s doubts=%v", c.in, r.Text, r.Due, remind(r), r.Doubts)
		}
	}
}

func TestNoonMidnightAndTwentyFourHourClocks(t *testing.T) {
	for _, c := range []struct{ in, due, remind string }{
		{"call mom at noon", "2026-11-19", at(2026, 11, 19, 12, 0)},    // noon today has passed (it is 3 PM)
		{"call mom at midnight", "2026-11-19", at(2026, 11, 19, 0, 0)}, // the next midnight
		{"lunch at 13:30", "2026-11-19", at(2026, 11, 19, 13, 30)},     // 1:30 PM today has passed
		{"pickup at 18", "2026-11-18", at(2026, 11, 18, 18, 0)},        // a bare 24-hour hour
		{"tonight at 9", "2026-11-18", at(2026, 11, 18, 21, 0)},        // "tonight" means PM
		{"call mom in an hour", "2026-11-18", at(2026, 11, 18, 16, 0)},
	} {
		r := run(c.in)
		if r.Due != c.due || remind(r) != c.remind {
			t.Errorf("%q -> due=%s remind=%s, want %s / %s", c.in, r.Due, remind(r), c.due, c.remind)
		}
	}
}

func TestAnAmbiguousClockIsAStatedGuessNeverASilentOne(t *testing.T) {
	for _, c := range []struct{ in, remind, doubt string }{
		{"stretch at 12", at(2026, 11, 19, 12, 0), "I used 12:00 PM"},
		{"meet at 9:30", at(2026, 11, 18, 21, 30), "I used 9:30 PM"},
	} {
		r := run(c.in)
		if remind(r) != c.remind {
			t.Errorf("%q -> %s, want %s", c.in, remind(r), c.remind)
		}
		if len(r.Doubts) != 1 || !strings.Contains(r.Doubts[0], c.doubt) {
			t.Errorf("%q: the guess was not reported: %v", c.in, r.Doubts)
		}
	}
}

func TestWordsThatAreNotDatesAreLeftAlone(t *testing.T) {
	for _, in := range []string{"call mom next week", "buy a week of groceries", "read chapter 12"} {
		if r := run(in); r.Due != "" || r.Remind != nil {
			t.Errorf("%q was read as a date: due=%q remind=%v", in, r.Due, r.Remind)
		}
	}
	// A trailing connective left by removing the date is tidied away.
	if r := run("call mom on"); r.Text != "call mom" {
		t.Errorf("dangling word kept: %q", r.Text)
	}
}
