package voice

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

// Speech has no commas: "milk, eggs and bread" arrives as "milk eggs and bread". So in an "add ... to ..."
// command the word "and" separates items, runs of unseparated words are split into names the person (or
// ordinary shopping) uses, and anything it still cannot tell is kept whole and reported as unsure, never
// silently guessed.

var (
	spokenComma = regexp.MustCompile(`(?i)\s+comma\s+`)
	hardSep     = regexp.MustCompile(`\s*[,;]\s*|\s+and\s+`) // in a command
	protectMark = "\x01"
)

// Pairs where "and" is part of the name, not a separator.
var commonPairs = []string{
	"salt and pepper", "mac and cheese", "macaroni and cheese", "peanut butter and jelly", "bread and butter", "fish and chips", "oil and vinegar", "surf and turf", "rice and beans", "chips and salsa", "cream and sugar", "sweet and sour", "half and half", "pots and pans", "arts and crafts", "lost and found", "nuts and bolts"}

// ItemsSpoken turns the words before the destination into items. `command` says the sentence is an "add X to Y"
// style request, where "and" separates items; otherwise (a plain sentence like "call mom and dad") it only
// splits on commas or two "and"s. `known` are names the person already uses (tasks, subtasks).
func ItemsSpoken(s string, command bool, known []string) (items []string, unsure string) {
	text := spaces.ReplaceAllString(strings.TrimSpace(s), " ")
	if text == "" {
		return nil, ""
	}
	text = spokenComma.ReplaceAllString(text, ", ")

	// Names containing "and" stay whole.
	protected := map[string]string{}
	for _, pair := range append(append([]string{}, commonPairs...), knownWithAnd(known)...) {
		re := regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(pair) + `\b`)
		text = re.ReplaceAllStringFunc(text, func(m string) string {
			key := protectMark + fmt.Sprint(len(protected)) + protectMark
			protected[key] = m
			return key
		})
	}
	restore := func(x string) string {
		for k, v := range protected {
			x = strings.ReplaceAll(x, k, v)
		}
		return x
	}

	separators := strings.Count(text, ",") + strings.Count(text, ";")
	ands := len(andWord.FindAllString(text, -1))
	if !command && separators == 0 && ands < 2 {
		return []string{restore(text)}, ""
	}
	if command && separators == 0 && ands == 0 && len(strings.Fields(text)) == 1 {
		return []string{restore(text)}, ""
	}

	var parts []string
	for _, p := range hardSep.Split(text, -1) {
		p = strings.Trim(strings.TrimSpace(p), ".,;")
		p = strings.TrimSpace(leadingJoiner.ReplaceAllString(p, ""))
		if p != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) == 0 {
		return []string{restore(text)}, ""
	}
	for _, p := range parts {
		if len(strings.Fields(p)) > maxWordsPerItem {
			return []string{restore(text)}, "I wasn't sure whether this was one task or several, so I kept it as one."
		}
	}

	// Within each piece: run-together names ("paper towel toilet paper") are split if it is entirely made of
	// names; otherwise a long unfamiliar run is kept whole, and flagged.
	names := vocabulary(known)
	var out []string
	var unsureBits []string
	for _, p := range parts {
		p = restore(p)
		seg := segment(p, names)
		switch {
		case len(seg) >= 2:
			out = append(out, seg...)
		case len(strings.Fields(p)) >= 4:
			out = append(out, p)
			unsureBits = append(unsureBits, "“"+p+"”")
		default:
			out = append(out, p)
		}
	}
	if len(unsureBits) > 0 {
		unsure = "I wasn't sure whether " + strings.Join(unsureBits, " and ") + " is one item or several, so I kept it as one."
	}
	if len(out) > maxItems {
		out = out[:maxItems]
		unsure = strings.TrimSpace(unsure + fmt.Sprintf(" There were more than %d items, so I only added the first %d.", maxItems, maxItems))
	}
	return out, unsure
}

func knownWithAnd(known []string) []string {
	var out []string
	for _, k := range known {
		if andWord.MatchString(" "+k+" ") && len(strings.Fields(k)) <= 6 {
			out = append(out, k)
		}
	}
	return out
}

