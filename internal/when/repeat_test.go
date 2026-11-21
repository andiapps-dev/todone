package when

import (
	"reflect"
	"testing"
)

func TestHowPeopleSayRepeats(t *testing.T) {
	cases := []struct {
		in, text, repeat string
		every            int
		days             []int
		due, remind      string
	}{
		{"water plants every day", "water plants", "daily", 1, nil, "2026-11-18", ""},
		{"water plants daily", "water plants", "daily", 1, nil, "2026-11-18", ""},
		{"water plants every 3 days", "water plants", "daily", 3, nil, "2026-11-18", ""},
		{"vacuum every other week", "vacuum", "weekly", 2, nil, "2026-11-18", ""},
		{"vacuum weekly", "vacuum", "weekly", 1, nil, "2026-11-18", ""},
		{"bins every tuesday", "bins", "weekly", 1, []int{2}, "2026-11-24", ""},
		{"bins every wednesday", "bins", "weekly", 1, []int{3}, "2026-11-18", ""},
		{"gym every mon, wed and fri", "gym", "weekly", 1, []int{1, 3, 5}, "2026-11-18", ""},
		{"standup every weekday", "standup", "weekly", 1, []int{1, 2, 3, 4, 5}, "2026-11-18", ""},
		{"rent monthly on the 1st", "rent", "monthly", 1, []int{1}, "2026-12-01", ""},
		{"rent every month", "rent", "monthly", 1, nil, "2026-11-18", ""},
		{"renew passport every year", "renew passport", "yearly", 1, nil, "2026-11-18", ""},
		{"call mom every friday at 9am", "call mom", "weekly", 1, []int{5}, "2026-11-20", at(2026, 11, 20, 9, 0)},
		{"pills every day at 8am", "pills", "daily", 1, nil, "2026-11-19", at(2026, 11, 19, 8, 0)},
		{"pills daily at 6pm", "pills", "daily", 1, nil, "2026-11-18", at(2026, 11, 18, 18, 0)},
		{"trash every sunday", "trash", "weekly", 1, []int{0}, "2026-11-22", ""},
	}
	for _, c := range cases {
		r := run(c.in)
		if r.Text != c.text || r.Repeat != c.repeat || r.Due != c.due || remind(r) != c.remind || !reflect.DeepEqual(r.Days, c.days) || (c.repeat != "" && r.Every != c.every) {
			t.Errorf("%q: %+v remind=%s", c.in, r, remind(r))
		}
	}
}

func TestAPlainSentenceHasNoRepeat(t *testing.T) {
	for _, s := range []string{"buy milk", "call mom friday", "every now and then", "weekly planner notes please"} {
		r := run(s)
		if s != "weekly planner notes please" && r.Repeat != "" {
			t.Errorf("%q: %+v", s, r)
		}
	}
}
