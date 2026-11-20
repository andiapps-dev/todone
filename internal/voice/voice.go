// Package voice understands a sentence somebody said (or typed): "Add milk, eggs and bread to
// shoprite groceries". It works out the items and where they go: a list, or a task inside a list
// (so the items become its subtasks). It is pure: the caller supplies the person's lists and tasks.
package voice

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

// ---- items ----

const (
	maxItems        = 20
	maxWordsPerItem = 6
)

var (
	spaces        = regexp.MustCompile(`\s+`)
	itemSeparator = regexp.MustCompile(`(?i)\s*[,;]\s*|\s+and\s+`)
	andWord       = regexp.MustCompile(`(?i)\s+and\s+`)
	leadingJoiner = regexp.MustCompile(`(?i)^(and|then|also)\s+`)
)

// Items turns the words before the destination into one or more tasks: "milk, eggs and bread" is
// three, "salt and pepper" is one. Speech recognizers do not say where one item ends, so it only
// splits when the words look like a list (a comma, or at least two "and"s) and never when a piece is
// long enough to be a sentence.
func Items(s string) []string {
	items, _ := ItemsChecked(s)
	return items
}

// ItemsChecked is Items, plus whether it was unsure: it looked like a list but the pieces were too long
// to trust (kept as one task), or there were more items than it will add at once (the rest are left off).
func ItemsChecked(s string) (items []string, unsure string) {
	text := spaces.ReplaceAllString(strings.TrimSpace(s), " ")
	if text == "" {
		return nil, ""
	}
	separators := strings.Count(text, ",") + strings.Count(text, ";")
	if separators == 0 && len(andWord.FindAllString(text, -1)) < 2 {
		return []string{text}, ""
	}
	var parts []string
	for _, p := range itemSeparator.Split(text, -1) {
		p = strings.Trim(strings.TrimSpace(p), ".,;")
		p = strings.TrimSpace(leadingJoiner.ReplaceAllString(p, ""))
		if p != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) < 2 {
		return []string{text}, ""
	}
	for _, p := range parts {
		if len(strings.Fields(p)) > maxWordsPerItem {
			return []string{text}, "I wasn't sure whether this was one task or several, so I kept it as one."
		}
	}
	if len(parts) > maxItems {
		return parts[:maxItems], fmt.Sprintf("There were more than %d items, so I only added the first %d.", maxItems, maxItems)
	}
	return parts, ""
}

// ---- where it goes ----

// List is somewhere items can be added (a list the person owns or may edit).
type List struct{ ID, Name string }

// Task is an open top-level task, which items can be added under as subtasks.
type Task struct{ ID, ListID, Title string }

// Target is where items go: a list, or a task within it.
type Target struct {
	ListID string
	TaskID string // empty = the top of the list itself
}

// Plan is what a sentence means.
type Plan struct {
	Items  []string
	Target *Target // nil = no destination found: use the default list
	// Unfound is set when the person clearly named a destination ("add ... to X") that matches nothing
	// (or matches more than one thing): the caller must not guess, and should put the items somewhere
	// safe for review.
	Unfound   string
	Ambiguous bool   // Unfound because more than one list or task fit, not because none did
	Dest      string // the words that named the destination, as said
	// Fuzzy: the destination was matched by closeness (a speech recognizer's slip), not exactly. It is
	// probably right, but the caller should have the person check.
	Fuzzy bool
	// Unsure: something other than the destination was a guess (see ItemsChecked).
	Unsure string
}

var (
	leadingVerb   = regexp.MustCompile(`(?i)^(please\s+)?(add|put)(\s+|$)`)
	destSep       = regexp.MustCompile(`(?i)\s+(to|into|in|on)\s+`)
	startsWithSep = regexp.MustCompile(`(?i)^(to|into|in|on)\s+`)
)

