package when

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// What people type or say that goes beyond a day and a clock time: next week and next month, this weekend, in months,
// a part of the day, the day of the month, a year, "3 dec", "every other tuesday", a list of weekdays and "remind me".
// Every one is also in the vectors the web app is checked against (internal/vectors), so what is typed and what is
// said are understood the same way.

func runAt(s string, now time.Time) Result { return Extract(s, now, ny, nil) }

type want struct {
	in, text, due, remind string
	repeat                string
	every                 int
	days                  []int
	doubt                 string // a part of the one doubt it should have ("" for none)
}

func check(t *testing.T, now time.Time, cases []want) {
	t.Helper()
	for _, c := range cases {
		r := runAt(c.in, now)
		bad := r.Text != c.text || r.Due != c.due || remind(r) != c.remind || r.Repeat != c.repeat || r.Every != c.every || !slices.Equal(r.Days, c.days)
		if c.doubt == "" && len(r.Doubts) != 0 {
			bad = true
		}
		if c.doubt != "" && !strings.Contains(strings.Join(r.Doubts, " | "), c.doubt) {
			bad = true
		}
		if bad {
			t.Errorf("%q\n   got  text=%q due=%s remind=%s repeat=%s/%d %v doubts=%v\n   want text=%q due=%s remind=%s repeat=%s/%d %v doubt~%q",
				c.in, r.Text, r.Due, remind(r), r.Repeat, r.Every, r.Days, r.Doubts, c.text, c.due, c.remind, c.repeat, c.every, c.days, c.doubt)
		}
	}
}

func TestNextWeekNextMonthAndThisWeekend(t *testing.T) {
	check(t, wed3pm, []want{
		{in: "call mom next week", text: "call mom", due: "2026-11-23", doubt: "Mon Nov 23"},
		{in: "pay rent next month", text: "pay rent", due: "2026-12-01", doubt: "Tue Dec 1"},
		{in: "bbq this weekend", text: "bbq", due: "2026-11-21"},
		{in: "report due next week", text: "report", due: "2026-11-23", doubt: "Mon Nov 23"},
		{in: "call mom next week at 9am", text: "call mom", due: "2026-11-23", remind: at(2026, 11, 23, 9, 0), doubt: "Mon Nov 23"},
	})
	// Said on a Monday, "next week" is the Monday after; on a Saturday "this weekend" is today; on a Sunday it is the Saturday
	// to come, the way the "This weekend" choice on a task works.
	check(t, time.Date(2026, 11, 23, 9, 0, 0, 0, ny), []want{{in: "call mom next week", text: "call mom", due: "2026-11-30", doubt: "Mon Nov 30"}})
	check(t, time.Date(2026, 11, 21, 14, 0, 0, 0, ny), []want{{in: "bbq this weekend", text: "bbq", due: "2026-11-21"}})
	check(t, time.Date(2026, 11, 22, 14, 0, 0, 0, ny), []want{{in: "bbq this weekend", text: "bbq", due: "2026-11-28"}})
	// "next month" rolls over the year.
	check(t, time.Date(2026, 12, 15, 9, 0, 0, 0, ny), []want{{in: "pay rent next month", text: "pay rent", due: "2027-01-01", doubt: "Fri Jan 1"}})
}

func TestInMonths(t *testing.T) {
	check(t, wed3pm, []want{
		{in: "plan in 2 months", text: "plan", due: "2027-01-18", remind: at(2027, 1, 18, 15, 0)},
		{in: "call in a month", text: "call", due: "2026-12-18", remind: at(2026, 12, 18, 15, 0)},
		{in: "renew within 6 months", text: "renew", due: "2027-05-18", remind: at(2027, 5, 18, 15, 0)},
	})
	// 31 January plus a month is the same day of the calendar as Go and JavaScript both work it out: 3 March.
	check(t, time.Date(2027, 1, 31, 10, 0, 0, 0, ny), []want{{in: "check in a month", text: "check", due: "2027-03-03", remind: at(2027, 3, 3, 10, 0)}})
	// "in 3 mins" and "in 3 months" are different things.
	check(t, wed3pm, []want{{in: "call in 3 mins", text: "call", due: "2026-11-18", remind: at(2026, 11, 18, 15, 3)}})
}