// segment splits a run of words into names, if the whole run is made of names; otherwise it returns nil.
func segment(phrase string, names [][]string) []string {
	words := strings.Fields(phrase)
	if len(words) < 2 {
		return nil
	}
	nw := make([]string, len(words))
	for i, w := range words {
		nw[i] = normWord(w)
	}
	best := make([]int, len(words)+1)
	from := make([]int, len(words)+1)
	for i := 1; i <= len(words); i++ {
		best[i] = -1
		for _, n := range names {
			j := i - len(n)
			if j < 0 || (j != 0 && best[j] < 0) {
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
	if best[len(words)] < 2 {
		return nil
	}
	var out []string
	for i := len(words); i > 0; i = from[i] {
		out = append([]string{strings.Join(words[from[i]:i], " ")}, out...)
	}
	return out
}

func normWord(w string) string {
	return stem(strings.ToLower(strings.TrimFunc(w, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })))
}

// vocabulary: the person's own task names plus ordinary shopping and household items.
func vocabulary(known []string) [][]string {
	var out [][]string
	seen := map[string]bool{}
	add := func(name string) {
		var ws []string
		for _, w := range strings.Fields(name) {
			if n := normWord(w); n != "" {
				ws = append(ws, n)
			}
		}
		if len(ws) == 0 {
			return
		}
		if key := strings.Join(ws, " "); !seen[key] {
			seen[key] = true
			out = append(out, ws)
		}
	}
	for _, k := range known {
		add(k)
	}
	for _, c := range commonItems {
		add(c)
	}
	return out
}

// commonItems are ordinary groceries and household things, so a first-time "paper towel toilet paper" can be
// split. Plurals are folded when matching. This is only used to split a run of words entirely made of names.
var commonItems = strings.Split(`milk,eggs,egg,bread,butter,cheese,yogurt,cream cheese,sour cream,cottage cheese,heavy cream,half and half,orange juice,apple juice,juice,coffee,tea,sugar,flour,salt,pepper,rice,pasta,spaghetti,noodles,cereal,oatmeal,granola,banana,apple,orange,grape,strawberry,blueberry,raspberry,lemon,lime,avocado,tomato,potato,sweet potato,onion,garlic,carrot,celery,lettuce,spinach,kale,broccoli,cauliflower,cucumber,pepper,mushroom,zucchini,corn,peas,green beans,beans,chicken,chicken breast,chicken thigh,beef,ground beef,steak,pork,pork chop,bacon,sausage,ham,turkey,fish,salmon,tuna,shrimp,hot dog,hamburger,paper towel,toilet paper,tissue,napkin,paper plate,paper cup,plastic cup,plastic fork,trash bag,garbage bag,plastic bag,ziploc bag,sandwich bag,aluminum foil,plastic wrap,wax paper,parchment paper,dish soap,laundry detergent,fabric softener,dryer sheet,dishwasher pod,dishwasher detergent,hand soap,body wash,shampoo,conditioner,toothpaste,toothbrush,mouthwash,floss,deodorant,razor,shaving cream,sponge,sponges,bleach,cleaner,glass cleaner,disinfecting wipe,batteries,light bulb,candle,matches,band aid,pain reliever,vitamin,cat food,dog food,cat litter,dog treat,olive oil,vegetable oil,cooking spray,vinegar,peanut butter,jelly,jam,honey,maple syrup,ketchup,mustard,mayonnaise,mayo,soy sauce,hot sauce,bbq sauce,salad dressing,ranch,pasta sauce,tomato sauce,salsa,tortilla,tortilla chip,chip,cracker,cookie,ice cream,frozen pizza,frozen vegetable,frozen fruit,popcorn,pretzel,nut,almond,walnut,chocolate,candy,gum,water,sparkling water,soda,beer,wine,bagel,muffin,roll,bun,tortillas,pita,baking soda,baking powder,vanilla,cinnamon,yeast,broth,stock,soup,canned tomato,black beans`, ",")
