package when

import (
	"strings"
	"testing"
	"time"
)

var ny = mustLoc("America/New_York")

func mustLoc(n string) *time.Location {
	l, err := time.LoadLocation(n)
	if err != nil {
		panic(err)
	}
	return l
}

// Wednesday 18 November 2026, 3:00 PM in New York.
var wed3pm = time.Date(2026, 11, 18, 15, 0, 0, 0, ny)

func at(y int, m time.Month, d, h, min int) string {
	return time.Date(y, m, d, h, min, 0, 0, ny).Format(time.RFC3339)
}

func run(s string) Result { return Extract(s, wed3pm, ny, nil) }

func remind(r Result) string {
	if r.Remind == nil {
		return ""
	}
	return r.Remind.In(ny).Format(time.RFC3339)
}

func TestYourTwoExamples(t *testing.T) {
	r := run("Add call mom on friday at 9AM")
	if r.Text != "Add call mom" || r.Due != "2026-11-20" || remind(r) != at(2026, 11, 20, 9, 0) || len(r.Doubts) != 0 {
		t.Fatalf("%+v remind=%s", r, remind(r))
	}
	r = run("Add check grocery list tonight at 6PM")
	if r.Text != "Add check grocery list" || r.Due != "2026-11-18" || remind(r) != at(2026, 11, 18, 18, 0) || len(r.Doubts) != 0 {
		t.Fatalf("%+v remind=%s", r, remind(r))
	}
}

func TestHowPeopleSayDates(t *testing.T) {
	cases := []struct {
		in, text, due, remind string
	}{
		{"call mom tomorrow", "call mom", "2026-11-19", ""},
		{"call mom tomorrow at 9:30 am", "call mom", "2026-11-19", at(2026, 11, 19, 9, 30)},
		{"call mom today", "call mom", "2026-11-18", ""},
		{"pay rent by friday", "pay rent", "2026-11-20", ""},
		{"pay rent due friday", "pay rent", "2026-11-20", ""},
		{"call mom on friday at 9 a.m.", "call mom", "2026-11-20", at(2026, 11, 20, 9, 0)},
		{"call mom on friday at 9 AM", "call mom", "2026-11-20", at(2026, 11, 20, 9, 0)},
		{"dentist on november 25th at 2:15 pm", "dentist", "2026-11-25", at(2026, 11, 25, 14, 15)},
		{"dentist on the 3rd of december at noon", "dentist", "2026-12-03", at(2026, 12, 3, 12, 0)},
		{"dentist on 12/3 at 4pm", "dentist", "2026-12-03", at(2026, 12, 3, 16, 0)},
		{"call mom day after tomorrow at 7pm", "call mom", "2026-11-20", at(2026, 11, 20, 19, 0)},
		{"call mom at 18:30", "call mom", "2026-11-18", at(2026, 11, 18, 18, 30)},
		{"call mom at noon tomorrow", "call mom", "2026-11-19", at(2026, 11, 19, 12, 0)},
		{"call mom in 2 hours", "call mom", "2026-11-18", at(2026, 11, 18, 17, 0)},
		{"call mom in half an hour", "call mom", "2026-11-18", at(2026, 11, 18, 15, 30)},
		{"call mom in 3 days", "call mom", "2026-11-21", at(2026, 11, 21, 15, 0)},
		{"buy milk", "buy milk", "", ""},
		{"call mom on march 3rd", "call mom", "2027-03-03", ""}, // already gone by this year: next year
		{"call mom today at 5pm", "call mom", "2026-11-18", at(2026, 11, 18, 17, 0)},
		{"call mom wednesday at 5pm", "call mom", "2026-11-18", at(2026, 11, 18, 17, 0)}, // today is Wednesday and 5pm is still to come
	}
	for _, c := range cases {
		r := run(c.in)
		if r.Text != c.text || r.Due != c.due || remind(r) != c.remind || len(r.Doubts) != 0 {
			t.Errorf("%q -> text=%q due=%q remind=%q doubts=%v\n  want text=%q due=%q remind=%q", c.in, r.Text, r.Due, remind(r), r.Doubts, c.text, c.due, c.remind)
		}
	}
}