func TestAPartOfTheDay(t *testing.T) {
	check(t, wed3pm, []want{
		{in: "call mom tomorrow morning", text: "call mom", due: "2026-11-19", remind: at(2026, 11, 19, 9, 0), doubt: "No time was given for “morning”; I used 9:00 AM"},
		{in: "gym tomorrow afternoon", text: "gym", due: "2026-11-19", remind: at(2026, 11, 19, 14, 0), doubt: "2:00 PM"},
		{in: "gym tomorrow evening", text: "gym", due: "2026-11-19", remind: at(2026, 11, 19, 18, 0), doubt: "6:00 PM"},
		{in: "party saturday night", text: "party", due: "2026-11-21", remind: at(2026, 11, 21, 20, 0), doubt: "8:00 PM"},
		{in: "call monday in the morning", text: "call", due: "2026-11-23", remind: at(2026, 11, 23, 9, 0), doubt: "9:00 AM"},
		{in: "call this evening", text: "call", due: "2026-11-18", remind: at(2026, 11, 18, 18, 0), doubt: "6:00 PM"},
		// A time that is said wins, and the part of the day settles AM or PM, so there is nothing to guess.
		{in: "call mom tomorrow morning at 8", text: "call mom", due: "2026-11-19", remind: at(2026, 11, 19, 8, 0)},
		{in: "call mom tomorrow evening at 7", text: "call mom", due: "2026-11-19", remind: at(2026, 11, 19, 19, 0)},
		{in: "call friday afternoon at 3", text: "call", due: "2026-11-20", remind: at(2026, 11, 20, 15, 0)},
		{in: "call saturday night at 9:30", text: "call", due: "2026-11-21", remind: at(2026, 11, 21, 21, 30)},
		// This morning is already over at 3 PM: the day is set, no reminder, and it says so.
		{in: "call this morning", text: "call", due: "2026-11-18", doubt: "already passed"},
	})
	// A part of the day with no day beside it is left in the words: "morning routine" is a title.
	for _, in := range []string{"morning routine", "evening class", "night shift notes", "buy a morning paper"} {
		if r := run(in); r.Due != "" || r.Remind != nil || r.Text != in {
			t.Errorf("%q was changed: %+v", in, r)
		}
	}
	if r := run("evening class on friday"); r.Text != "evening class" || r.Due != "2026-11-20" || r.Remind != nil {
		t.Errorf("the class is not a time of day: %+v", r)
	}
}

func TestTheDayOfTheMonth(t *testing.T) {
	check(t, wed3pm, []want{
		{in: "rent on the 1st", text: "rent", due: "2026-12-01"},
		{in: "rent by the 20th", text: "rent", due: "2026-11-20"},
		{in: "pay on the 18th", text: "pay", due: "2026-11-18"}, // today still counts
		{in: "pay on the 5th at 9am", text: "pay", due: "2026-12-05", remind: at(2026, 12, 5, 9, 0)},
		{in: "tax due on the 31st", text: "tax", due: "2026-12-31"},                                                   // November has no 31st
		{in: "monthly rent on the 1st", text: "rent", due: "2026-12-01", repeat: "monthly", every: 1},                 // "monthly" and the date
		{in: "rent monthly on the 1st", text: "rent", due: "2026-12-01", repeat: "monthly", every: 1, days: []int{1}}, // the repeat alone says it
	})
	// A day that does not exist, and a bare "the 5th" (which is not a date by itself), are left in the words.
	for _, in := range []string{"pay on the 32nd", "pay on the 0th", "the 5th amendment", "read the 3rd chapter"} {
		if r := run(in); r.Due != "" || r.Remind != nil || r.Text != in {
			t.Errorf("%q was changed: %+v", in, r)
		}
	}
	// 31 February never comes round: February 2028 has a 29th and no 31st, so it waits for March.
	check(t, time.Date(2028, 2, 28, 9, 0, 0, 0, ny), []want{{in: "pay on the 31st", text: "pay", due: "2028-03-31"}})
}

func TestAYear(t *testing.T) {
	check(t, wed3pm, []want{
		{in: "dentist dec 3 2027", text: "dentist", due: "2027-12-03"},
		{in: "dentist december 3, 2027 at 2pm", text: "dentist", due: "2027-12-03", remind: at(2027, 12, 3, 14, 0)},
		{in: "dentist on the 3rd of december 2027", text: "dentist", due: "2027-12-03"},
		{in: "dentist 12/3/2027", text: "dentist", due: "2027-12-03"},
		{in: "dentist on 12/3/27", text: "dentist", due: "2027-12-03"},
		{in: "dentist 3 dec 2027", text: "dentist", due: "2027-12-03"},
		{in: "dentist on 1/5/2026", text: "dentist", due: "2026-01-05"}, // a year that has passed is taken as said
		{in: "dentist dec 3", text: "dentist", due: "2026-12-03"},       // no year: the next one, as before
	})
	// A day that does not exist in that year is not a date; the words are used up all the same, as they were before years.
	if r := run("call feb 30 2027"); r.Due != "" {
		t.Errorf("30 February was accepted: %+v", r)
	}
	if r := run("call feb 29 2027"); r.Due != "" {
		t.Errorf("29 February 2027 was accepted: %+v", r)
	}
	if r := run("call feb 29 2028"); r.Due != "2028-02-29" {
		t.Errorf("29 February 2028 was refused: %+v", r)
	}
	// Four digits that are not a year (steps, an amount) are not taken for one.
	if r := run("walk dec 3 1500 steps"); r.Due != "2026-12-03" || r.Text != "walk 1500 steps" {
		t.Errorf("a count was taken for a year: %+v", r)
	}
}

