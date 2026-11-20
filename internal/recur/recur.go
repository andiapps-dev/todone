// Package recur works out repeating reminders. Only the server calls it: the
// app just shows the next time the server writes, so the two can never
// disagree about daylight-saving or month-end edge cases.
package recur

import (
	"fmt"
	"sort"
	"time"
	// Time zones travel inside the binary: the runtime image has no tzdata.
	_ "time/tzdata"
)

// Repeats a reminder can have ("" means once).
var Repeats = []string{"", "daily", "weekly", "monthly"}

// Location resolves an IANA zone name, falling back to UTC for "" or an
// unknown name so a bad value can never stop a reminder from firing.
func Location(tz string) *time.Location {
	if tz == "" {
		return time.UTC
	}
	if l, err := time.LoadLocation(tz); err == nil {
		return l
	}
	return time.UTC
}

func daysIn(year int, month time.Month) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// Next returns the first occurrence strictly after `after` (and after `at`) in
// the series that includes `at`, keeping the same wall-clock time in tz. For a
// monthly series, anchorDay is the day of the month to keep (0 = take it from
// `at`): "the 31st" lands on the last day of shorter months and returns to the
// 31st afterwards instead of drifting. It also returns the anchor day to pass
// back next time. repeat "" (or unknown) reports ok=false.
func Next(at time.Time, repeat, tz string, after time.Time, anchorDay int) (next time.Time, anchor int, ok bool) {
	return NextOn(at, repeat, tz, after, anchorDay, nil)
}

// LastDay is the monthly day value meaning "the last day of the month".
const LastDay = -1

