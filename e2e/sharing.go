package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

// session starts its own Chrome (its own profile and cookies) signed in as the
// owner of token, and waits for the app to be ready.
func session(token string) (context.Context, func()) { return sessionAs(token, "") }

// sessionAs is session with the browser pretending to be another device (a
// user-agent string), set before the page loads.
func sessionAs(token, userAgent string) (context.Context, func()) {
	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath("/usr/bin/google-chrome"), chromedp.Flag("no-sandbox", true), chromedp.Flag("headless", true),
		chromedp.WindowSize(420, 900))
	actx, c1 := chromedp.NewExecAllocator(context.Background(), opts...)
	ctx, c2 := chromedp.NewContext(actx)
	ctx, c3 := context.WithTimeout(ctx, 180*time.Second)
	if userAgent != "" {
		must(chromedp.Run(ctx, emulation.SetUserAgentOverride(userAgent)), "pretend to be another device")
	}
	must(chromedp.Run(ctx, network.Enable(),
		chromedp.ActionFunc(func(c context.Context) error {
			return network.SetCookie("todone_session", token).WithURL(base).WithHTTPOnly(true).Do(c)
		}),
		chromedp.Navigate(base+"/"), chromedp.WaitVisible(`form.composer input`, chromedp.ByQuery)), "open a signed-in session")
	// The app asks "are you sure?" before destructive actions; a script says yes.
	eval(ctx, `window.confirm = () => true`, nil)
	return ctx, func() { c3(); c2(); c1() }
}

// waitDetails waits for a task's details: the due date, repeat and reminders are always on view there.
func waitDetails(ctx context.Context) {
	must(chromedp.Run(ctx, chromedp.WaitVisible(`.rem-section`, chromedp.ByQuery)), "the due date and reminders section")
}

// openRemind opens the reminder popup from a task's details (its short list of times), unless it is already up.
func openRemind(ctx context.Context) {
	waitDetails(ctx)
	eval(ctx, `(() => { if (!document.querySelector('.rem-popup')) document.querySelector('.add-reminder').click() })()`, nil)
	must(chromedp.Run(ctx, chromedp.WaitVisible(`.rem-popup`, chromedp.ByQuery)), "the reminder popup")
}

// whenItem is one line of the popup's list, as a JavaScript expression.
func whenItem(text string) string {
	return fmt.Sprintf(`[...document.querySelectorAll('.rem-popup .when-item')].find(b => b.innerText.startsWith(%q))`, text)
}

// openCustom goes on to the popup's calendar, time and repeat options.
func openCustom(ctx context.Context) {
	openRemind(ctx)
	eval(ctx, `(() => { if (!document.querySelector('.rem-picker')) document.querySelector('.rem-popup .when-item.more').click() })()`, nil)
	must(chromedp.Run(ctx, chromedp.WaitVisible(`.rem-picker`, chromedp.ByQuery)), "the reminder picker")
}

// unfold opens the picker's folded row ("repeat"), the way a person taps it; one already open is left alone.
func unfold(ctx context.Context, which string) {
	eval(ctx, fmt.Sprintf(`(() => { const b = document.querySelector('.rem-picker [data-fold="%s"]'); if (b && b.getAttribute('aria-expanded') === 'false') b.click(); })()`, which), nil)
}

// pickDue picks a task's due date from its "Pick date…" calendar, turning to the month first.
func pickDue(ctx context.Context, day string) {
	eval(ctx, `(() => { if (!document.querySelector('.sheet.popup .cal')) document.querySelector('.date-chips .pick-date').click() })()`, nil)
	for range 200 {
		var at string // "" when the day is on show, otherwise which way to turn
		eval(ctx, fmt.Sprintf(`(() => { if (document.querySelector('.sheet.popup [data-day="%[1]s"]')) return ''; return '%[1]s' < document.querySelector('.sheet.popup [data-day]').dataset.day ? 'Previous' : 'Next' })()`, day), &at)
		if at == "" {
			break
		}
		click(ctx, fmt.Sprintf(`document.querySelector('.sheet.popup [aria-label="%s month"]')`, at))
	}
	click(ctx, fmt.Sprintf(`document.querySelector('.sheet.popup [data-day="%s"]')`, day))
}

