package recur

import (
	"testing"
	"time"
)

func ts(t *testing.T, s string) time.Time {
	t.Helper()
	x, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func TestNext(t *testing.T) {
	ny := "America/New_York"
	cases := []struct {
		name, at, repeat, tz, after, want string
		anchor                            int
	}{
		{"daily is the same time tomorrow", "2026-11-20T14:00:00Z", "daily", "UTC", "2026-11-20T14:00:00Z", "2026-11-21T14:00:00Z", 0},
		{"a missed week is skipped to the next future one", "2026-11-01T14:00:00Z", "daily", "UTC", "2026-11-20T15:00:00Z", "2026-11-21T14:00:00Z", 0},
		{"weekly keeps the weekday", "2026-11-20T14:00:00Z", "weekly", "UTC", "2026-11-20T14:00:00Z", "2026-11-27T14:00:00Z", 0},
		{"monthly keeps the day", "2026-11-20T14:00:00Z", "monthly", "UTC", "2026-11-20T14:00:00Z", "2026-12-20T14:00:00Z", 0},
		{"monthly from the 31st lands on the last day of a short month", "2026-01-31T14:00:00Z", "monthly", "UTC", "2026-01-31T14:00:00Z", "2026-02-28T14:00:00Z", 0},
		{"and goes back to the 31st (no drift)", "2026-02-28T14:00:00Z", "monthly", "UTC", "2026-02-28T14:00:00Z", "2026-03-31T14:00:00Z", 31},
		{"monthly over a year end", "2026-12-15T14:00:00Z", "monthly", "UTC", "2026-12-15T14:00:00Z", "2027-01-15T14:00:00Z", 0},
		{"leap day", "2028-01-29T14:00:00Z", "monthly", "UTC", "2028-01-29T14:00:00Z", "2028-02-29T14:00:00Z", 0},
		// 09:00 New York is 14:00Z in winter and 13:00Z in summer: the wall-clock time is what repeats.
		{"daily across the spring DST change keeps 9am local", "2026-03-07T14:00:00Z", "daily", ny, "2026-03-07T14:00:00Z", "2026-03-08T13:00:00Z", 0},
		{"daily across the autumn DST change keeps 9am local", "2026-10-31T13:00:00Z", "daily", ny, "2026-10-31T13:00:00Z", "2026-11-01T14:00:00Z", 0},
		{"an unknown zone falls back to UTC", "2026-11-20T14:00:00Z", "daily", "Not/AZone", "2026-11-20T14:00:00Z", "2026-11-21T14:00:00Z", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, _, ok := Next(ts(t, c.at), c.repeat, c.tz, ts(t, c.after), c.anchor)
			if !ok || !got.Equal(ts(t, c.want)) {
				t.Fatalf("got %v ok=%v, want %s", got, ok, c.want)
			}
		})
	}
}

func TestNextNeverGoesBackwardsOrRepeatsNothing(t *testing.T) {
	if _, _, ok := Next(time.Now(), "", "UTC", time.Now(), 0); ok {
		t.Fatal("a one-off reminder has no next time")
	}
	if _, _, ok := Next(time.Now(), "yearly", "UTC", time.Now(), 0); ok {
		t.Fatal("an unknown repeat has no next time")
	}
	at := ts(t, "2026-11-20T14:00:00Z")
	// `after` earlier than `at` must still move forward from `at`.
	got, _, _ := Next(at, "daily", "UTC", at.Add(-48*time.Hour), 0)
	if !got.After(at) {
		t.Fatalf("went backwards: %v", got)
	}
}

