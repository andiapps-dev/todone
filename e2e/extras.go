package main

import (
	"fmt"
	"os"
	"time"

	"github.com/chromedp/chromedp"
)

// On a computer-sized window: one details panel however many tasks are clicked (reported: they stacked), a task kept
// as a shortcut, what a finished list offers, and a copy of a list.
func extrasScenarios() {
	fmt.Println("one details panel, shortcuts, finished lists and copies (wide window)")
	ctx, done := wideSession(token)
	defer done()

	row := func(title string) string {
		return `[...document.querySelectorAll('li.task')].find(r => r.querySelector('.title')?.textContent === '` + title + `')`
	}
	typeInto(ctx, `input[aria-label="New list name"]`, "Weekend away")
	must(chromedp.Run(ctx, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "enter Weekend away")
	typeInto(ctx, `input[aria-label="New task"]`, "Bag")
	zoomTask(ctx, `document.querySelector('li.task .task-main')`)
	for _, t := range []string{"Chargers", "Boots", "Socks"} {
		typeInto(ctx, `input[aria-label^="New task under"]`, t)
	}
	check(waitJS(ctx, `document.querySelectorAll('li.task').length === 3`, 4*time.Second), "a task with three subtasks")
	// Going into a task with nothing under it shows its own details beside the page: shut those to start clean.
	click(ctx, `document.querySelector('.sheet-close')`)
	check(waitJS(ctx, `!document.querySelector('.sheet')`, 4*time.Second), "starting with no panel open")
	eval(ctx, `window.__at = navigation.currentEntry.index`, nil)
	for _, t := range []string{"Socks", "Boots", "Chargers"} {
		click(ctx, row(t)+`.querySelector('.task-main')`)
		check(waitJS(ctx, `document.querySelectorAll('.sheet').length === 1 && document.querySelector('.sheet .sheet-title')?.value === '`+t+`'`, 4*time.Second), "clicking "+t+" shows its details in the one panel")
	}
	check(waitJS(ctx, `navigation.currentEntry.index === window.__at + 1`, 2*time.Second), "which is one step in the history, not three")
	click(ctx, `document.querySelector('.sheet-close')`)
	check(waitJS(ctx, `!document.querySelector('.sheet') && !!document.querySelector('.zoom-head')`, 4*time.Second), "one close shuts it and stays on the task's page")
	check(!waitJS(ctx, `!!document.querySelector('.sheet')`, 1*time.Second), "and nothing comes back")

	click(ctx, `document.querySelector('button[aria-label="List options"]')`)
	click(ctx, `[...document.querySelectorAll('[role^=menuitem]')].find(b => b.innerText === 'Pin as shortcut')`)
	check(waitJS(ctx, `[...document.querySelectorAll('.side-shortcuts a')].some(a => a.innerText.includes('Bag'))`, 4*time.Second), "a pinned task appears at the left")
	eval(ctx, `location.hash = '#/'`, nil)
	check(waitJS(ctx, `[...document.querySelectorAll('.shortcuts a.shortcut')].some(a => a.innerText.includes('Bag') && a.innerText.includes('Weekend away') && a.innerText.includes('3 left'))`, 4*time.Second), "and on the home page, saying how much is left")
	click(ctx, `[...document.querySelectorAll('.shortcuts a.shortcut')].find(a => a.innerText.includes('Bag'))`)
	check(waitJS(ctx, `document.querySelector('.zoom-title')?.innerText === 'Bag'`, 4*time.Second), "which goes straight to it")

	eval(ctx, `location.hash = location.hash.replace(/\/z\/.*$/, '')`, nil)
	check(waitJS(ctx, `!document.querySelector('.zoom-head') && !!document.querySelector('li.task .ring')`, 4*time.Second), "back on the list")
	for _, t := range []string{"Chargers", "Boots", "Socks"} {
		zoomTask(ctx, `document.querySelector('li.task .task-main')`)
		waitJS(ctx, `!!`+row(t), 3*time.Second)
		click(ctx, row(t)+`.querySelector('input.check')`)
		eval(ctx, `location.hash = location.hash.replace(/\/(z|t)\/.*$/, '')`, nil)
		waitJS(ctx, `!document.querySelector('.zoom-head')`, 3*time.Second)
	}
	check(waitJS(ctx, `[...document.querySelectorAll('.all-done button')].map(b => b.innerText).join(',') === 'Start again,Archive list'`, 4*time.Second), "a finished list offers to start again or archive")
	check(waitJS(ctx, `![...document.querySelectorAll('.side-lists .side-name')].some(n => n.textContent === 'Weekend away') && document.querySelector('.side-completed a[aria-current="page"] .side-name')?.textContent === 'Weekend away'`, 4*time.Second), "and at the left it has moved under Completed, still marked as where you are")
	if path := os.Getenv("E2E_SHOT"); path != "" {
		var png []byte
		time.Sleep(700 * time.Millisecond)
		must(chromedp.Run(ctx, chromedp.CaptureScreenshot(&png)), "shot")
		_ = os.WriteFile(path, png, 0o600)
	}
	click(ctx, `[...document.querySelectorAll('.all-done button')].find(b => b.innerText === 'Start again')`)
	check(waitJS(ctx, `!document.querySelector('.all-done') && document.querySelector('li.task .ring')?.innerText.trim() === '0/3'`, 4*time.Second), "Start again unticks everything")

	click(ctx, `document.querySelector('button[aria-label="List options"]')`)
	click(ctx, `[...document.querySelectorAll('[role^=menuitem]')].find(b => b.innerText === 'Duplicate list…')`)
	must(chromedp.Run(ctx, chromedp.WaitVisible(`input[aria-label="Name for the copy"]`, chromedp.ByQuery)), "asked for a name")
	click(ctx, `[...document.querySelectorAll('.sheet button')].find(b => b.innerText === 'Make the copy')`)
	check(waitJS(ctx, `/Weekend away copy/.test(document.querySelector('h1')?.innerText ?? '') && document.querySelector('li.task .ring')?.innerText.trim() === '0/3'`, 5*time.Second), "the copy opens, with the same things unticked")
	check(waitJS(ctx, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 15*time.Second), "and the server accepts all of it")
}
