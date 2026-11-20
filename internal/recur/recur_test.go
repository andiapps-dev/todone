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