func TestWhatItIsNotSureOfIsSaid(t *testing.T) {
	// No AM/PM: the next time it comes round, and it says so.
	r := run("call mom at 6")
	if r.Due != "2026-11-18" || remind(r) != at(2026, 11, 18, 18, 0) || len(r.Doubts) != 1 || !strings.Contains(r.Doubts[0], "No AM or PM") || !strings.Contains(r.Doubts[0], "6:00 PM") {
		t.Fatalf("%+v %s", r, remind(r))
	}
	r = run("call mom friday at 9")
	if remind(r) != at(2026, 11, 20, 9, 0) || len(r.Doubts) != 1 {
		t.Fatalf("an unqualified hour takes the earliest: %+v %s", r, remind(r))
	}
	// "next friday" is ambiguous English: taken as the Friday of next week, and said.
	r = run("call mom next friday")
	if r.Due != "2026-11-27" || len(r.Doubts) != 1 || !strings.Contains(r.Doubts[0], "next friday") {
		t.Fatalf("%+v", r)
	}
	// A time that has already passed today: no reminder, and it says so.
	r = run("call mom today at 9am")
	if r.Due != "2026-11-18" || r.Remind != nil || len(r.Doubts) != 1 || !strings.Contains(r.Doubts[0], "already passed") {
		t.Fatalf("%+v", r)
	}
	// Said on a Wednesday afternoon about Wednesday morning: rolls to next week, flagged.
	r = run("call mom wednesday at 9am")
	if r.Due != "2026-11-25" || remind(r) != at(2026, 11, 25, 9, 0) || len(r.Doubts) != 1 {
		t.Fatalf("%+v %s", r, remind(r))
	}
	// "tonight at 9" is 9 PM, not a guess.
	r = run("call mom tonight at 9")
	if remind(r) != at(2026, 11, 18, 21, 0) || len(r.Doubts) != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestDatesThatAreNotDates(t *testing.T) {
	for _, s := range []string{"buy 2 gallons milk", "read chapter 5", "call mom", "visit 5th avenue", "fix the sat nav", "mark may thank you card", "take 1/2 a pill"} {
		r := run(s)
		if r.Due != "" || r.Remind != nil || r.Text != s {
			t.Errorf("%q was treated as a date: %+v", s, r)
		}
	}
	if r := run("call mom at 25"); r.Remind != nil {
		t.Errorf("at 25: %+v", r)
	}
	if r := run("dentist on february 31"); r.Due != "" {
		t.Errorf("a day that does not exist: %+v", r)
	}
}

func TestNamesThatLookLikeDatesAreProtected(t *testing.T) {
	r := Extract("add eggs to Monday plans on tuesday at 5pm", wed3pm, ny, []string{"Monday plans"})
	if r.Text != "add eggs to Monday plans" || r.Due != "2026-11-24" || remind(r) != at(2026, 11, 24, 17, 0) {
		t.Fatalf("%+v %s", r, remind(r))
	}
	// without the protection the list name would have been read as a date
	if r := Extract("add eggs to Monday plans", wed3pm, ny, nil); r.Due == "" {
		t.Fatal("setup: Monday would be read as a date")
	}
	if r := Extract("add eggs to Monday plans", wed3pm, ny, []string{"Monday plans"}); r.Due != "" || r.Text != "add eggs to Monday plans" {
		t.Fatalf("protected: %+v", r)
	}
}

func TestTimeZonesAndDaylightSaving(t *testing.T) {
	// Saturday 7 Nov 2026 at 11pm in New York: "tomorrow at 9am" is Sunday 8 Nov, after the clocks go back (EST, not EDT).
	now := time.Date(2026, 11, 7, 23, 0, 0, 0, ny)
	r := Extract("call mom tomorrow at 9am", now, ny, nil)
	if r.Due != "2026-11-08" || r.Remind == nil || r.Remind.UTC().Format(time.RFC3339) != "2026-11-08T14:00:00Z" {
		t.Fatalf("%+v %v", r, r.Remind)
	}
	// The same words in Los Angeles mean a different instant.
	la := mustLoc("America/Los_Angeles")
	r = Extract("call mom tomorrow at 9am", time.Date(2026, 11, 18, 12, 0, 0, 0, la), la, nil)
	if r.Remind == nil || r.Remind.UTC().Format(time.RFC3339) != "2026-11-19T17:00:00Z" {
		t.Fatalf("%v", r.Remind)
	}
}

func TestNothingLeftDanglingWhenWordsAreRemoved(t *testing.T) {
	for in, want := range map[string]string{
		"call mom on friday":             "call mom",
		"call mom at 9am on friday":      "call mom",
		"call mom by tomorrow":           "call mom",
		"on friday at 9am call mom":      "call mom",
		"add milk to groceries tomorrow": "add milk to groceries",
	} {
		if got := run(in).Text; got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}

func TestPickYearRefusesDatesThatDoNotExist(t *testing.T) {
	loc := time.UTC
	now := time.Date(2028, time.March, 10, 9, 0, 0, 0, loc)
	for _, c := range []struct {
		m time.Month
		d int
	}{{0, 5}, {time.March, 0}, {time.March, 32}, {time.February, 30}, {time.February, 29}} { // 29 Feb 2028 has passed and 2029 has none
		if got, ok := pickYear(now, c.m, c.d, loc); ok {
			t.Errorf("%v %d: got %v", c.m, c.d, got)
		}
	}
	if got, ok := pickYear(now, time.February, 28, loc); !ok || got.Year() != 2029 {
		t.Errorf("28 Feb has passed this year: %v %v", got, ok)
	}
}
