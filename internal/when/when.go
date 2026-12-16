// Package when finds a spoken date and time in a sentence ("... on friday at 9am", "... tonight at 6pm",
// "... in 2 hours", "... next week", "... tomorrow morning", "... on the 3rd of december 2027") and works out the due date and reminder time. It removes those words from the sentence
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
	reDelta    = regexp.MustCompile(`(?i)\b(?:in|within)\s+(?:(\d+|an?|one|two|three|four|five|six|ten|fifteen|twenty|thirty)|(half\s+an?))\s*(minutes?|mins?|hours?|hrs?|days?|weeks?|months?)\b`)
	reDayWord  = regexp.MustCompile(`(?i)\b(?:(?:on|by|for|due)\s+)?(day\s+after\s+tomorrow|tomorrow|tonight|today)(?:\s+(?:in\s+the\s+)?(morning|afternoon|evening|night))?\b`)
	reThisPart = regexp.MustCompile(`(?i)\bthis\s+(morning|afternoon|evening)\b`)
	reRelative = regexp.MustCompile(`(?i)\b(?:(?:on|by|for|due)\s+)?(next\s+week|next\s+month|this\s+weekend)\b`)
	reWeekday  = regexp.MustCompile(`(?i)\b(?:(on|by|for|due|this|next)\s+)?(monday|tuesday|wednesday|thursday|friday|saturday|sunday)(?:\s+(?:in\s+the\s+)?(morning|afternoon|evening|night))?\b`)
	reMonthDay = regexp.MustCompile(`(?i)\b(?:(?:on|by|for|due)\s+)?(?:the\s+)?(` + months + `)\.?\s+(\d{1,2})(?:st|nd|rd|th)?(?:,?\s+(20\d\d))?\b`)
	reDayMonth = regexp.MustCompile(`(?i)\b(?:(?:on|by|for|due)\s+)?(?:the\s+)?(\d{1,2})(?:st|nd|rd|th)?\s+of\s+(` + months + `)(?:,?\s+(20\d\d))?\b`)
	// "3 dec", "on 3 dec 2027": a bare number before a month name is only a date with "on" or an ordinal ("3rd dec").
	reDayMonthShort = regexp.MustCompile(`(?i)\b(?:(on|by|for|due)\s+)?(?:the\s+)?(\d{1,2})(st|nd|rd|th)?\s+(` + months + `)(?:,?\s+(20\d\d))?\b`)
	reOrdinalDay    = regexp.MustCompile(`(?i)\b(?:on|by|for|due)\s+the\s+(\d{1,2})(?:st|nd|rd|th)\b`)
	// "12/3" needs "on"; with a year ("12/3/2027") it does not.
	reNumeric = regexp.MustCompile(`(?i)\b(?:(on|by|for|due)\s+)?(\d{1,2})/(\d{1,2})(?:/(\d{4}|\d{2}))?\b`)
	// A weekday after "first", "last", "2nd"...: the nth weekday of a month, which is not a date this understands.
	reOrdinalBefore = regexp.MustCompile(`(?i)\b(?:first|second|third|fourth|fifth|last|\d(?:st|nd|rd|th))\s+$`)
	reRemindMe      = regexp.MustCompile(`(?i)^\s*(?:please\s+)?remind\s+me\s+(?:to\s+|about\s+|that\s+)?`)

	reEveryN    = regexp.MustCompile(`(?i)\bevery\s+(\d{1,2}|other|second|two|three|four)\s*(days?|weeks?|months?|years?)\b`)
	reEveryUnit = regexp.MustCompile(`(?i)\bevery\s+(day|week|month|year|weekday|weekend)\b`)
	reEveryDays = regexp.MustCompile(`(?i)\bevery\s+(other\s+)?((?:mon|tues?|wed(?:nes)?|thu(?:rs?)?|fri|sat(?:ur)?|sun)(?:day)?s?(?:\s*(?:,|and|&)\s*(?:mon|tues?|wed(?:nes)?|thu(?:rs?)?|fri|sat(?:ur)?|sun)(?:day)?s?)*)\b`)
	// Two or more weekdays in a row with no "every" ("monday, wednesday and friday"): taken as every week on those days.
	reDayList   = regexp.MustCompile(`(?i)\b(?:on\s+)?((?:monday|tuesday|wednesday|thursday|friday|saturday|sunday)(?:(?:\s*,\s*(?:and\s+)?|\s+and\s+|\s*&\s*|\s+)(?:monday|tuesday|wednesday|thursday|friday|saturday|sunday))+)\b`)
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

