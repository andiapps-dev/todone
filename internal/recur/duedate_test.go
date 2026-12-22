package recur

import (
	"testing"
	"time"
)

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

// ---- found by mutation testing: the "every N" rules, checked against a plain-loop reference ----
//
// The table above mostly uses "every 1" and "every 2", and every 2 hides mistakes (52 weeks in a year is even, so a
// week count that is off by a year still looks right). This checks NextDue against the definition written the slow,
// obvious way, for every step from 1 to 7 and many starting points, early, on time and very late.

var refDay = func(s string) time.Time { t, _ := time.Parse("2006-01-02", s); return t }

func lastOfMonth(y int, m time.Month) int { return time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day() }

// refNext is the first date strictly after both due and today that the schedule lands on.
func refNext(due, repeat string, every int, days []int, today string) string {
	t := refDay(today)
	d := t
	if due != "" {
		d = refDay(due)
	}
	after := t
	if d.After(after) {
		after = d
	}
	weekOf := func(x time.Time) time.Time { return x.AddDate(0, 0, -int(x.Weekday())) }
	for c := after.AddDate(0, 0, 1); c.Before(after.AddDate(300, 0, 0)); c = c.AddDate(0, 0, 1) {
		gap := int(c.Sub(d).Hours() / 24)
		onMonth := func(want func(day, last int) bool) bool {
			months := (c.Year()-d.Year())*12 + int(c.Month()) - int(d.Month())
			return months >= 0 && months%every == 0 && want(c.Day(), lastOfMonth(c.Year(), c.Month()))
		}
		switch repeat {
		case "daily":
			if gap%every == 0 {
				return c.Format("2006-01-02")
			}
		case "weekly":
			if len(days) == 0 {
				if gap%(7*every) == 0 {
					return c.Format("2006-01-02")
				}
				continue
			}
			weeks := int(weekOf(c).Sub(weekOf(d)).Hours()/24) / 7
			for _, wd := range days {
				if int(c.Weekday()) == wd && weeks%every == 0 {
					return c.Format("2006-01-02")
				}
			}
		case "monthly":
			if onMonth(func(day, last int) bool {
				if len(days) == 0 {
					return day == min(d.Day(), last)
				}
				for _, w := range days {
					if (w == -1 && day == last) || (w > 0 && day == min(w, last)) {
						return true
					}
				}
				return false
			}) {
				return c.Format("2006-01-02")
			}
		case "yearly":
			years := c.Year() - d.Year()
			if years >= 0 && years%every == 0 && c.Month() == d.Month() && c.Day() == min(d.Day(), lastOfMonth(c.Year(), d.Month())) {
				return c.Format("2006-01-02")
			}
		}
	}
	return ""
}

func TestNextDueMatchesTheSlowDefinitionForEveryStep(t *testing.T) {
	starts := []string{"2024-02-29", "2026-01-31", "2026-03-30", "2026-11-17", "2026-12-31", "2027-02-28"}
	// today relative to the due date: well before, the same day, a day or two on, and months or years late
	offsets := []int{-40, -3, 0, 1, 2, 9, 31, 95, 400, 1100}
	cases := []struct {
		repeat string
		days   []int
	}{
		{"daily", nil},
		{"weekly", nil}, {"weekly", []int{2}}, {"weekly", []int{0, 6}}, {"weekly", []int{1, 3, 5}},
		{"monthly", nil}, {"monthly", []int{1, 15}}, {"monthly", []int{31}}, {"monthly", []int{-1}}, {"monthly", []int{10, -1}}, {"monthly", []int{-1, 10}}, {"monthly", []int{20, 5, 12}}, {"weekly", []int{5, 1}},
		{"yearly", nil},
	}
	checked := 0
	for _, c := range cases {
		for every := 1; every <= 7; every++ {
			for _, due := range starts {
				for _, off := range offsets {
					today := refDay(due).AddDate(0, 0, off).Format("2006-01-02")
					want := refNext(due, c.repeat, every, c.days, today)
					got, ok := NextDue(due, c.repeat, every, c.days, today)
					if want == "" || !ok || got != want {
						t.Fatalf("%s %v every %d, due %s, done on %s: got %q (ok=%v), the definition says %q", c.repeat, c.days, every, due, today, got, ok, want)
					}
					checked++
				}
			}
		}
	}
	if checked < 3000 {
		t.Fatalf("only %d cases ran", checked)
	}
}

// A repeat that would run past year 9999 ends instead of producing a date no client can read. FuzzNextDue found it:
// 9999-12-31 repeating daily gave "10000-01-01".
func TestNextDueStopsAtTheEndOfTheCalendar(t *testing.T) {
	for _, repeat := range []string{"daily", "weekly", "monthly", "yearly"} {
		if next, ok := NextDue("9999-12-31", repeat, 1, nil, "9999-12-31"); ok {
			t.Errorf("%s: got next %q, want no next date", repeat, next)
		}
	}
	if next, ok := NextDue("2026-01-01", "daily", 1<<62, nil, "2026-01-01"); ok {
		t.Errorf("huge count: got next %q, want no next date", next)
	}
	if next, ok := NextDue("9999-12-30", "daily", 1, nil, "9999-12-30"); !ok || next != "9999-12-31" {
		t.Errorf("last day: got %q %v", next, ok)
	}
}

func TestNextDueUntilStopsAfterTheEndDate(t *testing.T) {
	for _, c := range []struct {
		name, due, repeat, until, today, want string
		ok                                    bool
	}{
		{"no end date is never ending", "2026-11-20", "daily", "", "2026-11-20", "2026-11-21", true},
		{"next date before the end", "2026-11-20", "daily", "2026-11-25", "2026-11-20", "2026-11-21", true},
		{"the end day itself still counts", "2026-11-20", "daily", "2026-11-21", "2026-11-20", "2026-11-21", true},
		{"one day past the end finishes it", "2026-11-21", "daily", "2026-11-21", "2026-11-21", "", false},
		{"an end date already in the past finishes it", "2026-11-20", "weekly", "2026-01-01", "2026-11-20", "", false},
		{"late, so the next date is from today and past the end", "2026-11-01", "daily", "2026-11-10", "2026-11-21", "", false},
		{"weekly on days, the next weekday is past the end", "2026-11-20", "weekly", "2026-11-22", "2026-11-20", "", false},
		{"weekly on days, the next weekday is on the end", "2026-11-20", "weekly", "2026-11-23", "2026-11-20", "2026-11-23", true},
		{"monthly, month end before the next one", "2027-01-31", "monthly", "2027-02-27", "2027-01-31", "", false},
		{"yearly across a leap day", "2028-02-29", "yearly", "2029-03-01", "2028-02-29", "2029-02-28", true},
		{"an end date that is not a date ends nothing", "2026-11-20", "daily", "soon", "2026-11-20", "2026-11-21", true},
		{"nothing to repeat stays nothing", "2026-11-20", "", "2026-12-31", "2026-11-20", "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			days := []int(nil)
			if c.name == "weekly on days, the next weekday is past the end" || c.name == "weekly on days, the next weekday is on the end" {
				days = []int{1} // Mondays
			}
			got, ok := NextDueUntil(c.due, c.repeat, 1, days, c.until, c.today)
			if got != c.want || ok != c.ok {
				t.Fatalf("got %q, %v; want %q, %v", got, ok, c.want, c.ok)
			}
		})
	}
}
