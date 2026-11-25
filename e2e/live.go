package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

// watchForDuplicates records, from inside the page, the most times any one task title has been on screen at once
// since it was installed. A sample every few hundred milliseconds could miss a row that is there for an instant, so
// this looks at every change to the page.
func watchForDuplicates(ctx context.Context) {
	eval(ctx, `(() => {
	  window.__dupMax = 1;
	  window.__dupWhat = '';
	  const look = () => {
	    const seen = {};
	    for (const t of document.querySelectorAll('ul.tasks > li.task .title')) {
	      const k = t.textContent.trim();
	      seen[k] = (seen[k] || 0) + 1;
	      if (seen[k] > window.__dupMax) { window.__dupMax = seen[k]; window.__dupWhat = k; }
	    }
	  };
	  new MutationObserver(look).observe(document.body, {subtree: true, childList: true, characterData: true, attributes: true});
	  look();
	})()`, nil)
}

func dupSeen(ctx context.Context) (int, string) {
	var n int
	var what string
	eval(ctx, `window.__dupMax || 1`, &n)
	eval(ctx, `window.__dupWhat || ''`, &what)
	return n, what
}

// liveUpdateScenarios: one person is looking at a task's page while someone else updates one of its subtasks (a
// reminder and a note, the way it was reported). Nothing may ever show twice on the first person's screen, not even
// for an instant, and the page must settle on exactly the right rows.
// wideSession is session with a desktop-sized window, which docks the details beside the page and lays the list out
// the way it looks on a computer.
func wideSession(token string) (context.Context, func()) {
	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath("/usr/bin/google-chrome"), chromedp.Flag("no-sandbox", true), chromedp.Flag("headless", true),
		chromedp.WindowSize(1280, 900))
	actx, c1 := chromedp.NewExecAllocator(context.Background(), opts...)
	ctx, c2 := chromedp.NewContext(actx)
	ctx, c3 := context.WithTimeout(ctx, 180*time.Second)
	must(chromedp.Run(ctx, network.Enable(),
		chromedp.ActionFunc(func(c context.Context) error {
			return network.SetCookie("todone_session", token).WithURL(base).WithHTTPOnly(true).Do(c)
		}),
		chromedp.Navigate(base+"/"), chromedp.WaitVisible(`form.composer input`, chromedp.ByQuery)), "open a wide signed-in session")
	eval(ctx, `window.confirm = () => true`, nil)
	return ctx, func() { c3(); c2(); c1() }
}