// Route works out the items and the destination of a sentence, given the person's lists and tasks.
// The destination is whatever follows a "to/into/in/on" that names a real list or task (the
// longest reading that does). Without a leading "add"/"put", an unmatched "to ..." is just part of the words ("go to the
// store"); with one, it is taken as a destination that could not be found.
func Route(sentence string, lists []List, tasks []Task) Plan {
	text := spaces.ReplaceAllString(strings.TrimSpace(sentence), " ")
	text = strings.TrimRight(text, ".!?")
	explicit := false
	if loc := leadingVerb.FindStringIndex(text); loc != nil {
		explicit = true
		text = strings.TrimSpace(text[loc[1]:])
	}
	if text == "" || startsWithSep.MatchString(text) {
		return Plan{} // "add to groceries": nothing to add
	}

	ms := destSep.FindAllStringIndex(text, -1)
	// Longest destination first (from the left-most separator): "to the shoprite list in groceries"
	// is the Shoprite task in Groceries, not "groceries". An item that contains "to" ("call mom to say
	// hi to groceries") fails on the longer reading and falls through to the shorter one.
	for i := 0; i < len(ms); i++ {
		before, after := strings.TrimSpace(text[:ms[i][0]]), strings.TrimSpace(text[ms[i][1]:])
		if before == "" || after == "" {
			continue
		}
		if m := ResolveMatch(after, lists, tasks); m.OK {
			items, unsure := ItemsChecked(before)
			return Plan{Items: items, Target: &m.Target, Dest: after, Fuzzy: m.Fuzzy, Unsure: unsure}
		}
	}
	if explicit && len(ms) > 0 {
		last := ms[len(ms)-1]
		before, after := strings.TrimSpace(text[:last[0]]), strings.TrimSpace(text[last[1]:])
		if before != "" && after != "" {
			items, unsure := ItemsChecked(before)
			m := ResolveMatch(after, lists, tasks)
			return Plan{Items: items, Unfound: after, Dest: after, Ambiguous: m.Ambiguous, Unsure: unsure}
		}
	}
	items, unsure := ItemsChecked(text)
	return Plan{Items: items, Unsure: unsure}
}

// Match is the result of looking for what a spoken destination means.
type Match struct {
	Target    Target
	OK        bool
	Fuzzy     bool // found, but only by closeness
	Ambiguous bool // not found because more than one thing fits
}

// Resolve is ResolveMatch without the detail.
func Resolve(phrase string, lists []List, tasks []Task) (Target, bool) {
	m := ResolveMatch(phrase, lists, tasks)
	return m.Target, m.OK
}

