package recur

import (
	"sort"
	"time"
)

// TaskRepeats are the ways a task's due date can repeat ("" means once).
var TaskRepeats = []string{"", "daily", "weekly", "monthly", "yearly"}

const dayLayout = "2006-01-02"

func parseDay(s string) (time.Time, bool) {
	t, err := time.Parse(dayLayout, s)
	return t, err == nil
}

func daysBetween(a, b time.Time) int { return int(b.Sub(a).Hours() / 24) }

// NextDue is the next due date for a repeating task that has just been completed.
//
// A due date is a calendar day, not an instant, so no time zone is involved. The schedule is fixed by the old due
// date ("every Monday" stays on Mondays), and the next date is the first one strictly after both the old due date
// and today, so finishing a chore weeks late does not leave it overdue again at once and finishing early moves it
// on a full step. A task with no due date is treated as due today.
//
//	daily    every `every` days from the due date
//	weekly   every `every` weeks; with weekdays (0 Sunday to 6) on those days of every `every`th week
//	monthly  every `every` months on the due date's day of the month, or on `days` (1 to 31, or LastDay); a day a
//	         short month lacks falls on its last day
//	yearly   every `every` years on the due date's month and day (29 February falls on the 28th in other years)
//
// ok is false for an unknown repeat, a date that is not YYYY-MM-DD, or a next date past year 9999.
func NextDue(due, repeat string, every int, days []int, today string) (next string, ok bool) {
	next, ok = nextDue(due, repeat, every, days, today)
	if !ok {
		return "", false
	}
	// A repeat that runs past year 9999 (or a huge count that overflows) has no date to show: end the repeat instead of
	// storing something clients cannot read. Found by FuzzNextDue.
	n, good := parseDay(next)
	if !good {
		return "", false
	}
	if d, has := parseDay(due); has && !n.After(d) {
		return "", false
	}
	return next, true
}

// NextDueUntil is NextDue for a repeat that ends: `until` is the last day it may fall on (YYYY-MM-DD, "" for no end). When
// the next date would come after it, ok is false: the task has had its last turn, and completing it finishes it for good,
// as it does when there is no next date at all. The last day itself still counts.
func NextDueUntil(due, repeat string, every int, days []int, until, today string) (next string, ok bool) {
	next, ok = NextDue(due, repeat, every, days, today)
	if !ok || until == "" {
		return next, ok
	}
	// Dates are YYYY-MM-DD, so comparing the text is comparing the days. An end date that is not a date ends nothing:
	// the schema refuses to store one, and a repeat that never ends is the safer way to be wrong than one that stops early.
	if _, good := parseDay(until); good && next > until {
		return "", false
	}
	return next, true
}

func nextDue(due, repeat string, every int, days []int, today string) (next string, ok bool) {
	if every < 1 {
		every = 1
	}
	t, good := parseDay(today)
	if !good {
		return "", false
	}
	d := t
	if due != "" {
		if d, good = parseDay(due); !good {
			return "", false
		}
	}
	after := t
	if d.After(after) {
		after = d
	}

	switch repeat {
	case "daily":
		k := daysBetween(d, after)/every + 1
		return d.AddDate(0, 0, k*every).Format(dayLayout), true

	case "weekly":
		if len(days) == 0 {
			step := 7 * every
			k := daysBetween(d, after)/step + 1
			return d.AddDate(0, 0, k*step).Format(dayLayout), true
		}
		want := map[int]bool{}
		for _, wd := range days {
			want[wd] = true
		}
		weekStart := func(x time.Time) time.Time { return x.AddDate(0, 0, -int(x.Weekday())) }
		anchor := weekStart(d)
		// Every `every`th week has the chosen weekdays; look at most that many weeks ahead.
		for c, i := after.AddDate(0, 0, 1), 0; i < 7*every+7; c, i = c.AddDate(0, 0, 1), i+1 {
			if want[int(c.Weekday())] && (daysBetween(anchor, weekStart(c))/7)%every == 0 {
				return c.Format(dayLayout), true
			}
		}
		return "", false

	case "monthly":
		first := time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC)
		pick := days
		if len(pick) == 0 {
			pick = []int{d.Day()}
		}
		for m := 0; m < 12*100; m += every {
			month := first.AddDate(0, m, 0)
			resolved := monthDays(pick, daysIn(month.Year(), month.Month()))
			sort.Ints(resolved)
			for _, day := range resolved {
				c := time.Date(month.Year(), month.Month(), day, 0, 0, 0, 0, time.UTC)
				if c.After(after) {
					return c.Format(dayLayout), true
				}
			}
		}
		return "", false

	case "yearly":
		for y := 0; y < 200; y += every {
			year := d.Year() + y
			day := d.Day()
			if dim := daysIn(year, d.Month()); day > dim {
				day = dim
			}
			if c := time.Date(year, d.Month(), day, 0, 0, 0, 0, time.UTC); c.After(after) {
				return c.Format(dayLayout), true
			}
		}
		return "", false
	}
	return "", false
}

// ValidTaskDays reports whether days make sense for a task's repeat (the same rules as a reminder's).
func ValidTaskDays(repeat string, days []int) bool {
	if repeat != "weekly" && repeat != "monthly" {
		return len(days) == 0
	}
	return ValidDays(repeat, days)
}