// cutIf is cut for the first match that pred accepts (it is given the groups and the text before the match), so a
// match that is really something else can be skipped without losing a later one.
func cutIf(re *regexp.Regexp, text string, pred func(g []string, before string) bool) (groups []string, rest string, ok bool) {
	for _, loc := range re.FindAllStringSubmatchIndex(text, -1) {
		var g []string
		for i := 0; i < len(loc); i += 2 {
			if loc[i] < 0 {
				g = append(g, "")
			} else {
				g = append(g, text[loc[i]:loc[i+1]])
			}
		}
		if pred(g, text[:loc[0]]) {
			return g, text[:loc[0]] + " " + text[loc[1]:], true
		}
	}
	return nil, text, false
}

// The clock time a part of the day means when no time is said.
var partOfDay = map[string][2]int{"morning": {9, 0}, "afternoon": {14, 0}, "evening": {18, 0}, "night": {20, 0}}

// clockLabel is 9:00 as "9:00 AM".
func clockLabel(h, m int) string {
	return time.Date(2000, 1, 1, h, m, 0, 0, time.UTC).Format("3:04 PM")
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
		if r.Due != "" || r.Remind != nil || r.Repeat != "" { // "remind me to call mom friday": the title is "call mom"
			if stripped := strings.TrimSpace(reRemindMe.ReplaceAllString(text, "")); stripped != "" {
				if c := text[0]; c >= 'A' && c <= 'Z' && stripped[0] >= 'a' && stripped[0] <= 'z' { // "Remind me to call mom": "Call mom"
					stripped = string(stripped[0]-'a'+'A') + stripped[1:]
				}
				text = stripped
			}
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
		at := now
		switch {
		case strings.HasPrefix(unit, "min"):
			d = time.Duration(n * float64(time.Minute))
		case strings.HasPrefix(unit, "h"):
			d = time.Duration(n * float64(time.Hour))
		case strings.HasPrefix(unit, "d"):
			d = time.Duration(n * 24 * float64(time.Hour))
		case strings.HasPrefix(unit, "mo"): // calendar months, on the same day and time
			at = now.AddDate(0, int(n), 0)
		default:
			d = time.Duration(n * 7 * 24 * float64(time.Hour))
		}
		at = at.Add(d).In(loc)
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
	part := "" // "morning", "afternoon", "evening" or "night", said beside the day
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
		text, part = rest, strings.ToLower(g[2])
		said = append(said, strings.TrimSpace(g[0]))
	} else if g, rest, ok := cut(reThisPart, text); ok {
		date, haveDate, dateKind = day(now), true, "today"
		text, part = rest, strings.ToLower(g[1])
		said = append(said, strings.TrimSpace(g[0]))
	} else if g, rest, ok := cut(reRelative, text); ok {
		today := day(now)
		wd := int(now.Weekday())
		switch w := strings.Join(strings.Fields(strings.ToLower(g[1])), " "); w {
		case "next week": // the Monday after this week
			n := (1 - wd + 7) % 7
			if n == 0 {
				n = 7
			}
			date, dateKind = today.AddDate(0, 0, n), "fixed"
		case "next month": // the 1st
			date, dateKind = time.Date(today.Year(), today.Month()+1, 1, 0, 0, 0, 0, loc), "fixed"
		default: // this weekend: the Saturday, like the "This weekend" choice on a task (today, if it is one)
			date, dateKind = today.AddDate(0, 0, (6-wd+7)%7), "weekday"
		}
		haveDate = true
		text = rest
		said = append(said, strings.TrimSpace(g[0]))
		if dateKind == "fixed" { // "next week" and "next month" can mean more than one day; "this weekend" is the Saturday
			res.Doubts = append(res.Doubts, fmt.Sprintf("I took “%s” to mean %s.", strings.TrimSpace(g[0]), date.Format("Mon Jan 2")))
		}
	} else if g, rest, ok := cutIf(reWeekday, text, func(_ []string, before string) bool { return !reOrdinalBefore.MatchString(before) }); ok {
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
		text, part = rest, strings.ToLower(g[3])
		said = append(said, strings.TrimSpace(g[0]))
	} else if g, rest, ok := cutIf(reDayMonthShort, text, func(g []string, _ string) bool { return g[1] != "" || g[3] != "" || g[5] != "" }); ok {
		d, _ := strconv.Atoi(g[2])
		date, haveDate = fixedDate(now, monthNumber[strings.ToLower(g[4])], d, g[5], loc)
		text, dateKind = rest, "fixed"
		said = append(said, strings.TrimSpace(g[0]))
	} else if g, rest, ok := cut(reMonthDay, text); ok {
		d, _ := strconv.Atoi(g[2])
		date, haveDate = fixedDate(now, monthNumber[strings.ToLower(g[1])], d, g[3], loc)
		text, dateKind = rest, "fixed"
		said = append(said, strings.TrimSpace(g[0]))
	} else if g, rest, ok := cut(reDayMonth, text); ok {
		d, _ := strconv.Atoi(g[1])
		date, haveDate = fixedDate(now, monthNumber[strings.ToLower(g[2])], d, g[3], loc)
		text, dateKind = rest, "fixed"
		said = append(said, strings.TrimSpace(g[0]))
	} else if g, rest, ok := cut(reOrdinalDay, text); ok {
		d, _ := strconv.Atoi(g[1])
		if date, haveDate = nextDayOfMonth(now, d, loc); haveDate {
			text, dateKind = rest, "fixed"
			said = append(said, strings.TrimSpace(g[0]))
		}
	} else if g, rest, ok := cutIf(reNumeric, text, func(g []string, _ string) bool { return g[1] != "" || len(g[4]) == 4 }); ok {
		m, _ := strconv.Atoi(g[2])
		d, _ := strconv.Atoi(g[3])
		if m >= 1 && m <= 12 {
			year := g[4]
			if len(year) == 2 {
				year = "20" + year
			}
			date, haveDate = fixedDate(now, time.Month(m), d, year, loc)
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

	// "tomorrow morning at 8" is 8 AM; "saturday night at 9" is 9 PM.
	if haveTime && part != "" && ampm == 0 && hour != 12 {
		ampm = 'p'
		if part == "morning" {
			ampm = 'a'
		}
	}
	// No time said: a part of the day has a usual one, and so does "remind me" (the morning).
	defaulted := ""
	if !haveTime && haveDate && (part != "" || reRemindMe.MatchString(text)) {
		if c, ok := partOfDay[part]; ok {
			hour, minute, ampm, haveTime = c[0], c[1], 'x', true
			timeWords = clockLabel(hour, minute)
			defaulted = fmt.Sprintf("No time was given for “%s”; I used %s.", part, timeWords)
		} else {
			hour, minute, ampm, haveTime = 9, 0, 'x', true
			timeWords = clockLabel(hour, minute)
			defaulted = fmt.Sprintf("No time was given; I used %s.", timeWords)
		}
	}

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
	if defaulted != "" {
		res.Doubts = append(res.Doubts, defaulted)
	}
	return finish(res, text)
}

func looksDated(name string) bool {
	return reWeekday.MatchString(name) || reRelative.MatchString(name) || reThisPart.MatchString(name) || reDayWord.MatchString(name) || reMonthDay.MatchString(name) || reTime12.MatchString(name) || reDelta.MatchString(name)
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
	setDays := func(words, list string, every int, rest string) ([]string, string) {
		seen := map[int]bool{}
		var days []int
		for _, m := range reDayName.FindAllString(list, -1) {
			for name, wd := range weekdayNumber {
				if strings.HasPrefix(name, strings.ToLower(m)) && !seen[int(wd)] {
					seen[int(wd)] = true
					days = append(days, int(wd))
				}
			}
		}
		sort.Ints(days)
		return set(words, "weekly", every, days, rest)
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
		every := 1
		if g[1] != "" { // "every other tuesday"
			every = 2
		}
		return setDays(g[0], g[2], every, rest)
	}
	if g, rest, ok := cut(reDayList, text); ok {
		res.Doubts = append(res.Doubts, fmt.Sprintf("I took “%s” to mean every week on those days.", strings.TrimSpace(g[1])))
		return setDays(g[0], g[1], 1, rest)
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

// fixedDate is the month and day, in the year said ("december 3 2027") or else the next time it comes round.
func fixedDate(now time.Time, m time.Month, d int, year string, loc *time.Location) (time.Time, bool) {
	if year == "" {
		return pickYear(now, m, d, loc)
	}
	y, _ := strconv.Atoi(year)
	if m < 1 || d < 1 || d > 31 {
		return time.Time{}, false
	}
	t := time.Date(y, m, d, 0, 0, 0, 0, loc)
	if t.Month() != m { // 31 February
		return time.Time{}, false
	}
	return t, true
}

// nextDayOfMonth is the next time the day of the month comes round: this month's if it is not past, else the next
// month that has such a day.
func nextDayOfMonth(now time.Time, d int, loc *time.Location) (time.Time, bool) {
	if d < 1 || d > 31 {
		return time.Time{}, false
	}
	for i := 0; i < 13; i++ {
		first := time.Date(now.Year(), now.Month()+time.Month(i), 1, 0, 0, 0, 0, loc)
		t := time.Date(first.Year(), first.Month(), d, 0, 0, 0, 0, loc)
		if t.Month() == first.Month() && !t.Before(day(now)) {
			return t, true
		}
	}
	return time.Time{}, false
}