// ResolveMatch finds what a spoken destination means: a list ("groceries"), or a task inside a list in
// either word order ("shoprite groceries", "groceries shoprite"), or a task that exists in exactly one
// place ("shoprite"). Matching ignores case, punctuation, "the/my/list/task", and plural endings. An exact
// match always beats a close one; two equally good matches are ambiguous and never guessed between.
func ResolveMatch(phrase string, lists []List, tasks []Task) Match {
	words := tokens(phrase)
	if len(words) == 0 {
		return Match{}
	}
	listTokens := make([][]string, len(lists))
	for i, l := range lists {
		listTokens[i] = tokens(l.Name)
	}

	type hit struct {
		t     Target
		fuzzy bool
	}
	pick := func(hits []hit) (Match, bool) { // decided: a unique best match, or ambiguity
		var exact, close []hit
		for _, h := range hits {
			if h.fuzzy {
				close = append(close, h)
			} else {
				exact = append(exact, h)
			}
		}
		best, fuzzy := exact, false
		if len(best) == 0 {
			best, fuzzy = close, true
		}
		switch len(best) {
		case 0:
			return Match{}, false
		case 1:
			return Match{Target: best[0].t, OK: true, Fuzzy: fuzzy}, true
		}
		return Match{Ambiguous: true}, true
	}

	// 1. The whole phrase is a list.
	var hits []hit
	for i, l := range lists {
		if ok, fuzzy := same(words, listTokens[i]); ok {
			hits = append(hits, hit{Target{ListID: l.ID}, fuzzy})
		}
	}
	if m, decided := pick(hits); decided {
		return m
	}

	// 2. A task within a list: the phrase is "<task> <list>" or "<list> <task>".
	hits = nil
	seen := map[string]bool{}
	for cut := 1; cut < len(words); cut++ {
		left, right := words[:cut], words[cut:]
		for i, l := range lists {
			for _, t := range tasks {
				if t.ListID != l.ID || seen[t.ID] {
					continue
				}
				tt := tokens(t.Title)
				lok1, lf1 := same(right, listTokens[i])
				tok1, tf1 := same(left, tt)
				lok2, lf2 := same(left, listTokens[i])
				tok2, tf2 := same(right, tt)
				switch {
				case lok1 && tok1:
					seen[t.ID] = true
					hits = append(hits, hit{Target{ListID: l.ID, TaskID: t.ID}, lf1 || tf1})
				case lok2 && tok2:
					seen[t.ID] = true
					hits = append(hits, hit{Target{ListID: l.ID, TaskID: t.ID}, lf2 || tf2})
				}
			}
		}
	}
	if m, decided := pick(hits); decided {
		return m
	}

	// 3. Just a task name, if only one task anywhere has it.
	hits = nil
	for _, t := range tasks {
		if ok, fuzzy := same(words, tokens(t.Title)); ok {
			hits = append(hits, hit{Target{ListID: t.ListID, TaskID: t.ID}, fuzzy})
		}
	}
	if m, decided := pick(hits); decided {
		return m
	}

	// 4. Nothing matched word for word. A speech recognizer often gets a name only roughly right
	//    ("shope" for "ShopRite"), so compare the whole phrase letter by letter against every list,
	//    task, and "task list"/"list task" together. Only a single clear best candidate within a few
	//    letters counts, and it is always reported as a guess for the person to check.
	return looseMatch(words, lists, listTokens, tasks)
}

func looseMatch(words []string, lists []List, listTokens [][]string, tasks []Task) Match {
	phrase := joined(words)
	if len([]rune(phrase)) < 5 {
		return Match{}
	}
	type cand struct {
		key string
		t   Target
	}
	var cands []cand
	for i, l := range lists {
		cands = append(cands, cand{joined(listTokens[i]), Target{ListID: l.ID}})
	}
	byList := map[string]int{}
	for i, l := range lists {
		byList[l.ID] = i
	}
	for _, t := range tasks {
		tt := tokens(t.Title)
		tg := Target{ListID: t.ListID, TaskID: t.ID}
		cands = append(cands, cand{joined(tt), tg})
		if i, ok := byList[t.ListID]; ok {
			cands = append(cands, cand{joined(tt) + joined(listTokens[i]), tg}, cand{joined(listTokens[i]) + joined(tt), tg})
		}
	}
	best, second := 1<<30, 1<<30
	var bestT Target
	var bestLimit int
	for _, c := range cands {
		if c.key == "" {
			continue
		}
		d := lev(phrase, c.key)
		if d < best {
			if bestT != c.t { // a second-best is a different target, not the same one reached another way
				second = best
			}
			best, bestT = d, c.t
			bestLimit = max(1, min(3, len([]rune(c.key))/4))
		} else if d < second && c.t != bestT {
			second = d
		}
	}
	if best <= bestLimit && best < second {
		return Match{Target: bestT, OK: true, Fuzzy: true}
	}
	return Match{}
}

