// Package when finds a spoken date and time in a sentence ("... on friday at 9am", "... tonight at 6pm",
// "... in 2 hours") and works out the due date and reminder time. It removes those words from the sentence
// and, whenever it had to interpret something (no AM/PM given, "next friday", a time that has already
// passed), says so in Doubts, so the caller can ask the person to check rather than silently guess.
package when

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"todone-web-api/internal/recur"
)

// Result is what was understood.
type Result struct {
	Text   string     // the sentence with the date and time words removed
	Due    string     // "YYYY-MM-DD" in the person's time zone, or ""
	Remind *time.Time // when to remind, or nil (a date alone sets a due date only)
	Said   string     // the words that were understood, for the confirmation
	Doubts []string   // things that were interpreted, not stated

	// A repeat said in words ("every tuesday", "daily", "every 2 weeks"): how the task repeats. Repeat is "" when none.
	Repeat string // daily, weekly, monthly or yearly
	Every  int    // every N days/weeks/..., at least 1 when Repeat is set
	Days   []int  // weekly: weekdays 0 (Sunday) to 6; monthly: days of the month
}

const months = `january|february|march|april|may|june|july|august|september|october|november|december|jan|feb|mar|apr|jun|jul|aug|sept|sep|oct|nov|dec`

var (
	reDelta    = regexp.MustCompile(`(?i)\b(?:in|within)\s+(?:(\d+|an?|one|two|three|four|five|six|ten|fifteen|twenty|thirty)|(half\s+an?))\s*(minutes?|mins?|hours?|hrs?|days?|weeks?)\b`)
	reDayWord  = regexp.MustCompile(`(?i)\b(?:(?:on|by|for|due)\s+)?(day\s+after\s+tomorrow|tomorrow|tonight|today)\b`)
	reWeekday  = regexp.MustCompile(`(?i)\b(?:(on|by|for|due|this|next)\s+)?(monday|tuesday|wednesday|thursday|friday|saturday|sunday)\b`)
	reMonthDay = regexp.MustCompile(`(?i)\b(?:(?:on|by|for|due)\s+)?(?:the\s+)?(` + months + `)\.?\s+(\d{1,2})(?:st|nd|rd|th)?\b`)
	reDayMonth = regexp.MustCompile(`(?i)\b(?:(?:on|by|for|due)\s+)?(?:the\s+)?(\d{1,2})(?:st|nd|rd|th)?\s+of\s+(` + months + `)\b`)
	reNumeric  = regexp.MustCompile(`(?i)\b(?:on|by|for|due)\s+(\d{1,2})/(\d{1,2})\b`)

	reEveryN    = regexp.MustCompile(`(?i)\bevery\s+(\d{1,2}|other|second|two|three|four)\s*(days?|weeks?|months?|years?)\b`)
	reEveryUnit = regexp.MustCompile(`(?i)\bevery\s+(day|week|month|year|weekday|weekend)\b`)
	reEveryDays = regexp.MustCompile(`(?i)\bevery\s+((?:mon|tues?|wed(?:nes)?|thu(?:rs?)?|fri|sat(?:ur)?|sun)(?:day)?s?(?:\s*(?:,|and|&)\s*(?:mon|tues?|wed(?:nes)?|thu(?:rs?)?|fri|sat(?:ur)?|sun)(?:day)?s?)*)\b`)
	reAdverb    = regexp.MustCompile(`(?i)\b(daily|weekly|monthly|yearly|annually)\b`)
	reMonthlyOn = regexp.MustCompile(`(?i)\b(?:monthly|every\s+month)\s+on\s+the\s+(\d{1,2})(?:st|nd|rd|th)\b`)
	reDayName   = regexp.MustCompile(`(?i)(mon|tue|wed|thu|fri|sat|sun)`)
	reTime12    = regexp.MustCompile(`(?i)\b(?:at\s+)?(\d{1,2})(?::(\d{2}))?\s*([ap])\.?\s?m\b\.?`)
	reNoon      = regexp.MustCompile(`(?i)\b(?:at\s+)?(noon|midnight)\b`)
	reTime24    = regexp.MustCompile(`(?i)\bat\s+([01]?\d|2[0-3]):([0-5]\d)\b`)
	reTimeAt    = regexp.MustCompile(`(?i)\bat\s+(\d{1,2})(?:\s*o'?clock)?\b`)
	reSpaces    = regexp.MustCompile(`\s+`)
	reDangling  = regexp.MustCompile(`(?i)(?:^|\s)(?:on|at|by|for|due|this|next|in)\s*$`)
)