// pickTime presses the hour and minute buttons inside `within`, on whichever clock the browser writes.
func pickTime(ctx context.Context, within string, hour, minute int) {
	// The common times are chips; the hour and minute buttons are behind "Other…".
	eval(ctx, fmt.Sprintf(`(() => { const b = document.querySelector('%s .other-time'); if (b && b.getAttribute('aria-expanded') === 'false') b.click(); })()`, within), nil)
	eval(ctx, fmt.Sprintf(`(() => { const half = [...document.querySelectorAll('%s .ampm .pick')]; if (half.length) half[%d].click(); })()`, within, hour/12), nil)
	var twelve bool
	eval(ctx, fmt.Sprintf(`!!document.querySelector('%s .ampm')`, within), &twelve)
	if twelve {
		hour = (hour+11)%12 + 1
	}
	click(ctx, fmt.Sprintf(`document.querySelector('%s [data-hour="%d"]')`, within, hour))
	eval(ctx, fmt.Sprintf(`(() => { const m = document.querySelector('%s [aria-label="Exact minute"]'); m.value = '%d'; m.dispatchEvent(new Event('input', {bubbles: true})) })()`, within, minute), nil)
}

func click(ctx context.Context, js string) {
	var ok bool
	eval(ctx, `(() => { const el = `+js+`; if (!el) return false; el.click(); return true })()`, &ok)
	if !ok {
		fmt.Printf("FATAL: nothing to click for %s\n", js)
		os.Exit(2)
	}
}

// menuWalk looks through the open list menu, its first page and every page under it, calling see on each item until
// it says it has what it wants. The page it was found on is left showing.
const menuWalk = `async (see) => {
	const turn = async (el) => { el.click(); await new Promise((r) => setTimeout(r, 20)) }
	const walk = async () => {
		const items = [...document.querySelectorAll('.menu [role^=menuitem]')]
		for (const b of items) if (!b.dataset.page && !('back' in b.dataset) && see(b)) return true
		for (const page of items.map((b) => b.dataset.page).filter(Boolean)) {
			await turn(document.querySelector('.menu [data-page="' + page + '"]'))
			if (await walk()) return true
			await turn(document.querySelector('.menu [data-back]'))
		}
		return false
	}
	return walk()
}`

// menuItem opens the list's ⋯ menu and taps the item with this text, turning to whichever page has it.
func menuItem(ctx context.Context, text string) {
	click(ctx, `document.querySelector('button[aria-label="List options"]')`)
	var ok bool
	js := fmt.Sprintf(`(%s)((b) => { if (!b.textContent.trim().includes(%q)) return false; b.click(); return true })`, menuWalk, text)
	await := func(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) }
	must(chromedp.Run(ctx, chromedp.Evaluate(js, &ok, await)), "look through the menu for "+text)
	if !ok {
		fmt.Printf("FATAL: nothing in the list menu says %q\n", text)
		os.Exit(2)
	}
}

// menuText is everything the list menu offers, on all its pages.
func menuText(ctx context.Context) string {
	var out string
	click(ctx, `document.querySelector('button[aria-label="List options"]')`)
	js := fmt.Sprintf(`(async () => { const all = []; await (%s)((b) => { all.push(b.textContent.trim()); return false }); return all.join(' | ') })()`, menuWalk)
	await := func(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) }
	must(chromedp.Run(ctx, chromedp.Evaluate(js, &out, await)), "read the menu")
	click(ctx, `document.querySelector('button[aria-label="List options"]')`) // closes it again
	return out
}

func pageText(ctx context.Context) string {
	var t string
	eval(ctx, `document.body.innerText`, &t)
	return t
}

func setSelect(ctx context.Context, sel, value string) {
	eval(ctx, fmt.Sprintf(`(() => { const s = document.querySelector(%q); s.value = %q; s.dispatchEvent(new Event('change', {bubbles: true})) })()`, sel, value), nil)
}

func goOnline(ctx context.Context, on bool) {
	offline(ctx, !on)
	if on {
		eval(ctx, `window.dispatchEvent(new Event('online'))`, nil)
	}
}