// SplitKnown splits one item into several when it is made entirely of names the person has used before:
// "paper towel toilet paper" is two items if "paper towel" and "toilet paper" are already tasks. This is for
// when a speech recognizer leaves out the commas. Anything not entirely made of known names is left alone.
func SplitKnown(items []string, known []string) []string {
	if len(items) != 1 {
		return items
	}
	words := strings.Fields(items[0])
	if len(words) < 2 {
		return items
	}
	norm := func(w string) string {
		return stem(strings.ToLower(strings.TrimFunc(w, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })))
	}
	nw := make([]string, len(words))
	for i, w := range words {
		nw[i] = norm(w)
	}
	var names [][]string
	seen := map[string]bool{}
	for _, k := range known {
		var ws []string
		for _, w := range strings.Fields(k) {
			if n := norm(w); n != "" {
				ws = append(ws, n)
			}
		}
		if len(ws) == 0 || len(ws) >= len(words) { // a name as long as the whole thing cannot be one of several
			continue
		}
		if key := strings.Join(ws, " "); !seen[key] {
			seen[key] = true
			names = append(names, ws)
		}
	}
	// best[i] = fewest known names covering the first i words (-1 = cannot be covered)
	best := make([]int, len(words)+1)
	from := make([]int, len(words)+1)
	for i := 1; i <= len(words); i++ {
		best[i] = -1
		for _, n := range names {
			j := i - len(n)
			if j < 0 || best[j] < 0 && j != 0 {
				continue
			}
			ok := true
			for k := range n {
				if nw[j+k] != n[k] {
					ok = false
					break
				}
			}
			if ok && (best[i] < 0 || best[j]+1 < best[i]) {
				best[i], from[i] = best[j]+1, j
			}
		}
	}
	best[0] = 0
	if best[len(words)] < 2 {
		return items
	}
	var out []string
	for i := len(words); i > 0; i = from[i] {
		out = append([]string{strings.Join(words[from[i]:i], " ")}, out...)
	}
	return out
}

// Words that carry no meaning when naming a place: "the shoprite task under groceries".
var filler = map[string]bool{
	"the": true, "my": true, "our": true, "a": true, "an": true, "list": true, "lists": true,
	"task": true, "tasks": true, "in": true, "on": true, "under": true, "of": true, "from": true,
}

// tokens: lower-case words with filler and punctuation removed and plurals folded. A name made only of
// filler (a list called "Tasks") keeps its words, so it can still be matched.
func tokens(s string) []string {
	f := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	var out, all []string
	for _, w := range f {
		all = append(all, stem(w))
		if !filler[w] {
			out = append(out, stem(w))
		}
	}
	if len(out) == 0 {
		return all
	}
	return out
}

func stem(w string) string {
	switch {
	case len(w) > 4 && strings.HasSuffix(w, "ies"):
		return w[:len(w)-3] + "y"
	case len(w) > 4 && strings.HasSuffix(w, "oes"):
		return w[:len(w)-2]
	case len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss"):
		return w[:len(w)-1]
	}
	return w
}

// same: equal word for word, or (fuzzy) longer words differing by one letter, a speech recognizer's slip.
func same(a, b []string) (ok, fuzzy bool) {
	if len(a) == 0 || len(b) == 0 {
		return false, false
	}
	if joined(a) == joined(b) { // "shop rite" and "shoprite" are the same word to a person
		return true, false
	}
	if len(a) != len(b) {
		return false, false
	}
	for i := range a {
		switch {
		case a[i] == b[i]:
		case len(a[i]) >= 5 && len(b[i]) >= 5 && withinOne(a[i], b[i]):
			fuzzy = true
		default:
			return false, false
		}
	}
	return true, fuzzy
}

func joined(w []string) string { return strings.Join(w, "") }

// lev is the number of single-letter edits between two strings.
func lev(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(rb)]
}

func withinOne(a, b string) bool {
	ra, rb := []rune(a), []rune(b)
	if d := len(ra) - len(rb); d > 1 || d < -1 {
		return false
	}
	i, j, edits := 0, 0, 0
	for i < len(ra) && j < len(rb) {
		if ra[i] == rb[j] {
			i++
			j++
			continue
		}
		edits++
		if edits > 1 {
			return false
		}
		switch {
		case len(ra) > len(rb):
			i++
		case len(ra) < len(rb):
			j++
		default:
			i++
			j++
		}
	}
	return edits+(len(ra)-i)+(len(rb)-j) <= 1
}