func TestADayThenAMonth(t *testing.T) {
	check(t, wed3pm, []want{
		{in: "dentist on 3 dec", text: "dentist", due: "2026-12-03"},
		{in: "dentist by 31 jan", text: "dentist", due: "2027-01-31"},
		{in: "dentist 3rd dec", text: "dentist", due: "2026-12-03"},
		{in: "dentist on the 3 dec at 4pm", text: "dentist", due: "2026-12-03", remind: at(2026, 12, 3, 16, 0)},
	})
	// A bare number before a month name is a quantity, not a date.
	for _, in := range []string{"buy 2 may flowers", "read chapter 5 may", "take 1/2 a pill", "I have 12/3 tickets", "pick 3 mar bars"} {
		if r := run(in); r.Due != "" || r.Remind != nil || r.Text != in {
			t.Errorf("%q was changed: %+v", in, r)
		}
	}
}

func TestEveryOtherWeekday(t *testing.T) {
	check(t, wed3pm, []want{
		{in: "trash every other tuesday", text: "trash", due: "2026-11-24", repeat: "weekly", every: 2, days: []int{2}},
		{in: "trash every other mon, wed", text: "trash", due: "2026-11-18", repeat: "weekly", every: 2, days: []int{1, 3}},
		{in: "trash every tuesday", text: "trash", due: "2026-11-24", repeat: "weekly", every: 1, days: []int{2}},
		{in: "trash every other tuesday at 7pm", text: "trash", due: "2026-11-24", remind: at(2026, 11, 24, 19, 0), repeat: "weekly", every: 2, days: []int{2}},
	})
}

func TestSeveralWeekdaysWithoutEvery(t *testing.T) {
	check(t, wed3pm, []want{
		{in: "gym monday wednesday friday", text: "gym", due: "2026-11-18", repeat: "weekly", every: 1, days: []int{1, 3, 5}, doubt: "every week on those days"},
		{in: "gym monday, wednesday and friday at 6pm", text: "gym", due: "2026-11-18", remind: at(2026, 11, 18, 18, 0), repeat: "weekly", every: 1, days: []int{1, 3, 5}, doubt: "every week on those days"},
		{in: "gym on monday & friday", text: "gym", due: "2026-11-20", repeat: "weekly", every: 1, days: []int{1, 5}, doubt: "every week on those days"},
	})
	// One weekday is a date, as before.
	check(t, wed3pm, []want{{in: "gym friday", text: "gym", due: "2026-11-20"}})
}

func TestTheNthWeekdayOfAMonthIsNotMangled(t *testing.T) {
	for _, in := range []string{"meeting first monday of the month", "board meeting last friday of the month", "pay 2nd tuesday", "book club third thursday"} {
		if r := run(in); r.Due != "" || r.Remind != nil || r.Text != in {
			t.Errorf("%q was changed: %+v", in, r)
		}
	}
	// A later weekday in the same sentence is still a date.
	if r := run("last friday of the month report on monday"); r.Due != "2026-11-23" || r.Text != "last friday of the month report" {
		t.Errorf("%+v", r)
	}
}

func TestRemindMe(t *testing.T) {
	check(t, wed3pm, []want{
		{in: "remind me to call mom friday", text: "call mom", due: "2026-11-20", remind: at(2026, 11, 20, 9, 0), doubt: "No time was given; I used 9:00 AM"},
		{in: "remind me to call mom friday at 5pm", text: "call mom", due: "2026-11-20", remind: at(2026, 11, 20, 17, 0)},
		{in: "Remind me about the dentist tomorrow", text: "The dentist", due: "2026-11-19", remind: at(2026, 11, 19, 9, 0), doubt: "9:00 AM"},
		{in: "Please remind me to pay rent on the 1st", text: "Pay rent", due: "2026-12-01", remind: at(2026, 12, 1, 9, 0), doubt: "9:00 AM"},
		{in: "remind me in 2 hours to call mom", text: "call mom", due: "2026-11-18", remind: at(2026, 11, 18, 17, 0)},
		{in: "remind me to call mom tomorrow morning", text: "call mom", due: "2026-11-19", remind: at(2026, 11, 19, 9, 0), doubt: "“morning”"},
	})
	// Nothing to understand: the sentence is the title, "remind me" and all.
	for _, in := range []string{"remind me to call mom", "remind me", "reminders app"} {
		if r := run(in); r.Due != "" || r.Remind != nil || r.Text != in {
			t.Errorf("%q was changed: %+v", in, r)
		}
	}
	// Without "remind me", a day alone is only a due date: no reminder is invented.
	if r := run("call mom friday"); r.Remind != nil {
		t.Errorf("a reminder was invented: %+v", r)
	}
	// "remind me" and a repeat starts a daily reminder at 9.
	if r := run("remind me to water plants every day"); r.Text != "water plants" || r.Repeat != "daily" || r.Remind == nil || r.Remind.In(ny).Hour() != 9 {
		t.Errorf("%+v", r)
	}
}