// ValidDays reports whether days make sense for a repeat: weekly takes weekdays
// 0 (Sunday) to 6, monthly takes 1 to 31 or LastDay; other repeats take none.
func ValidDays(repeat string, days []int) bool {
	if len(days) > 31 {
		return false
	}
	for _, d := range days {
		switch repeat {
		case "weekly":
			if d < 0 || d > 6 {
				return false
			}
		case "monthly":
			if d != LastDay && (d < 1 || d > 31) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// monthDays resolves a monthly day list for one month: 31 in a short month and
// LastDay both become the month's last day; the result is sorted and unique.
func monthDays(days []int, dim int) []int {
	seen := map[int]bool{}
	var out []int
	for _, d := range days {
		if d == LastDay || d > dim {
			d = dim
		}
		if d >= 1 && !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	sort.Ints(out)
	return out
}

// NextOn is Next for a reminder that names the weekdays (weekly) or days of the
// month (monthly) it repeats on. With no days it behaves exactly like Next.
func NextOn(at time.Time, repeat, tz string, after time.Time, anchorDay int, days []int) (next time.Time, anchor int, ok bool) {
	loc := Location(tz)
	if len(days) > 0 && ValidDays(repeat, days) {
		w := at.In(loc)
		y, m, d := w.Date()
		h, mi, s := w.Clock()
		later := func(c time.Time) bool { return c.After(after) && c.After(at) }
		switch repeat {
		case "weekly":
			want := map[int]bool{}
			for _, x := range days {
				want[x] = true
			}
			for k := 0; k <= 400; k++ {
				c := time.Date(y, m, d+k, h, mi, s, 0, loc)
				if want[int(c.Weekday())] && later(c) {
					return c.UTC(), anchorDay, true
				}
			}
		case "monthly":
			for k := 0; k <= 4000; k++ {
				first := time.Date(y, m+time.Month(k), 1, 0, 0, 0, 0, time.UTC)
				for _, day := range monthDays(days, daysIn(first.Year(), first.Month())) {
					c := time.Date(first.Year(), first.Month(), day, h, mi, s, 0, loc)
					if later(c) {
						return c.UTC(), anchorDay, true
					}
				}
			}
		}
		return time.Time{}, anchorDay, false
	}
	w := at.In(loc)
	if anchorDay <= 0 || anchorDay > 31 {
		anchorDay = w.Day()
	}
	y, m, d := w.Date()
	h, mi, s := w.Clock()
	for k := 1; k <= 4000; k++ {
		var c time.Time
		switch repeat {
		case "daily":
			c = time.Date(y, m, d+k, h, mi, s, 0, loc)
		case "weekly":
			c = time.Date(y, m, d+7*k, h, mi, s, 0, loc)
		case "monthly":
			// Work from the first of the month so adding months cannot overflow.
			first := time.Date(y, m+time.Month(k), 1, 0, 0, 0, 0, time.UTC)
			day := anchorDay
			if dim := daysIn(first.Year(), first.Month()); day > dim {
				day = dim
			}
			c = time.Date(first.Year(), first.Month(), day, h, mi, s, 0, loc)
		default:
			return time.Time{}, anchorDay, false
		}
		if c.After(after) && c.After(at) {
			return c.UTC(), anchorDay, true
		}
	}
	return time.Time{}, anchorDay, false
}

// ParseClock reads "HH:MM" into minutes after midnight.
func ParseClock(s string) (int, error) {
	var h, m int
	if len(s) != 5 || s[2] != ':' {
		return 0, fmt.Errorf("must look like 22:30")
	}
	if _, err := fmt.Sscanf(s, "%d:%d", &h, &m); err != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, fmt.Errorf("must look like 22:30")
	}
	return h*60 + m, nil
}

// InQuiet reports whether `now` falls inside the quiet window [start, end) in
// tz. A window that ends before it starts runs overnight (22:00 to 07:00).
// Empty or invalid times mean no quiet hours.
func InQuiet(now time.Time, start, end, tz string) bool {
	if start == "" || end == "" {
		return false
	}
	a, err1 := ParseClock(start)
	b, err2 := ParseClock(end)
	if err1 != nil || err2 != nil || a == b {
		return false
	}
	t := now.In(Location(tz))
	cur := t.Hour()*60 + t.Minute()
	if a < b {
		return cur >= a && cur < b
	}
	return cur >= a || cur < b
}

// NextFloating is the next occurrence of a reminder that follows its owner's
// time zone: it fires at the same wall-clock time ("09:00") wherever they are,
// so the days and time are read in tz (their current zone), not the zone the
// reminder was made in. It returns the first occurrence after both `after` and
// `at` (pass the zero time for no lower bound beyond `after`), counting today
// if its time is still ahead. repeat "" reports ok=false. With no days named
// for a weekly or monthly reminder it falls back to the weekday / day of month
// of `at` in tz; the app normally names them explicitly.
func NextFloating(repeat string, days []int, wall, tz string, after, at time.Time) (time.Time, bool) {
	mins, err := ParseClock(wall)
	if err != nil {
		return time.Time{}, false
	}
	loc := Location(tz)
	h, mi := mins/60, mins%60
	base := after.In(loc)
	y, m, d := base.Date()
	later := func(c time.Time) bool { return c.After(after) && c.After(at) }
	if !ValidDays(repeat, days) {
		days = nil
	}
	switch repeat {
	case "daily":
		for k := 0; k <= 4000; k++ {
			if c := time.Date(y, m, d+k, h, mi, 0, 0, loc); later(c) {
				return c.UTC(), true
			}
		}
	case "weekly":
		if len(days) == 0 {
			days = []int{int(at.In(loc).Weekday())}
		}
		want := map[int]bool{}
		for _, x := range days {
			want[x] = true
		}
		for k := 0; k <= 400; k++ {
			c := time.Date(y, m, d+k, h, mi, 0, 0, loc)
			if want[int(c.Weekday())] && later(c) {
				return c.UTC(), true
			}
		}
	case "monthly":
		if len(days) == 0 {
			days = []int{at.In(loc).Day()}
		}
		for k := 0; k <= 4000; k++ {
			first := time.Date(y, m+time.Month(k), 1, 0, 0, 0, 0, time.UTC)
			for _, day := range monthDays(days, daysIn(first.Year(), first.Month())) {
				if c := time.Date(first.Year(), first.Month(), day, h, mi, 0, 0, loc); later(c) {
					return c.UTC(), true
				}
			}
		}
	}
	return time.Time{}, false
}

// ValidZone reports whether tz names a real IANA zone.
func ValidZone(tz string) bool {
	if tz == "" || len(tz) > 64 {
		return false
	}
	_, err := time.LoadLocation(tz)
	return err == nil
}