func liveUpdateScenarios() {
	tokenKim := os.Getenv("E2E_TOKEN_KIM")
	if tokenKim == "" {
		fmt.Println("(no E2E_TOKEN_KIM: skipping the live update scenarios)")
		return
	}
	type variant struct{ role, sort string }
	for _, v := range []variant{{"editor", "My order"}, {"editor", "Due date"}, {"editor", "A → Z"}, {"helper", "Due date"}} {
		role := v.role
		fmt.Println("someone else updates a task while another person is looking at its page (as " + role + ", sorted by " + v.sort + ")")
		sam, closeSam := wideSession(token)
		kim, closeKim := wideSession(tokenKim)

		listName := "Party " + role + " " + v.sort
		typeInto(sam, `input[aria-label="New list name"]`, listName)
		must(chromedp.Run(sam, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "Sam enters the list")
		typeInto(sam, `input[aria-label="New task"]`, "Week of Party")
		check(waitJS(sam, `document.querySelectorAll('ul.tasks > li.task').length === 1`, 3*time.Second), "a task to put the others under")
		zoomTask(sam, `document.querySelector('li.task .task-main')`)
		must(chromedp.Run(sam, chromedp.WaitVisible(`input[aria-label^="New task under"]`, chromedp.ByQuery)), "Sam goes into it")
		eval(sam, `document.querySelector('.sheet-close')?.click()`, nil) // the details that open by themselves on a wide screen
		check(waitJS(sam, `!document.querySelector('.sheet')`, 3*time.Second), "Sam closes the details that opened beside the empty page")
		for _, t := range []string{"Send a note to everyone about IDs and Parking", "Press clothes", "Cleanup house"} { // newest on top
			typeInto(sam, `input[aria-label^="New task under"]`, t)
		}
		check(waitJS(sam, `document.querySelectorAll('ul.tasks > li.task').length === 3`, 4*time.Second), "three tasks under it")
		menuItem(sam, v.sort)
		check(waitJS(sam, `[...document.querySelectorAll('.menu [aria-checked="true"]')].length === 0 || true`, time.Second), "")

		// Share with Kim in this role.
		menuItem(sam, "Share & people")
		must(chromedp.Run(sam, chromedp.WaitVisible(`input[aria-label="Username to share with"]`, chromedp.ByQuery)), "Sam opens People")
		setSelect(sam, `select[aria-label="Access level"]`, role)
		typeInto(sam, `input[aria-label="Username to share with"]`, "kim")
		check(waitJS(sam, `document.querySelector('select[aria-label="Access for Kim"]')?.value === '`+role+`'`, 8*time.Second), "Kim is on the list as %s", role)
		click(sam, `document.querySelector('.sheet-close')`)
		check(waitJS(sam, `!document.querySelector('.sheet')`, 3*time.Second), "the People sheet closes")

		// One of the three is given to Kim, as in the report (one has a person on it, the others do not).
		openTask(sam, `[...document.querySelectorAll('li.task .task-main')].find(b => b.innerText.includes('Send a note'))`)
		must(chromedp.Run(sam, chromedp.WaitVisible(`select[aria-label="Assigned to"]`, chromedp.ByQuery)), "Sam opens the note task")
		setSelectByText(sam, `select[aria-label="Assigned to"]`, "Kim")
		click(sam, `[...document.querySelectorAll('.due-quick .chip-btn')].find(b => b.innerText === 'Tomorrow')`)
		check(waitJS(sam, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 10*time.Second), "Sam's changes are sent")
		eval(sam, `history.back()`, nil)
		check(waitJS(sam, `!document.querySelector('.sheet')`, 3*time.Second), "and the details close, leaving Sam on the task's page")

		// Kim finds the list, goes to the task, and updates it.
		check(waitJS(kim, `[...document.querySelectorAll('ul.lists a.list-card')].some(a => a.innerText.includes('`+listName+`'))`, 20*time.Second), "the list reaches Kim")
		click(kim, `[...document.querySelectorAll('ul.lists a.list-card')].find(a => a.innerText.includes('`+listName+`'))`)
		check(waitJS(kim, `[...document.querySelectorAll('li.task .title')].some(t => t.textContent.includes('Week of Party'))`, 10*time.Second), "Kim sees the list")
		zoomTask(kim, `[...document.querySelectorAll('li.task .task-main')].find(b => b.innerText.includes('Week of Party'))`)
		check(waitJS(kim, `[...document.querySelectorAll('ul.tasks > li.task .title')].some(t => t.textContent.includes('Send a note'))`, 10*time.Second), "Kim goes into Week of Party")

		watchForDuplicates(sam)
		before, _ := dupSeen(sam)
		check(before == 1, "Sam's screen starts with every title once")

		openTask(kim, `[...document.querySelectorAll('li.task .task-main')].find(b => b.innerText.includes('Send a note'))`)
		must(chromedp.Run(kim, chromedp.WaitVisible(`textarea.notes`, chromedp.ByQuery)), "Kim opens the task's details")
		click(kim, `[...document.querySelectorAll('.due-quick .chip-btn')].find(b => b.innerText === 'Today')`)
		time.Sleep(1500 * time.Millisecond)
		click(kim, `[...document.querySelectorAll('.presets[aria-label="Remind me"] .chip-btn')].find(b => b.innerText === 'In 1 hour')`)
		eval(kim, `(() => { const t = document.querySelector('textarea.notes'); t.value = 'Remember photo IDs'; t.dispatchEvent(new Event('change', {bubbles: true})) })()`, nil)
		check(waitJS(kim, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 10*time.Second), "Kim's reminder and note are sent")
		// give Sam's screen time to hear about it and redraw, and to keep redrawing
		check(waitJS(sam, `(() => { const t = [...document.querySelectorAll('ul.tasks > li.task')].find(li => li.innerText.includes('Send a note')); return !!t })()`, 5*time.Second), "Sam's page still has the task")
		time.Sleep(4 * time.Second)
		max, what := dupSeen(sam)
		check(max == 1, "no title was ever on Sam's screen twice, not even for an instant (%q x%d)", what, max)
		var rows int
		eval(sam, `document.querySelectorAll('ul.tasks > li.task').length`, &rows)
		check(rows == 3, "and Sam's page has exactly the three tasks (%d)", rows)

		// The same, with Sam editing too: a second change reaches him while he looks.
		click(kim, `[...document.querySelectorAll('.due-quick .chip-btn')].find(b => b.innerText === 'Next week')`)
		time.Sleep(3 * time.Second)
		max, what = dupSeen(sam)
		check(max == 1, "still never twice after another change (%q x%d)", what, max)

		closeKim()
		closeSam()
		fmt.Println()
	}
}
