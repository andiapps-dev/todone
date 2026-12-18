package main

import (
	"fmt"
	"strconv"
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

	typeInto(a, `input[aria-label="New list name"]`, "History elsewhere") // somewhere to move things to
	must(chromedp.Run(a, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "enter the second list")
	var elsewhere string
	eval(a, `location.hash`, &elsewhere)
	eval(a, `location.hash = '#/'`, nil)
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

	// Taking a reminder off shows, to the person whose it was.
	click(a, `[...document.querySelectorAll('.sheet button')].find(b => b.textContent.trim() === '+ Add reminder')`)
	click(a, `[...document.querySelectorAll('.rem-popup .when-item')].find(b => b.textContent.includes('Tomorrow'))`)
	check(waitJS(a, `!!document.querySelector('.rem-row')`, 3*time.Second), "a reminder to take off")
	click(a, `document.querySelector('.rem-row [aria-label^="Remove"]')`)
	check(waitJS(a, `!document.querySelector('.rem-row')`, 3*time.Second), "it is removed")
	click(a, `document.querySelector('.history-btn')`)
	check(waitJS(a, historyText+`.includes('You removed a reminder for') && `+historyText+`.includes('You added a reminder for') && `+historyText+`.includes('only you see this')`, 10*time.Second),
		"History says it was added and removed, and that only you see that")
	shut()

	// A subtask added, ticked and moved away is part of the task's story, and the move says where.
	var details string
	eval(a, `location.hash.replace('/z/', '/t/')`, &details)
	eval(a, `location.hash = location.hash.replace('/t/', '/z/')`, nil)
	typeInto(a, `input[aria-label^="New task under"]`, "Find the card")
	check(waitJS(a, `document.querySelectorAll('ul.tasks > li.task').length === 1`, 4*time.Second), "a subtask on the task's page")
	click(a, `document.querySelector('ul.tasks > li.task .check')`)
	openTask(a, `document.querySelector('ul.tasks > li.task .task-main')`)
	click(a, `[...document.querySelectorAll('.sheet .move-btn')].find(b => b.innerText.startsWith('Move…'))`)
	check(waitJS(a, `[...document.querySelectorAll('.sheet button')].some(b => b.innerText.trim() === 'Change list')`, 3*time.Second), "it can be moved")
	click(a, `[...document.querySelectorAll('.sheet button')].find(b => b.innerText.trim() === 'Change list')`)
	click(a, `[...document.querySelectorAll('[aria-label="Move to"] button')].find(b => b.innerText.includes('History elsewhere'))`)
	click(a, `document.querySelector('.place-first')`)
	check(waitJS(a, `document.body.innerText.includes('Moved to History elsewhere')`, 4*time.Second), "it goes to the other list")
	check(waitJS(a, synced, 8*time.Second), "and the server has it")

	eval(a, `location.hash = `+strconv.Quote(details), nil)
	click(a, `document.querySelector('.history-btn')`)
	check(waitJS(a, `['You added the subtask “Find the card”', 'You completed the subtask “Find the card”', 'You moved the subtask “Find the card” to History elsewhere'].every(t => `+historyText+`.includes(t))`, 10*time.Second),
		"the task's History lists the subtask added, ticked and moved away")
	eval(a, historyText, &shown)
	check(!strings.Contains(shown, "deleted the subtask"), "the move is not called a deletion (%q)", shown)
	shut()

	eval(a, `location.hash = `+strconv.Quote(elsewhere), nil)
	check(waitJS(a, `[...document.querySelectorAll('li.task .title')].some(t => t.textContent === 'Find the card')`, 4*time.Second), "it is in the other list")
	openTask(a, `[...document.querySelectorAll('li.task .task-main')].find(b => b.innerText.includes('Find the card'))`)
	click(a, `document.querySelector('.history-btn')`)
	check(waitJS(a, historyText+`.includes('You moved it from History test to History elsewhere')`, 10*time.Second), "and its own History says where it came from")
	shut()

	// A task moved with its subtasks: one move, not a deletion and a move for each of them.
	eval(a, `location.hash = `+strconv.Quote(details), nil)
	eval(a, `location.hash = location.hash.replace('/t/', '/z/')`, nil)
	typeInto(a, `input[aria-label^="New task under"]`, "Bring the forms")
	check(waitJS(a, `document.querySelectorAll('ul.tasks > li.task').length === 1`, 4*time.Second), "a subtask to carry along")
	eval(a, `location.hash = `+strconv.Quote(details), nil)
	click(a, `[...document.querySelectorAll('.sheet .move-btn')].find(b => b.innerText.startsWith('Move…'))`)
	check(waitJS(a, `[...document.querySelectorAll('.sheet button')].some(b => b.innerText.trim() === 'Change list')`, 3*time.Second), "the whole task can be moved")
	click(a, `[...document.querySelectorAll('.sheet button')].find(b => b.innerText.trim() === 'Change list')`)
	click(a, `[...document.querySelectorAll('[aria-label="Move to"] button')].find(b => b.innerText.includes('History elsewhere'))`)
	click(a, `document.querySelector('.place-first')`)
	check(waitJS(a, `document.body.innerText.includes('Moved to History elsewhere')`, 4*time.Second), "it goes")
	check(waitJS(a, synced, 8*time.Second), "and the server has it too")
	eval(a, `location.hash = `+strconv.Quote(elsewhere), nil)
	check(waitJS(a, `[...document.querySelectorAll('li.task .title')].some(t => t.textContent === 'Book the dentist')`, 4*time.Second), "it is there")
	openTask(a, `[...document.querySelectorAll('li.task .task-main')].find(b => b.innerText.includes('Book the dentist'))`)
	click(a, `document.querySelector('.history-btn')`)
	check(waitJS(a, historyText+`.includes('You moved it from History test to History elsewhere') && `+historyText+`.includes('You added the subtask “Bring the forms”')`, 10*time.Second),
		"its History says it moved, and keeps what happened under it before")
	eval(a, historyText, &shown)
	check(!strings.Contains(shown, "deleted") && !strings.Contains(shown, "moved the subtask “Bring the forms”"), "what was carried along is not listed as moved or deleted (%q)", shown)
	check(strings.Contains(shown, "You moved the subtask “Find the card” to History elsewhere"), "an earlier move still says which list it went to, though the task is there now too")
	shut()
}
