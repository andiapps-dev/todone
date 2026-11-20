// Package recur works out repeating reminders. Only the server calls it: the
// app just shows the next time the server writes, so the two can never
// disagree about daylight-saving or month-end edge cases.
package recur

import (
	"fmt"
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
	loc := Location(tz)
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
