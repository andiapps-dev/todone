package main

import (
	"fmt"
	"time"

	"github.com/chromedp/chromedp"
)

// trashScenarios: delete a task, find it in the Trash from a second, fresh browser (so it is the server that says it
// is there), bring it back from there, and see it back in the first browser.
func trashScenarios() {
	fmt.Println("the Trash")
	a, closeA := session(token)
	defer closeA()

	typeInto(a, `input[aria-label="New list name"]`, "Trash test")
	must(chromedp.Run(a, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "enter the list")
	typeInto(a, `input[aria-label="New task"]`, "Wash the dishes")
	check(waitJS(a, `document.querySelectorAll('li.task').length === 1`, 3*time.Second), "a task to delete")
	click(a, `document.querySelector('li.task .row-more')`)
	click(a, `[...document.querySelectorAll('.action-list button')].find(b => b.innerText.includes('Delete'))`)
	check(waitJS(a, `document.querySelectorAll('li.task').length === 0`, 3*time.Second), "deleting takes it off the list")
	check(waitJS(a, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 8*time.Second), "the delete reached the server")

	// A fresh browser knows only what the server tells it.
	b, closeB := session(token)
	defer closeB()
	eval(b, `location.hash = '#/trash'`, nil)
	check(waitJS(b, `[...document.querySelectorAll('.trash-item')].some(i => i.innerText.includes('Wash the dishes') && i.innerText.includes('In Trash test'))`, 8*time.Second), "a second browser finds it in the Trash")
	check(waitJS(b, `/Removed for good in 30 days/.test([...document.querySelectorAll('.trash-item')].find(i => i.innerText.includes('Wash the dishes'))?.innerText ?? '')`, 2*time.Second), "with how long it has left")

	click(b, `[...document.querySelectorAll('.trash-item')].find(i => i.innerText.includes('Wash the dishes')).querySelector('button')`)
	check(waitJS(b, `![...document.querySelectorAll('.trash-item')].some(i => i.innerText.includes('Wash the dishes'))`, 3*time.Second), "Restore takes it out of the Trash")
	check(waitJS(b, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 8*time.Second), "the restore reached the server")

	// The first browser hears about it and has the task back.
	eval(a, `location.hash = '#/'`, nil)
	click(a, `[...document.querySelectorAll('a.list-card')].find(c => c.innerText.includes('Trash test'))`)
	check(waitJS(a, `[...document.querySelectorAll('li.task .title')].some(t => t.textContent === 'Wash the dishes')`, 10*time.Second), "the first browser has the task back")
}
