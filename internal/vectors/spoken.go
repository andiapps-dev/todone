package vectors

import (
	"math/rand"
	"strings"
	"time"

	"todone-web-api/internal/when"
)

// SpokenCase is one sentence put to when.Extract at a given moment (New York wall clock), and Go's answer. The
// TypeScript port that powers the typed quick add must give exactly this.
type SpokenCase struct {
	Now     string   `json:"now"` // "2006-01-02T15:04:05" in America/New_York
	Text    string   `json:"text"`
	Protect []string `json:"protect,omitempty"`
	Want    struct {
		Text   string   `json:"text"`
		Due    string   `json:"due"`
		Remind string   `json:"remind"` // wall clock "2006-01-02T15:04:05", or ""
		Said   string   `json:"said"`
		Doubts []string `json:"doubts"`
		Repeat string   `json:"repeat"`
		Every  int      `json:"every"`
		Days   []int    `json:"days"`
	} `json:"want"`
}

const wall = "2006-01-02T15:04:05"

func genSpoken(r *rand.Rand) []SpokenCase {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		panic(err)
	}
	nows := []time.Time{
		time.Date(2026, 11, 18, 15, 0, 0, 0, ny),  // a Wednesday afternoon
		time.Date(2026, 11, 20, 16, 30, 0, 0, ny), // Friday after 9
		time.Date(2026, 12, 31, 23, 10, 0, 0, ny), // the last evening of the year
		time.Date(2028, 2, 28, 8, 0, 0, 0, ny),    // the day before a leap day
		time.Date(2026, 11, 17, 0, 5, 0, 0, ny),   // just after midnight
		time.Date(2026, 3, 31, 12, 0, 0, 0, ny),   // a month end, noon
	}
	var out []SpokenCase
	add := func(now time.Time, text string, protect []string) {
		res := when.Extract(text, now, ny, protect)
		c := SpokenCase{Now: now.Format(wall), Text: text, Protect: protect}
		c.Want.Text, c.Want.Due, c.Want.Said = res.Text, res.Due, res.Said
		c.Want.Doubts = append([]string{}, res.Doubts...)
		if res.Remind != nil {
			c.Want.Remind = res.Remind.In(ny).Format(wall)
		}
		c.Want.Repeat, c.Want.Every = res.Repeat, res.Every
		c.Want.Days = append([]int{}, res.Days...)
		out = append(out, c)
	}
	prefixes := []string{"call mom", "Add buy milk", "pay rent"}
	dates := []string{"", "today", "tonight", "tomorrow", "day after tomorrow", "on friday", "by monday", "next friday", "this wednesday",
		"on sunday", "due thursday", "on november 25th", "on dec 3", "on the 3rd of december", "on 12/3", "on 2/29", "on feb 30", "on 13/1", "by 31 jan", "on 1/1"}
	times := []string{"", "at 9am", "at 9:30 pm", "at 6", "at 12", "at noon", "at midnight", "at 14:00", "at 9:30", "at 17", "at 13pm", "at 9 a.m.", "at 8 o'clock", "at 0:30", "at 12:15am"}
	for _, now := range nows {
		for _, p := range prefixes {
			for _, d := range dates {
				for _, t := range times {
					add(now, strings.TrimSpace(p+" "+d+" "+t), nil)
				}
			}
		}
		for _, d := range []string{"in 2 hours", "in an hour", "in half an hour", "in 30 minutes", "in 3 days", "in a week", "within 2 weeks", "in 90 mins", "in twenty minutes",
			"in 2 months", "in a month", "within 6 months", "in 12 months", "in 3 mins"} {
			add(now, "call mom "+d, nil)
		}
		// Next week and month, this weekend, a part of the day, the day of the month, a year, "3 dec", and the sentences
		// that must be left alone (a quantity before a month, the nth weekday of a month, a part of the day on its own).
		for _, p := range prefixes {
			for _, d := range []string{"next week", "next month", "this weekend", "on next week", "by next month", "tomorrow morning", "tomorrow afternoon", "tomorrow evening", "tomorrow night",
				"today in the morning", "day after tomorrow evening", "saturday night", "on friday morning", "this monday afternoon", "this morning", "this afternoon", "this evening",
				"on the 1st", "by the 15th", "due the 31st", "on the 29th", "on the 32nd", "on the 0th", "on dec 3 2027", "dec 3, 2027", "on the 3rd of december 2027", "on 3 dec", "on 3 dec 2027", "3rd dec",
				"by 31 jan", "1 jan 2028", "on feb 29 2028", "on feb 29 2027", "on feb 30 2027", "on 12/3/2027", "12/3/2027", "on 12/3/27", "on 2/29/2028", "12/3", "on 12/3",
				"buy 2 may flowers", "read chapter 5 may", "5 mar", "take 1/2 a pill", "first monday of the month", "last friday of the month", "2nd tuesday", "morning routine", "evening class", "night shift",
				"dec 3 1500 steps"} {
				for _, t := range []string{"", "at 9am", "at 7", "at 12", "at 14:00"} {
					add(now, strings.TrimSpace(p+" "+d+" "+t), nil)
				}
			}
		}
		for _, d := range []string{"", "tomorrow", "friday", "next week", "tomorrow morning", "on the 1st", "in 2 hours", "every day", "every monday", "at 5pm", "tomorrow at 5pm", "friday at 9", "dec 3 2027"} {
			for _, p := range []string{"remind me to call mom", "Remind me about the dentist", "please remind me to pay rent", "remind me", "reminders app"} {
				add(now, strings.TrimSpace(p+" "+d), nil)
			}
		}
		add(now, "remind me in 2 hours to call mom", nil)
		add(now, "remind me tomorrow to call mom at 9", nil)
		repeats := []string{"every other tuesday", "every other mon, wed", "every other weekday", "monday wednesday friday", "monday, wednesday and friday", "on monday & friday", "every 2 months", "every day", "daily", "every 3 days", "every other week", "weekly", "every tuesday", "every sunday", "every mon, wed and fri",
			"every weekday", "every weekend", "every thurs", "monthly on the 1st", "monthly on the 31st", "every month on the 15th", "every month", "every 2 months", "every year", "yearly", "annually", "every 100 days", "every second week"}
		for _, rp := range repeats {
			for _, t := range []string{"", "at 9am", "at 6pm", "at 8", "at 7:30am"} {
				add(now, strings.TrimSpace("water plants "+rp+" "+t), nil)
			}
			add(now, "water plants "+rp+" starting friday", nil)
			add(now, "water plants "+rp+" on november 25th", nil)
		}
		// Names that look like dates are left alone.
		add(now, "open the Monday plans tomorrow at 3pm", []string{"Monday plans"})
		add(now, "add 3pm standup to Friday notes on friday", []string{"Friday notes", "3pm standup"})
	}
	// Mixed-up sentences: words in any order, to find the cases nobody thought of.
	pool := []string{"call", "mom", "on", "at", "by", "next", "this", "in", "for", "due", "friday", "monday", "tomorrow", "today", "tonight", "9", "12", "13", "6:30",
		"am", "pm", "a.m.", "noon", "every", "other", "day", "week", "weekly", "daily", "2", "3rd", "of", "december", "nov", "30", "hours", "minutes", "and", "weekday", "the", "1st", "monthly", "o'clock", "feb", "31", "/", "12/3",
		"morning", "evening", "night", "afternoon", "month", "months", "weekend", "first", "last", "wednesday", "remind", "me", "to", "2027", "dec", "3", ",", "&", "may", "12/3/2027"}
	for i := 0; i < 2500; i++ {
		n := 2 + r.Intn(7)
		w := make([]string, n)
		for j := range w {
			w[j] = pool[r.Intn(len(pool))]
		}
		add(nows[r.Intn(len(nows))], strings.Join(w, " "), nil)
	}
	return out
}