var monthNumber = map[string]time.Month{
	"jan": 1, "january": 1, "feb": 2, "february": 2, "mar": 3, "march": 3, "apr": 4, "april": 4, "may": 5,
	"jun": 6, "june": 6, "jul": 7, "july": 7, "aug": 8, "august": 8, "sep": 9, "sept": 9, "september": 9,
	"oct": 10, "october": 10, "nov": 11, "november": 11, "dec": 12, "december": 12,
}

var weekdayNumber = map[string]time.Weekday{
	"sunday": time.Sunday, "monday": time.Monday, "tuesday": time.Tuesday, "wednesday": time.Wednesday,
	"thursday": time.Thursday, "friday": time.Friday, "saturday": time.Saturday,
}

var wordNumber = map[string]float64{"a": 1, "an": 1, "one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "ten": 10, "fifteen": 15, "twenty": 20, "thirty": 30}

// cut removes the first match of re from text and returns its groups.
func cut(re *regexp.Regexp, text string) (groups []string, rest string, ok bool) {
	loc := re.FindStringSubmatchIndex(text)
	if loc == nil {
		return nil, text, false
	}
	for i := 0; i < len(loc); i += 2 {
		if loc[i] < 0 {
			groups = append(groups, "")
		} else {
			groups = append(groups, text[loc[i]:loc[i+1]])
		}
	}
	return groups, text[:loc[0]] + " " + text[loc[1]:], true
}

func day(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// Extract finds the date and time in a sentence. `protect` are names (lists, tasks) that may contain date-like
// words ("Monday plans"): those are left alone.
func Extract(sentence string, now time.Time, loc *time.Location, protect []string) Result {
	now = now.In(loc)
	text := reSpaces.ReplaceAllString(strings.TrimSpace(sentence), " ")

	// Protect names that look like dates.
	hold := map[string]string{}
	for _, name := range protect {
		if !looksDated(name) {
			continue
		}
		re := regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(name) + `\b`)
		text = re.ReplaceAllStringFunc(text, func(m string) string {
			key := "\x01" + strconv.Itoa(len(hold)) + "\x01"
			hold[key] = m
			return key
		})
	}
	restore := func(s string) string {
		for k, v := range hold {
			s = strings.ReplaceAll(s, k, v)
		}
		return s
	}
	finish := func(r Result, text string) Result {
		text = reSpaces.ReplaceAllString(strings.TrimSpace(text), " ")
		for reDangling.MatchString(text) {
			text = strings.TrimSpace(reDangling.ReplaceAllString(text, ""))
		}
		r.Text = restore(text)
		return r
	}

	var said []string
	var res Result

	// "in 2 hours": an instant relative to now.
	if g, rest, ok := cut(reDelta, text); ok {
		n := 1.0
		if g[2] != "" && g[1] == "" { // "half an hour"
			n = 0.5
		} else if v, err := strconv.ParseFloat(g[1], 64); err == nil {
			n = v
		} else if v, ok := wordNumber[strings.ToLower(g[1])]; ok {
			n = v
		}
		unit := strings.ToLower(g[3])
		var d time.Duration
		switch {
		case strings.HasPrefix(unit, "min"):
			d = time.Duration(n * float64(time.Minute))
		case strings.HasPrefix(unit, "h"):
			d = time.Duration(n * float64(time.Hour))
		case strings.HasPrefix(unit, "d"):
			d = time.Duration(n * 24 * float64(time.Hour))
		default:
			d = time.Duration(n * 7 * 24 * float64(time.Hour))
		}
		at := now.Add(d).In(loc)
		res.Remind = &at
		res.Due = at.Format("2006-01-02")
		res.Said = strings.TrimSpace(g[0])
		return finish(res, rest)
	}

	// A repeat: "every tuesday", "daily", "every 2 weeks", "monthly on the 15th".
	said, text = findRepeat(&res, said, text)

	// The date.
	var date time.Time
	haveDate := false
	tonight := false
	dateKind := ""
	if g, rest, ok := cut(reDayWord, text); ok {
		switch w := strings.ToLower(strings.Join(strings.Fields(g[1]), " ")); w {
		case "today":
			date, haveDate, dateKind = day(now), true, "today"
		case "tonight":
			date, haveDate, dateKind, tonight = day(now), true, "today", true
		case "tomorrow":
			date, haveDate, dateKind = day(now).AddDate(0, 0, 1), true, "tomorrow"
		case "day after tomorrow":
			date, haveDate, dateKind = day(now).AddDate(0, 0, 2), true, "day"
		}
		text = rest
		said = append(said, strings.TrimSpace(g[0]))
	} else if g, rest, ok := cut(reWeekday, text); ok {
		wd := weekdayNumber[strings.ToLower(g[2])]
		days := (int(wd) - int(now.Weekday()) + 7) % 7
		qual := strings.ToLower(g[1])
		if qual == "next" {
			if days == 0 {
				days = 7
			}
			days += 7
			date = day(now).AddDate(0, 0, days)
			res.Doubts = append(res.Doubts, fmt.Sprintf("I took “%s” to mean %s.", strings.TrimSpace(g[0]), date.Format("Mon Jan 2")))
		} else {
			date = day(now).AddDate(0, 0, days)
		}
		haveDate, dateKind = true, "weekday"
		text = rest
		said = append(said, strings.TrimSpace(g[0]))
	} else if g, rest, ok := cut(reMonthDay, text); ok {
		d, _ := strconv.Atoi(g[2])
		date, haveDate = pickYear(now, monthNumber[strings.ToLower(g[1])], d, loc)
		text, dateKind = rest, "fixed"
		said = append(said, strings.TrimSpace(g[0]))
	} else if g, rest, ok := cut(reDayMonth, text); ok {
		d, _ := strconv.Atoi(g[1])
		date, haveDate = pickYear(now, monthNumber[strings.ToLower(g[2])], d, loc)
		text, dateKind = rest, "fixed"
		said = append(said, strings.TrimSpace(g[0]))
	} else if g, rest, ok := cut(reNumeric, text); ok {
		m, _ := strconv.Atoi(g[1])
		d, _ := strconv.Atoi(g[2])
		if m >= 1 && m <= 12 {
			date, haveDate = pickYear(now, time.Month(m), d, loc)
		}
		if haveDate {
			text, dateKind = rest, "fixed"
			said = append(said, strings.TrimSpace(g[0]))
		}
	}

	if res.Repeat != "" && !haveDate { // no date said: it starts with the first day that fits
		date, haveDate, dateKind = day(now), true, "repeat"
		if len(res.Days) > 0 { // named days: the first one that fits, today included
			y := day(now).AddDate(0, 0, -1).Format("2006-01-02")
			if first, ok := recur.NextDue(y, res.Repeat, 1, res.Days, y); ok {
				date, _ = time.ParseInLocation("2006-01-02", first, loc)
			}
		}
	}

	// The time.
	hour, minute, ampm, haveTime := 0, 0, byte(0), false
	var timeWords string
	if g, rest, ok := cut(reTime12, text); ok {
		hour, _ = strconv.Atoi(g[1])
		minute, _ = strconv.Atoi(g[2])
		ampm = strings.ToLower(g[3])[0]
		if hour >= 1 && hour <= 12 && minute <= 59 {
			haveTime, text, timeWords = true, rest, strings.TrimSpace(g[0])
		}
	}
	if !haveTime {
		if g, rest, ok := cut(reNoon, text); ok {
			haveTime, text, timeWords = true, rest, strings.TrimSpace(g[0])
			if strings.EqualFold(g[1], "noon") {
				hour, minute, ampm = 12, 0, 'p'
			} else {
				hour, minute, ampm = 12, 0, 'a'
			}
		}
	}
	if !haveTime {
		if g, rest, ok := cut(reTime24, text); ok {
			hour, _ = strconv.Atoi(g[1])
			minute, _ = strconv.Atoi(g[2])
			haveTime, text, timeWords = true, rest, strings.TrimSpace(g[0])
			if hour >= 1 && hour <= 12 { // "at 9:30" with no AM/PM is ambiguous like "at 9"
				ampm = 0
			} else {
				ampm = 'x' // 24-hour
			}
		}
	}
	if !haveTime {
		if g, rest, ok := cut(reTimeAt, text); ok {
			h, _ := strconv.Atoi(g[1])
			if h >= 1 && h <= 12 || h >= 13 && h <= 23 {
				hour, minute, haveTime, text, timeWords = h, 0, true, rest, strings.TrimSpace(g[0])
				if h >= 13 {
					ampm = 'x'
				}
			}
		}
	}
	if haveTime {
		said = append(said, timeWords)
	}
	res.Said = strings.Join(said, " ")

	if !haveDate && !haveTime {
		return finish(res, text)
	}
	if !haveTime { // a date alone: due that day, no reminder
		res.Due = date.Format("2006-01-02")
		return finish(res, text)
	}

	// Which clock times could "at 6" mean?
	type clk struct{ h, m int }
	var cands []clk
	switch {
	case ampm == 'x':
		cands = []clk{{hour, minute}}
	case ampm == 'a':
		cands = []clk{{hour % 12, minute}}
	case ampm == 'p':
		cands = []clk{{hour%12 + 12, minute}}
	case tonight && hour >= 1 && hour <= 11: // "tonight at 9" is 9 PM
		cands = []clk{{hour + 12, minute}}
	case hour == 12:
		cands = []clk{{12, minute}} // "at 12" is noon
		res.Doubts = append(res.Doubts, fmt.Sprintf("No AM or PM was given for “%s”; I used 12:%02d PM.", timeWords, minute))
	default:
		cands = []clk{{hour % 12, minute}, {hour%12 + 12, minute}}
	}
	ambiguousAMPM := ampm == 0 && !(tonight && hour >= 1 && hour <= 11) && hour != 12

	var at time.Time
	found := false
	pick := func(d time.Time) {
		for _, c := range cands {
			t := time.Date(d.Year(), d.Month(), d.Day(), c.h, c.m, 0, 0, loc)
			if t.After(now) && (!found || t.Before(at)) {
				at, found = t, true
			}
		}
	}
	switch {
	case !haveDate: // a time alone: the next time it comes round
		pick(day(now))
		if !found {
			pick(day(now).AddDate(0, 0, 1))
		}
		date = day(at)
	default:
		pick(date)
		if !found && dateKind == "repeat" && date.Equal(day(now)) { // "daily at 8am" said in the evening
			if next, ok := recur.NextDue(date.Format("2006-01-02"), res.Repeat, 1, res.Days, date.Format("2006-01-02")); ok {
				date, _ = time.ParseInLocation("2006-01-02", next, loc)
				pick(date)
				if found {
					res.Doubts = append(res.Doubts, fmt.Sprintf("%s had already passed today, so I started on %s.", timeWords, date.Format("Mon Jan 2")))
				}
			}
		}
		if !found && dateKind == "weekday" && date.Equal(day(now)) { // "friday at 9" said on a Friday afternoon
			date = date.AddDate(0, 0, 7)
			pick(date)
			if found {
				res.Doubts = append(res.Doubts, fmt.Sprintf("%s had already passed today, so I used next week (%s).", timeWords, date.Format("Mon Jan 2")))
			}
		}
	}
	res.Due = date.Format("2006-01-02")
	if !found {
		res.Doubts = append(res.Doubts, fmt.Sprintf("“%s” has already passed, so I set the due date but no reminder.", strings.TrimSpace(res.Said)))
		return finish(res, text)
	}
	res.Remind = &at
	if ambiguousAMPM {
		res.Doubts = append(res.Doubts, fmt.Sprintf("No AM or PM was given for “%s”; I used %s.", timeWords, at.Format("3:04 PM")))
	}
	return finish(res, text)
}

func looksDated(name string) bool {
	return reWeekday.MatchString(name) || reDayWord.MatchString(name) || reMonthDay.MatchString(name) || reTime12.MatchString(name) || reDelta.MatchString(name)
}

// pickYear: the next time month/day comes round (this year, or next if it has passed).
func pickYear(now time.Time, m time.Month, d int, loc *time.Location) (time.Time, bool) {
	if m < 1 || d < 1 || d > 31 {
		return time.Time{}, false
	}
	t := time.Date(now.Year(), m, d, 0, 0, 0, 0, loc)
	if t.Month() != m { // 31 February
		return time.Time{}, false
	}
	if t.Before(day(now)) {
		t = time.Date(now.Year()+1, m, d, 0, 0, 0, 0, loc)
		if t.Month() != m {
			return time.Time{}, false
		}
	}
	return t, true
}

var everyWord = map[string]int{"other": 2, "second": 2, "two": 2, "three": 3, "four": 4}

// findRepeat takes a spoken repeat out of text, records it in res, and returns the updated words said and text.
func findRepeat(res *Result, said []string, text string) ([]string, string) {
	set := func(words, repeat string, every int, days []int, rest string) ([]string, string) {
		res.Repeat, res.Every, res.Days = repeat, every, days
		return append(said, strings.TrimSpace(words)), rest
	}
	unit := func(u string) string {
		switch strings.ToLower(u)[0] {
		case 'd':
			return "daily"
		case 'w':
			return "weekly"
		case 'm':
			return "monthly"
		}
		return "yearly"
	}
	if g, rest, ok := cut(reMonthlyOn, text); ok {
		d, _ := strconv.Atoi(g[1])
		if d >= 1 && d <= 31 {
			return set(g[0], "monthly", 1, []int{d}, rest)
		}
	}
	if g, rest, ok := cut(reEveryN, text); ok {
		n, err := strconv.Atoi(g[1])
		if err != nil {
			n = everyWord[strings.ToLower(g[1])]
		}
		if n >= 1 && n <= 99 {
			return set(g[0], unit(g[2]), n, nil, rest)
		}
	}
	if g, rest, ok := cut(reEveryUnit, text); ok {
		switch w := strings.ToLower(g[1]); w {
		case "weekday":
			return set(g[0], "weekly", 1, []int{1, 2, 3, 4, 5}, rest)
		case "weekend":
			return set(g[0], "weekly", 1, []int{0, 6}, rest)
		default:
			return set(g[0], unit(w), 1, nil, rest)
		}
	}
	if g, rest, ok := cut(reEveryDays, text); ok {
		seen := map[int]bool{}
		var days []int
		for _, m := range reDayName.FindAllString(g[1], -1) {
			for name, wd := range weekdayNumber {
				if strings.HasPrefix(name, strings.ToLower(m)) && !seen[int(wd)] {
					seen[int(wd)] = true
					days = append(days, int(wd))
				}
			}
		}
		sort.Ints(days)
		return set(g[0], "weekly", 1, days, rest)
	}
	if g, rest, ok := cut(reAdverb, text); ok {
		w := strings.ToLower(g[1])
		if w == "annually" {
			w = "yearly"
		}
		return set(g[0], w, 1, nil, rest)
	}
	return said, text
}