func sharingScenarios() {
	tokenKim := os.Getenv("E2E_TOKEN_KIM")
	if tokenKim == "" {
		fmt.Println("(no E2E_TOKEN_KIM: skipping the sharing scenarios)")
		return
	}
	sam, closeSam := session(token)
	defer closeSam()
	kim, closeKim := session(tokenKim)
	defer closeKim()

	// ------------------------------------------------------------------ sharing
	fmt.Println("sharing between two people")
	typeInto(sam, `input[aria-label="New list name"]`, "Family")
	must(chromedp.Run(sam, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "enter Family")
	typeInto(sam, `input[aria-label="New task"]`, "Milk")
	check(waitJS(sam, `document.querySelectorAll('li.task').length === 1`, 3*time.Second), "Sam made a list with a task")

	menuItem(sam, "Share & people")
	must(chromedp.Run(sam, chromedp.WaitVisible(`input[aria-label="Username to share with"]`, chromedp.ByQuery)), "open the People panel")
	typeInto(sam, `input[aria-label="Username to share with"]`, "nobody-by-that-name")
	check(waitJS(sam, `document.querySelector('.problem')?.textContent.includes('has signed in to ToDone yet')`, 5*time.Second), "sharing with someone who never signed in explains what to do")
	eval(sam, `(() => { const i = document.querySelector('input[aria-label="Username to share with"]'); i.value = ''; i.dispatchEvent(new Event('input', {bubbles: true})) })()`, nil)
	// The people picker: typing the start of a name suggests who it is.
	eval(sam, `(() => { const i = document.querySelector('input[aria-label="Username to share with"]'); i.focus(); i.value = 'ki'; i.dispatchEvent(new Event('input', {bubbles: true})) })()`, nil)
	check(waitJS(sam, `[...document.querySelectorAll('ul.suggest button')].some(b => b.innerText.includes('Kim') && b.innerText.includes('@kim'))`, 5*time.Second), "typing the start of a name suggests the person")
	click(sam, `[...document.querySelectorAll('ul.suggest button')].find(b => b.innerText.includes('@kim'))`)
	check(waitJS(sam, `document.querySelector('input[aria-label="Username to share with"]').value === 'kim' && !document.querySelector('ul.suggest')`, 3*time.Second), "choosing a suggestion fills in the username")
	click(sam, `document.querySelector('.people form.add .btn.primary')`)
	check(waitJS(sam, `document.querySelector('.people')?.innerText.includes('Kim')`, 8*time.Second), "Kim appears in the list of people")
	eval(sam, `(() => { const i = document.querySelector('input[aria-label="Username to share with"]'); i.focus(); i.value = ''; i.dispatchEvent(new Event('input', {bubbles: true})) })()`, nil)
	check(waitJS(sam, `!document.querySelector('ul.suggest')`, 3*time.Second), "someone already on the list is not suggested again")

	check(waitJS(kim, `document.querySelector('ul.lists')?.innerText.includes('Family')`, 20*time.Second), "the list appears on Kim's phone by itself")
	var sharedMark bool
	eval(kim, `!!document.querySelector('ul.lists a.list-card .shared')`, &sharedMark)
	check(sharedMark, "and is marked as a shared list")
	click(kim, `document.querySelector('ul.lists a.list-card')`)
	must(chromedp.Run(kim, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "Kim opens it")
	check(waitJS(kim, `document.querySelectorAll('li.task').length === 1`, 8*time.Second), "Kim sees Sam's task")
	typeInto(kim, `input[aria-label="New task"]`, "Eggs")
	check(waitJS(sam, `[...document.querySelectorAll('li.task')].some(t => t.innerText.includes('Eggs'))`, 20*time.Second), "Kim's task appears for Sam without reloading")

	setSelect(sam, `select[aria-label="Access for Kim"]`, "viewer")
	check(waitJS(kim, `document.body.innerText.includes('viewer')`, 20*time.Second), "making Kim a viewer is shown on her screen")
	check(waitJS(kim, `!document.querySelector('input[aria-label="New task"]')`, 3*time.Second), "and removes her add box")

	click(sam, `document.querySelector('button[aria-label="Remove Kim"]')`)
	click(sam, `document.querySelector('.sheet-close')`) // close the People sheet
	check(waitJS(kim, `document.body.innerText.includes("isn't available")`, 20*time.Second), "removing Kim takes the list away from her")
	check(srvListCount(tokenKim) == 0, "and the server no longer sends it to her")

	// ---------------------------------------------------------------- conflicts
	fmt.Println("a real edit conflict, resolved with Use mine")
	check(waitJS(sam, `!document.querySelector('.sheet')`, 3*time.Second), "the People sheet closes")
	click(sam, `document.querySelector('a.back-btn')`)
	must(chromedp.Run(sam, chromedp.WaitVisible(`input[aria-label="New list name"]`, chromedp.ByQuery)), "Sam back to lists")
	typeInto(sam, `input[aria-label="New list name"]`, "Dinners")
	must(chromedp.Run(sam, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "enter Dinners")
	typeInto(sam, `input[aria-label="New task"]`, "Dinner")
	menuItem(sam, "Share & people")
	must(chromedp.Run(sam, chromedp.WaitVisible(`input[aria-label="Username to share with"]`, chromedp.ByQuery)), "People panel")
	typeInto(sam, `input[aria-label="Username to share with"]`, "kim")
	check(waitJS(sam, `document.querySelector('.people')?.innerText.includes('Kim')`, 8*time.Second), "Kim is invited to Dinners")
	click(sam, `document.querySelector('.sheet-close')`) // done sharing: close the People sheet
	check(waitJS(sam, `!document.querySelector('.sheet')`, 3*time.Second), "the People sheet closes")

	// Kim's page is still on the dead-end screen from earlier; go to her lists first.
	eval(kim, `location.hash = '#/'`, nil)
	check(waitJS(kim, `[...document.querySelectorAll('ul.lists a.list-card')].some(a => a.innerText.includes('Dinners'))`, 20*time.Second), "Kim's lists show Dinners")
	click(kim, `[...document.querySelectorAll('ul.lists a.list-card')].find(a => a.innerText.includes('Dinners'))`)
	check(waitJS(kim, `[...document.querySelectorAll('li.task')].some(t => t.innerText.includes('Dinner'))`, 10*time.Second), "Kim sees the Dinner task")
	check(waitJS(sam, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 10*time.Second) && waitJS(kim, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 10*time.Second), "both are fully synced")

	var listHash string
	eval(sam, `location.hash`, &listHash) // to come back to this list after the review screen
	goOnline(sam, false)
	goOnline(kim, false)
	rename := func(ctx context.Context, to string) {
		openTask(ctx, `document.querySelector('li.task .task-main')`)
		must(chromedp.Run(ctx, chromedp.WaitVisible(`.sheet-title`, chromedp.ByQuery)), "task title box")
		eval(ctx, fmt.Sprintf(`(() => { const i = document.querySelector('.sheet-title'); i.value = %q; i.dispatchEvent(new Event('change', {bubbles: true})) })()`, to), nil)
		click(ctx, `document.querySelector('.sheet-close')`)
		check(waitJS(ctx, `!document.querySelector('.sheet')`, 3*time.Second), "the details sheet closes")
	}
	rename(sam, "Pizza")
	rename(kim, "Tacos")
	check(waitJS(sam, `document.querySelector('li.task .title')?.textContent.trim() === 'Pizza'`, 3*time.Second) &&
		waitJS(kim, `document.querySelector('li.task .title')?.textContent.trim() === 'Tacos'`, 3*time.Second), "each renamed the same task while offline")
	goOnline(sam, true)
	time.Sleep(1500 * time.Millisecond) // let Sam's edit land first
	goOnline(kim, true)

	title := func(ctx context.Context) string {
		var t string
		eval(ctx, `document.querySelector('li.task .title')?.textContent.trim() ?? ''`, &t)
		return t
	}
	converged := false
	for i := 0; i < 80 && !converged; i++ {
		converged = title(sam) == title(kim) && (title(sam) == "Pizza" || title(sam) == "Tacos")
		time.Sleep(250 * time.Millisecond)
	}
	check(converged, "both ended on the same title (%q and %q)", title(sam), title(kim))
	winner := title(sam)

	loserCtx, loserWants, who := sam, "Pizza", "Sam"
	if winner == "Pizza" {
		loserCtx, loserWants, who = kim, "Tacos", "Kim"
	}
	check(waitJS(loserCtx, `!!document.querySelector('a.notice')`, 20*time.Second), "%s, whose edit was replaced, is told", who)
	winnerCtx := kim
	if loserCtx == kim {
		winnerCtx = sam
	}
	var winnerNotice bool
	eval(winnerCtx, `!!document.querySelector('a.notice')`, &winnerNotice)
	check(!winnerNotice, "the person whose edit was kept is not bothered")

	click(loserCtx, `document.querySelector('a.notice')`)
	must(chromedp.Run(loserCtx, chromedp.WaitVisible(`ul.conflicts li`, chromedp.ByQuery)), "open the review screen")
	rv := pageText(loserCtx)
	check(strings.Contains(rv, loserWants) && strings.Contains(rv, winner) && strings.Contains(rv, "Yours") && strings.Contains(rv, "Kept"),
		"the review screen shows both versions in plain words (yours %q, kept %q)", loserWants, winner)
	click(loserCtx, `[...document.querySelectorAll('ul.conflicts .btn')].find(b => b.textContent.trim() === 'Use mine')`)
	check(waitJS(loserCtx, `document.querySelectorAll('ul.conflicts li').length === 0`, 8*time.Second), "the resolved item leaves the review screen")
	eval(loserCtx, fmt.Sprintf(`location.hash = %q`, listHash), nil) // back to the list, to read its title

	both := false
	for i := 0; i < 80 && !both; i++ {
		both = title(sam) == loserWants && title(kim) == loserWants
		time.Sleep(250 * time.Millisecond)
	}
	check(both, "Use mine put %q back on both phones (Sam %q, Kim %q)", loserWants, title(sam), title(kim))
	check(waitJS(loserCtx, `!document.querySelector('a.notice')`, 8*time.Second), "and the review notice is gone")
}

// srvListCount asks the server how many lists a token can see.
func srvListCount(tok string) int {
	saved := token
	token = tok
	defer func() { token = saved }()
	pr := api("/api/sync/pull", map[string]any{"cursors": map[string]int{}})
	ls, _ := pr["lists"].([]any)
	return len(ls)
}
