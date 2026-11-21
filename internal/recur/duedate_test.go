package recur

import "testing"

func TestNextDueEveryKindOfRepeat(t *testing.T) {
	for _, c := range []struct {
		name, due, repeat string
		every             int
		days              []int
		today, want       string
	}{
		// daily: a fixed step from the old due date, past both it and today
		{"daily, on time", "2026-11-20", "daily", 1, nil, "2026-11-20", "2026-11-21"},
		{"daily, finished a day early", "2026-11-22", "daily", 1, nil, "2026-11-21", "2026-11-23"},
		{"daily, weeks late: from today, not from the old date", "2026-11-01", "daily", 1, nil, "2026-11-21", "2026-11-22"},
		{"every 3 days, on time", "2026-11-20", "daily", 3, nil, "2026-11-20", "2026-11-23"},
		{"every 3 days, late keeps the rhythm", "2026-11-20", "daily", 3, nil, "2026-11-24", "2026-11-26"},
		{"no due date counts as today", "", "daily", 1, nil, "2026-11-21", "2026-11-22"},
		{"zero 'every' counts as one", "2026-11-20", "daily", 0, nil, "2026-11-20", "2026-11-21"},
		// weekly without days: every 7*every days
		{"weekly", "2026-11-18", "weekly", 1, nil, "2026-11-18", "2026-11-25"},
		{"every 2 weeks", "2026-11-18", "weekly", 2, nil, "2026-11-18", "2026-12-02"},
		{"weekly, late", "2026-11-04", "weekly", 1, nil, "2026-11-21", "2026-11-25"},
		// weekly on days: the next chosen weekday
		{"Tuesday chore done on Tuesday", "2026-11-17", "weekly", 1, []int{2}, "2026-11-17", "2026-11-24"},
		{"Mon Wed Fri, done on Wednesday", "2026-11-18", "weekly", 1, []int{1, 3, 5}, "2026-11-18", "2026-11-20"},
		{"Mon Wed Fri, done on Friday goes to Monday", "2026-11-20", "weekly", 1, []int{1, 3, 5}, "2026-11-20", "2026-11-23"},
		{"weekend days", "2026-11-21", "weekly", 1, []int{0, 6}, "2026-11-21", "2026-11-22"},
		{"every other Tuesday", "2026-11-17", "weekly", 2, []int{2}, "2026-11-17", "2026-12-01"},
		{"every other Tuesday, a Tuesday in the off week is skipped", "2026-11-17", "weekly", 2, []int{2}, "2026-11-24", "2026-12-01"},
		// monthly
		{"monthly on the due day", "2026-11-15", "monthly", 1, nil, "2026-11-15", "2026-12-15"},
		{"the 31st falls on the last day of a short month", "2026-01-31", "monthly", 1, nil, "2026-01-31", "2026-02-28"},
		{"and returns to the 31st afterwards", "2026-02-28", "monthly", 1, nil, "2026-02-28", "2026-03-28"},
		{"monthly on the 1st and 15th", "2026-11-01", "monthly", 1, []int{1, 15}, "2026-11-01", "2026-11-15"},
		{"then the next month's 1st", "2026-11-15", "monthly", 1, []int{1, 15}, "2026-11-15", "2026-12-01"},
		{"last day of the month", "2026-11-30", "monthly", 1, []int{-1}, "2026-11-30", "2026-12-31"},
		{"last day, into February", "2026-01-31", "monthly", 1, []int{-1}, "2026-01-31", "2026-02-28"},
		{"every 3 months", "2026-11-15", "monthly", 3, nil, "2026-11-15", "2027-02-15"},
		{"monthly across the year end", "2026-12-20", "monthly", 1, nil, "2026-12-20", "2027-01-20"},
		{"monthly, very late", "2026-01-10", "monthly", 1, nil, "2026-11-21", "2026-12-10"},
		// yearly
		{"yearly", "2026-11-15", "yearly", 1, nil, "2026-11-15", "2027-11-15"},
		{"29 February in other years", "2024-02-29", "yearly", 1, nil, "2024-02-29", "2025-02-28"},
		{"and back in the next leap year", "2027-02-28", "yearly", 1, nil, "2027-02-28", "2028-02-28"},
		{"every 2 years", "2026-11-15", "yearly", 2, nil, "2026-11-15", "2028-11-15"},
	} {
		got, ok := NextDue(c.due, c.repeat, c.every, c.days, c.today)
		if !ok || got != c.want {
			t.Errorf("%s: NextDue(%q,%q,%d,%v,%q) = %q,%v; want %q", c.name, c.due, c.repeat, c.every, c.days, c.today, got, ok, c.want)
		}
	}
}

func TestNextDueRefusesWhatItCannotRead(t *testing.T) {
	for _, c := range []struct{ due, repeat, today string }{
		{"2026-11-20", "", "2026-11-20"},
		{"2026-11-20", "hourly", "2026-11-20"},
		{"2026-11-20", "daily", "tomorrow"},
		{"20/11/2026", "daily", "2026-11-20"},
		{"2026-02-30", "daily", "2026-11-20"},
		{"2026-11-20", "weekly", ""},
	} {
		if got, ok := NextDue(c.due, c.repeat, 1, nil, c.today); ok {
			t.Errorf("%+v: answered %q", c, got)
		}
	}
}

func TestNextDueIsAlwaysAfterBothTheOldDateAndToday(t *testing.T) {
	// Property: whatever the repeat, how late or early, the answer is strictly after the old due date and today.
	repeats := []struct {
		r    string
		days []int
	}{{"daily", nil}, {"weekly", nil}, {"weekly", []int{1, 4}}, {"monthly", nil}, {"monthly", []int{1, 31}}, {"monthly", []int{-1}}, {"yearly", nil}}
	days := []string{"2024-02-28", "2024-02-29", "2026-01-31", "2026-03-31", "2026-11-21", "2026-12-31", "2027-01-01"}
	for _, rp := range repeats {
		for _, due := range days {
			for _, today := range days {
				for _, every := range []int{1, 2, 5} {
					got, ok := NextDue(due, rp.r, every, rp.days, today)
					if !ok {
						t.Fatalf("%s %v every %d from %s on %s: no answer", rp.r, rp.days, every, due, today)
					}
					if got <= due || got <= today {
						t.Errorf("%s %v every %d: due %s today %s gave %s", rp.r, rp.days, every, due, today, got)
					}
				}
			}
		}
	}
}

func TestValidTaskDays(t *testing.T) {
	for _, c := range []struct {
		repeat string
		days   []int
		want   bool
	}{
		{"", nil, true}, {"", []int{1}, false}, {"daily", nil, true}, {"daily", []int{1}, false}, {"yearly", []int{1}, false},
		{"weekly", []int{0, 6}, true}, {"weekly", []int{7}, false}, {"monthly", []int{-1, 1, 31}, true}, {"monthly", []int{0}, false},
	} {
		if got := ValidTaskDays(c.repeat, c.days); got != c.want {
			t.Errorf("%q %v: %v, want %v", c.repeat, c.days, got, c.want)
		}
	}
}
