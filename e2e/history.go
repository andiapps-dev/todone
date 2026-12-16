package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/chromedp/chromedp"
)

// historyText is what the History popup says.
const historyText = `(document.querySelector('.sheet.popup .history')?.innerText ?? '')`

// historyScenarios: a task's History against the real server, including with the network gone: it says so, does not
// pretend there is nothing, and fills in by itself, with what was done meanwhile, when the connection returns.
func historyScenarios() {
	fmt.Println("a task's history")
	a, closeA := session(token)
	defer closeA()

	typeInto(a, `input[aria-label="New list name"]`, "History test")
	must(chromedp.Run(a, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "enter the list")
	typeInto(a, `input[aria-label="New task"]`, "Book the dentist")
	check(waitJS(a, `document.querySelectorAll('li.task').length === 1`, 3*time.Second), "a task to look back on")
	openTask(a, `document.querySelector('li.task .task-main')`)
	must(chromedp.Run(a, chromedp.WaitVisible(`.history-btn`, chromedp.ByQuery)), "the details offer History")
	synced := `!!document.querySelector('.sync-dot[data-pending="0"]')`
	check(waitJS(a, synced, 8*time.Second), "the task reached the server")

	shut := func() {
		click(a, `document.querySelector('.sheet.popup .sheet-close')`)
		waitJS(a, `!document.querySelector('.sheet.popup')`, 3*time.Second)
	}
	click(a, `document.querySelector('.history-btn')`)
	check(waitJS(a, historyText+`.includes('You created it as “Book the dentist”')`, 8*time.Second), "it says who created it")
	shut()

	offline(a, true)
	click(a, `document.querySelector('[aria-label="Mark as Important"]')`)
	click(a, `document.querySelector('.history-btn')`)
	check(waitJS(a, historyText+`.includes("You're offline. History will show when you're connected.")`, 5*time.Second), "with no connection it says it is offline")
	var shown string
	eval(a, historyText, &shown)
	check(!strings.Contains(shown, "Changes made from now on") && !strings.Contains(shown, "Loading") && !strings.Contains(shown, "created it"),
		"and does not look like a task with no history, or one still loading (%q)", shown)

	goOnline(a, true)
	check(waitJS(a, historyText+`.includes('You marked it Important')`, 15*time.Second), "on reconnecting it loads by itself, with the change made offline")
	check(waitJS(a, `!`+historyText+`.includes('offline')`, 3*time.Second), "and the offline message goes")
	shut()
}
