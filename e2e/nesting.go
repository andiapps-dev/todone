package main

import (
	"fmt"
	"time"

	"github.com/chromedp/chromedp"
)

// nestingScenarios builds a plan four levels deep in a real browser against the real server: through the
// details sheets (the way a person does), then looks at it in the list, checks it survives a reload and is
// accepted by the server, and imports a checklist into the list.
func nestingScenarios() {
	sam, closeSam := session(token)
	defer func() { closeSam() }()

	fmt.Println("tasks nested four levels deep")
	typeInto(sam, `input[aria-label="New list name"]`, "Plans")
	must(chromedp.Run(sam, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "enter Plans")
	typeInto(sam, `input[aria-label="New task"]`, "Party")
	click(sam, `document.querySelector('.composer-where')`)
	check(waitJS(sam, `document.querySelector('.composer-send').innerText === '↓' && /bottom/.test(document.querySelector('.composer-where').getAttribute('aria-label'))`, 2*time.Second), "the button in the add box switches to the bottom, and the send arrow follows")
	click(sam, `document.querySelector('.composer-where')`)
	check(waitJS(sam, `document.querySelector('.composer-send').innerText === '↑'`, 2*time.Second), "and back to the top")
	check(waitJS(sam, `document.querySelectorAll('li.task').length === 1 && !document.querySelector('li.task .ring') && !!document.querySelector('li.task .zoom-go')`, 3*time.Second), "a list with one task: a checkbox, and a › to its page")
	click(sam, `document.querySelector('li.task .zoom-go')`)
	check(waitJS(sam, `document.querySelector('.zoom-title')?.innerText === 'Party' && document.activeElement?.getAttribute('aria-label')?.startsWith('New task under')`, 3*time.Second), "the › on a task with nothing under it opens its page with the cursor in the add box")
	eval(sam, `history.back()`, nil)
	check(waitJS(sam, `!document.querySelector('.zoom-head') && document.querySelectorAll('li.task').length === 1`, 3*time.Second), "and Back returns to the list")

	// Build Party > Day of > At home > Pies: each is added on the page of the one above, then that page is entered.
	zoomTask(sam, `document.querySelector('li.task .task-main')`)
	must(chromedp.Run(sam, chromedp.WaitVisible(`input[aria-label^="New task under"]`, chromedp.ByQuery)), "go into Party")
	for _, step := range []struct{ title, next string }{{"Day of", "Day of"}, {"At home", "At home"}, {"Pies", "Pies"}} {
		typeInto(sam, `input[aria-label^="New task under"]`, step.title)
		check(waitJS(sam, fmt.Sprintf(`document.querySelectorAll('ul.tasks > li.task').length === 1 && document.querySelector('ul.tasks > li.task .title').textContent.trim() === %q`, step.title), 3*time.Second), "%q is added under the task above", step.title)
		if step.title == "Pies" {
			openTask(sam, `document.querySelector('ul.tasks > li.task .task-main')`) // the details of the fourth level
			must(chromedp.Run(sam, chromedp.WaitVisible(`.crumbs, .sheet .sheet-title`, chromedp.ByQuery)), "open "+step.title)
			break
		}
		zoomTask(sam, `document.querySelector('ul.tasks > li.task .task-main')`)
		must(chromedp.Run(sam, chromedp.WaitVisible(`input[aria-label^="New task under"]`, chromedp.ByQuery)), "go into "+step.title)
	}
	check(waitJS(sam, `document.querySelector('.sheet .sheet-title')?.value === 'Pies' && document.querySelectorAll('.crumbs .crumb').length === 2 && !!document.querySelector('.crumbs .crumb-more')`, 3*time.Second), "the fourth level opens, with the last two tasks above it in the trail and the first folded into a …")
	check(waitJS(sam, `[...document.querySelectorAll('.crumbs .crumb')].map(c => c.textContent.trim()).join('>') === 'Day of>At home'`, 2*time.Second), "the trail names them outermost first")
	check(waitJS(sam, `!document.querySelector('input[aria-label="New subtask"]')`, 2*time.Second), "the details of a task have no field for subtasks, at any level")

	// Back up the trail: the first step shown opens that task.
	click(sam, `document.querySelectorAll('.crumbs .crumb')[0]`)
	check(waitJS(sam, `document.querySelector('.sheet .sheet-title')?.value === 'Day of' && /(1 of 3|0 of 2) done/.test(document.querySelector('.subs-link')?.innerText ?? '')`, 3*time.Second), "a step in the trail opens that task, which counts everything beneath it")

	// Back in the list: closing the details of the deepest task lands on the level it is in, At home.
	eval(sam, `location.hash = location.hash.replace(/\/t\/.*/, '')`, nil)
	check(waitJS(sam, `!document.querySelector('.sheet')`, 3*time.Second), "the details close")
	// Look at the list from the top: one task, with a count of everything under it and a › to go into it.
	eval(sam, `location.hash = '#/l/' + location.hash.split('/')[2]`, nil)
	check(waitJS(sam, `document.querySelectorAll('ul.tasks > li.task').length === 1 && !document.querySelector('.zoom-head')`, 3*time.Second), "the top of the list shows one task, and nothing nested in view")
	check(waitJS(sam, `document.querySelector('li.task .ring')?.innerText.trim() === '0/3' && !document.querySelector('li.task > .task-line input.check') && !!document.querySelector('li.task .zoom-go')`, 3*time.Second), "its checkbox is a ring of how much is under it across every level, so it cannot be ticked by accident, and a › goes into it")
	check(waitJS(sam, `!document.querySelector('ul.subtree, .expander')`, 1*time.Second), "nothing expands in place")

	// Go in a level at a time: each task's subtasks are the page.
	click(sam, `document.querySelector('li.task .task-main')`)
	check(waitJS(sam, `document.querySelector('.zoom-title')?.innerText === 'Party' && document.querySelectorAll('ul.tasks > li.task').length === 1 && /\/z\//.test(location.hash)`, 3*time.Second), "tapping Party goes into it: its title is the page, only Day of is listed, and the address says where you are")
	click(sam, `document.querySelector('ul.tasks > li.task .task-main')`)
	click(sam, `document.querySelector('ul.tasks > li.task .task-main')`)
	check(waitJS(sam, `document.querySelector('.zoom-title')?.innerText === 'At home' && [...document.querySelectorAll('.zoom-crumbs a')].map(a => a.innerText).join('>') === 'All tasks>Party>Day of'`, 3*time.Second), "three taps in, you are in At home, with the trail of where you came from")
	check(waitJS(sam, `(() => { const r = document.querySelector('ul.tasks > li.task .title').getBoundingClientRect(); return r.width > 120 && r.right <= window.innerWidth; })()`, 2*time.Second), "the task at the deepest level has the whole width to read its title")
	check(waitJS(sam, `/0 of 1 done/.test(document.querySelector('.zoom-stats')?.innerText ?? '') && !!document.querySelector('input[aria-label^="New task under"]')`, 2*time.Second), "the header counts what is under it, and the add box is there for the fourth level")

	// Checking the only open task at the bottom finishes every task above it, and says so.
	click(sam, `document.querySelector('ul.tasks > li.task .check')`)
	check(waitJS(sam, `/also done/.test(document.querySelector('.toast')?.innerText ?? '')`, 3*time.Second), "checking the last open task finishes the tasks above it, and says so")
	check(waitJS(sam, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 8*time.Second), "everything synced: the server accepted all four levels")
	eval(sam, `location.hash = '#/l/' + location.hash.split('/')[2]`, nil)
	check(waitJS(sam, `document.querySelectorAll('ul.tasks > li.task.done').length === 1 && !document.querySelector('.group-head')`, 3*time.Second), "the finished plan stays where it was, struck through, with no separate Done section")

	// It is still finished after a reload.
	eval(sam, `window.__old = true; location.reload()`, nil)
	check(waitJS(sam, `!window.__old && document.querySelectorAll('ul.tasks > li.task.done').length === 1`, 8*time.Second), "after a reload the finished plan is still there, still done")

	// Unticking the top task opens everything under it again.
	click(sam, `document.querySelector('ul.tasks > li.task.done > .task-line .check')`)
	check(waitJS(sam, `document.querySelectorAll('ul.tasks > li.task').length === 1 && document.querySelector('li.task > .task-line .ring')?.innerText.trim() === '0/3'`, 4*time.Second), "unticking the top task opens every task under it again")

	// Deleting the middle of the tree takes what is under it out of sight, and Undo brings it back.
	click(sam, `document.querySelector('li.task .task-main')`)
	click(sam, `document.querySelector('ul.tasks > li.task .task-main')`) // into Day of
	click(sam, `document.querySelector('.zoom-details')`)
	must(chromedp.Run(sam, chromedp.WaitVisible(`.trash-btn`, chromedp.ByQuery)), "open Day of's details")
	click(sam, `document.querySelector('.trash-btn')`)
	check(waitJS(sam, `/Deleted “Day of” and 2 subtasks/.test(document.querySelector('.toast')?.innerText ?? '')`, 3*time.Second), "deleting says how many go with it")
	check(waitJS(sam, `!document.querySelector('.zoom-head') && document.querySelector('li.task > .task-line .chips') === null`, 3*time.Second), "you land back at the list, and Party has nothing under it now")
	click(sam, `document.querySelector('.toast .link')`)
	check(waitJS(sam, `document.querySelector('.zoom-title')?.innerText === 'Day of' && document.querySelectorAll('ul.tasks > li.task').length === 1`, 3*time.Second), "Undo brings the branch back, and puts you back inside it")
	eval(sam, `location.hash = '#/l/' + location.hash.split('/')[2]`, nil)
	check(waitJS(sam, `!document.querySelector('.zoom-head') && document.querySelector('li.task > .task-line .ring')?.innerText.trim() === '0/3'`, 3*time.Second), "and the list above counts all of it again")

	// Import a checklist into this list.
	fmt.Println("importing a checklist into a list")
	click(sam, `document.querySelector('button[aria-label="List options"]')`)
	click(sam, `[...document.querySelectorAll('[role="menuitem"]')].find(b => b.innerText.includes('Import a checklist'))`)
	must(chromedp.Run(sam, chromedp.WaitVisible(`.import textarea`, chromedp.ByQuery)), "the import sheet")
	eval(sam, `(() => { const t = document.querySelector('.import textarea'); t.value = '# Moving\n- [ ] Boxes\n    - [x] Kitchen\n    - [ ] Books\n- [ ] Truck\n    - [ ] Reserve\n        - [ ] Call first'; t.dispatchEvent(new Event('input', { bubbles: true })); })()`, nil)
	check(waitJS(sam, `/2 tasks, 4 subtasks, 1 already done/.test(document.querySelector('.import-summary')?.innerText ?? '')`, 3*time.Second), "the preview says what it understood")
	check(waitJS(sam, `/Left out the title line “Moving”/.test(document.querySelector('.import')?.innerText ?? '')`, 1*time.Second), "and that it left out the title line")
	click(sam, `[...document.querySelectorAll('.import .btn.primary')].find(b => b.innerText.includes('Import 6 items'))`)
	check(waitJS(sam, `/Imported 2 tasks and 4 subtasks/.test(document.querySelector('.toast')?.innerText ?? '')`, 3*time.Second), "it is imported, with a message saying so")
	check(waitJS(sam, `['Party', 'Boxes', 'Truck'].every(n => [...document.querySelectorAll('ul.tasks > li.task > .task-line .title')].some(t => t.textContent === n))`, 3*time.Second), "next to what was already in the list")
	check(waitJS(sam, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 8*time.Second), "and the import synced")
	click(sam, `document.querySelector('.toast .link')`)
	check(waitJS(sam, `[...document.querySelectorAll('ul.tasks > li.task > .task-line .title')].map(t => t.textContent).join() === 'Party'`, 3*time.Second), "Undo takes the whole import back at once")
}