func TestQuietHours(t *testing.T) {
	ny := "America/New_York"
	at := func(s string) time.Time { return ts(t, s) } // UTC; New York is 5h behind in November
	cases := []struct {
		name       string
		now        string
		start, end string
		tz         string
		want       bool
	}{
		{"overnight window, late evening", "2026-11-21T04:00:00Z", "22:00", "07:00", ny, true},  // 23:00 local
		{"overnight window, early morning", "2026-11-21T11:00:00Z", "22:00", "07:00", ny, true}, // 06:00 local
		{"overnight window, daytime", "2026-11-21T17:00:00Z", "22:00", "07:00", ny, false},      // 12:00 local
		{"end is exclusive", "2026-11-21T12:00:00Z", "22:00", "07:00", ny, false},               // 07:00 local
		{"same-day window", "2026-11-21T19:30:00Z", "14:00", "16:00", ny, true},                 // 14:30 local
		{"no window set", "2026-11-21T04:00:00Z", "", "", ny, false},
		{"half set means none", "2026-11-21T04:00:00Z", "22:00", "", ny, false},
		{"equal start and end means none", "2026-11-21T04:00:00Z", "22:00", "22:00", ny, false},
	}
	for _, c := range cases {
		if got := InQuiet(at(c.now), c.start, c.end, c.tz); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestNextOnNamedDays(t *testing.T) {
	cases := []struct {
		name, at, repeat, after, want string
		days                          []int
	}{
		// 2026-11-20 is a Friday.
		{"weekly Mon/Wed/Fri moves to the next chosen day", "2026-11-20T14:00:00Z", "weekly", "2026-11-20T14:00:00Z", "2026-11-23T14:00:00Z", []int{1, 3, 5}},
		{"and from Monday to Wednesday", "2026-11-23T14:00:00Z", "weekly", "2026-11-23T14:00:00Z", "2026-11-25T14:00:00Z", []int{1, 3, 5}},
		{"a single weekday is the next week", "2026-11-20T14:00:00Z", "weekly", "2026-11-20T14:00:00Z", "2026-11-27T14:00:00Z", []int{5}},
		{"weekend days (Sunday is 0)", "2026-11-20T14:00:00Z", "weekly", "2026-11-20T14:00:00Z", "2026-11-21T14:00:00Z", []int{0, 6}},
		{"a long gap lands on the next future chosen day", "2026-11-02T14:00:00Z", "weekly", "2026-11-20T15:00:00Z", "2026-11-23T14:00:00Z", []int{1, 3, 5}},
		{"monthly 1st and 15th", "2026-11-01T14:00:00Z", "monthly", "2026-11-01T14:00:00Z", "2026-11-15T14:00:00Z", []int{1, 15}},
		{"then the 1st of next month", "2026-11-15T14:00:00Z", "monthly", "2026-11-15T14:00:00Z", "2026-12-01T14:00:00Z", []int{1, 15}},
		{"the last day of the month", "2026-01-31T14:00:00Z", "monthly", "2026-01-31T14:00:00Z", "2026-02-28T14:00:00Z", []int{LastDay}},
		{"last day in a leap February", "2028-01-31T14:00:00Z", "monthly", "2028-01-31T14:00:00Z", "2028-02-29T14:00:00Z", []int{LastDay}},
		{"the 31st falls on the last day of a short month", "2026-03-31T14:00:00Z", "monthly", "2026-03-31T14:00:00Z", "2026-04-30T14:00:00Z", []int{31}},
		{"the 30th and 31st together do not double up in April", "2026-03-31T14:00:00Z", "monthly", "2026-03-31T14:00:00Z", "2026-04-30T14:00:00Z", []int{30, 31}},
		{"unsorted days are fine", "2026-11-01T14:00:00Z", "monthly", "2026-11-01T14:00:00Z", "2026-11-10T14:00:00Z", []int{20, 10}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, _, ok := NextOn(ts(t, c.at), c.repeat, "UTC", ts(t, c.after), 0, c.days)
			if !ok || !got.Equal(ts(t, c.want)) {
				t.Fatalf("got %v ok=%v, want %s", got, ok, c.want)
			}
		})
	}
}

func TestNextOnKeepsLocalTimeAndIgnoresBadDays(t *testing.T) {
	ny := "America/New_York"
	// Friday 2026-03-06 09:00 New York (14:00Z); Monday after the clocks go forward is 09:00 local = 13:00Z.
	got, _, ok := NextOn(ts(t, "2026-03-06T14:00:00Z"), "weekly", ny, ts(t, "2026-03-06T14:00:00Z"), 0, []int{1})
	if !ok || !got.Equal(ts(t, "2026-03-09T13:00:00Z")) {
		t.Fatalf("got %v ok=%v", got, ok)
	}
	// Invalid days (a weekday of 7, a day of month 0) fall back to the plain repeat.
	a := ts(t, "2026-11-20T14:00:00Z")
	plain, _, _ := Next(a, "weekly", "UTC", a, 0)
	for _, bad := range [][]int{{7}, {-3}} {
		if got, _, _ := NextOn(a, "weekly", "UTC", a, 0, bad); !got.Equal(plain) {
			t.Fatalf("bad days %v changed the result: %v", bad, got)
		}
	}
	if ValidDays("monthly", []int{0}) || ValidDays("daily", []int{1}) || !ValidDays("monthly", []int{LastDay, 31}) || ValidDays("weekly", []int{7}) {
		t.Fatal("ValidDays accepts or rejects the wrong values")
	}
}

func TestNextFloatingFollowsTheZoneItIsReadIn(t *testing.T) {
	ny, london := "America/New_York", "Europe/London"
	cases := []struct {
		name, repeat, wall, tz, after, at, want string
		days                                    []int
	}{
		// New York 09:00 is 14:00Z in winter; London 09:00 is 09:00Z.
		{"daily 9:00 in New York", "daily", "09:00", ny, "2026-11-20T14:00:00Z", "2026-11-20T14:00:00Z", "2026-11-21T14:00:00Z", nil},
		{"the same reminder after moving to London fires at 9:00 London", "daily", "09:00", london, "2026-11-20T14:00:00Z", "2026-11-20T14:00:00Z", "2026-11-21T09:00:00Z", nil},
		{"today still counts when its time is ahead", "daily", "09:00", london, "2026-11-20T06:00:00Z", time.Time{}.Format(time.RFC3339), "2026-11-20T09:00:00Z", nil},
		{"weekly Mon/Wed read in the current zone", "weekly", "09:00", london, "2026-11-20T14:00:00Z", "2026-11-20T14:00:00Z", "2026-11-23T09:00:00Z", []int{1, 3}},
		{"monthly last day", "monthly", "09:00", london, "2026-02-10T10:00:00Z", time.Time{}.Format(time.RFC3339), "2026-02-28T09:00:00Z", []int{LastDay}},
		{"a zone ahead of UTC: Tokyo 07:30", "daily", "07:30", "Asia/Tokyo", "2026-11-20T00:00:00Z", time.Time{}.Format(time.RFC3339), "2026-11-20T22:30:00Z", nil},
		{"wall time is kept across a daylight-saving change", "daily", "09:00", ny, "2026-03-07T14:00:00Z", "2026-03-07T14:00:00Z", "2026-03-08T13:00:00Z", nil},
		{"weekly with no days falls back to the weekday of the time", "weekly", "09:00", "UTC", "2026-11-20T09:00:00Z", "2026-11-20T09:00:00Z", "2026-11-27T09:00:00Z", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := NextFloating(c.repeat, c.days, c.wall, c.tz, ts(t, c.after), ts(t, c.at))
			if !ok || !got.Equal(ts(t, c.want)) {
				t.Fatalf("got %v ok=%v, want %s", got, ok, c.want)
			}
		})
	}
	if _, ok := NextFloating("daily", nil, "nonsense", "UTC", time.Now(), time.Time{}); ok {
		t.Fatal("a bad wall time should report no next occurrence")
	}
	if _, ok := NextFloating("", nil, "09:00", "UTC", time.Now(), time.Time{}); ok {
		t.Fatal("a one-off has no next occurrence")
	}
	if !ValidZone("Europe/London") || ValidZone("") || ValidZone("Not/AZone") {
		t.Fatal("ValidZone is wrong")
	}
}

func TestTooManyDaysAreNotValidAndAreIgnoredWhenFloating(t *testing.T) {
	many := make([]int, 32)
	if ValidDays("monthly", many) {
		t.Fatal("32 days accepted")
	}
	at := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	// Invalid days fall back to the day (or weekday) of the original time instead of failing.
	for _, repeat := range []string{"weekly", "monthly"} {
		got, ok := NextFloating(repeat, many, "09:00", "UTC", at, at)
		if !ok || !got.After(at) {
			t.Fatalf("%s: %v %v", repeat, got, ok)
		}
	}
	if got, _ := NextFloating("weekly", nil, "09:00", "UTC", at, at); got.Weekday() != at.Weekday() {
		t.Fatalf("no days named: %v", got)
	}
	if got, _ := NextFloating("monthly", nil, "09:00", "UTC", at, at); got.Day() != at.Day() {
		t.Fatalf("no days named: %v", got)
	}
}
