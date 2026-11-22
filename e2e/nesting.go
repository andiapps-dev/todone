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
	check(waitJS(sam, `document.querySelectorAll('li.task').length === 1`, 3*time.Second), "a list with one task, with no arrow (nothing under it yet)")
	check(waitJS(sam, `!document.querySelector('.expander')`, 1*time.Second), "a plain list has no arrows and no spare gutter")

	// Build Party > Day of > At home > Pies, each step from the details of the one above.
	click(sam, `document.querySelector('li.task .task-main')`)
	must(chromedp.Run(sam, chromedp.WaitVisible(`input[aria-label="New subtask"]`, chromedp.ByQuery)), "open Party")
	for _, step := range []struct{ title, next string }{{"Day of", "Day of"}, {"At home", "At home"}, {"Pies", "Pies"}} {
		typeInto(sam, `input[aria-label="New subtask"]`, step.title)
		check(waitJS(sam, fmt.Sprintf(`[...document.querySelectorAll('.sheet li.sub .sub-title')].some(t => t.textContent === %q)`, step.title), 3*time.Second), "%q is added under the task above", step.title)
		if step.title == "Pies" {
			break
		}
		click(sam, fmt.Sprintf(`[...document.querySelectorAll('.sheet li.sub button[aria-label^="Details for"]')].find(b => b.getAttribute('aria-label').includes(%q))`, step.title))
		must(chromedp.Run(sam, chromedp.WaitVisible(`.crumbs`, chromedp.ByQuery)), "open "+step.title)
	}
	click(sam, `document.querySelector('.sheet li.sub button[aria-label^="Details for"]')`) // Pies, the fourth level
	check(waitJS(sam, `document.querySelector('.sheet .sheet-title')?.value === 'Pies' && document.querySelectorAll('.crumbs .crumb').length === 3`, 3*time.Second), "the fourth level opens, with a trail of three tasks above it")
	check(waitJS(sam, `[...document.querySelectorAll('.crumbs .crumb')].map(c => c.textContent.trim()).join('>') === 'Party>Day of>At home'`, 2*time.Second), "the trail names them outermost first")
	check(waitJS(sam, `!document.querySelector('input[aria-label="New subtask"]') && /4 levels/.test(document.querySelector('.deepest')?.innerText ?? '')`, 2*time.Second), "at the deepest level there is no add box, and it says why")

	// Back up the trail: the middle step opens that task.
	click(sam, `document.querySelectorAll('.crumbs .crumb')[1]`)
	check(waitJS(sam, `document.querySelector('.sheet .sheet-title')?.value === 'Day of' && /1 of 3|0 of 2/.test(document.querySelector('.subs-total')?.innerText ?? '')`, 3*time.Second), "a step in the trail opens that task, which counts everything beneath it")

	// In the list: the branches above a task you opened are open, so it is in place when its details close.
	eval(sam, `location.hash = location.hash.replace(/\/t\/.*/, '')`, nil)
	check(waitJS(sam, `!document.querySelector('.sheet')`, 3*time.Second), "the details close")
	check(waitJS(sam, `[...document.querySelectorAll('li.task')].map(li => li.dataset.depth).join('') === '1234'`, 3*time.Second), "the tasks above the one you opened are open, so it is in view")
	check(waitJS(sam, `document.querySelector('li.task .chips')?.innerText.includes('☑ 0/3')`, 3*time.Second), "the task shows how much is under it, across every level")
	click(sam, `document.querySelector('button[aria-label="List options"]')`)
	click(sam, `[...document.querySelectorAll('[role="menuitem"]')].find(b => b.innerText.includes('Hide all subtasks'))`)
	check(waitJS(sam, `document.querySelectorAll('li.task').length === 1 && !document.querySelector('ul.subtree')`, 2*time.Second), "Hide all subtasks closes every branch")
	click(sam, `document.querySelector('li.task > .task-line .expander')`)
	check(waitJS(sam, `document.querySelectorAll('ul.subtree > li.task').length === 1`, 2*time.Second), "opening Party shows Day of, and no more than that")
	click(sam, `document.querySelector('ul.subtree > li.task > .task-line .expander')`)
	click(sam, `document.querySelector('ul.subtree ul.subtree > li.task > .task-line .expander')`)
	check(waitJS(sam, `[...document.querySelectorAll('li.task')].map(li => li.dataset.depth).join('') === '1234'`, 3*time.Second), "opened a level at a time, all four levels show, each one level in")
	check(waitJS(sam, `(() => { const r = document.querySelector('li.task[data-depth="4"] .title').getBoundingClientRect(); return r.width > 120 && r.right <= window.innerWidth; })()`, 2*time.Second), "even the fourth level leaves room to read the title on a phone")

	// Checking the only open task at the bottom finishes every task above it, and says so.
	click(sam, `document.querySelector('li.task[data-depth="4"] .check')`)
	check(waitJS(sam, `/also done/.test(document.querySelector('.toast')?.innerText ?? '')`, 3*time.Second), "checking the last open task finishes the tasks above it, and says so")
	check(waitJS(sam, `document.querySelectorAll('li.task').length === 0`, 3*time.Second), "the finished plan leaves the open tasks")
	check(waitJS(sam, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 8*time.Second), "everything synced: the server accepted all four levels")

	// It is still finished after a reload, under Done.
	eval(sam, `location.reload()`, nil)
	check(waitJS(sam, `[...document.querySelectorAll('.group-head')].some(b => /Done/.test(b.innerText) && b.innerText.includes('1'))`, 8*time.Second), "after a reload the finished plan is still there, under Done")

	// Unticking the top task opens everything under it again.
	click(sam, `[...document.querySelectorAll('.group-head')].find(b => /Done/.test(b.innerText))`)
	click(sam, `document.querySelector('ul.completed li.task[data-depth="1"] > .task-line .check')`)
	check(waitJS(sam, `document.querySelectorAll('li.task').length === 4 && document.querySelector('li.task[data-depth="1"] > .task-line .chips')?.innerText.includes('☑ 0/3')`, 4*time.Second), "unticking the top task opens every task under it again")

	// Deleting the middle of the tree takes what is under it out of sight, and Undo brings it back.
	click(sam, `document.querySelector('ul.subtree > li.task > .task-line .task-main')`)
	must(chromedp.Run(sam, chromedp.WaitVisible(`.trash-btn`, chromedp.ByQuery)), "open Day of")
	click(sam, `document.querySelector('.trash-btn')`)
	check(waitJS(sam, `/Deleted “Day of” and 2 subtasks/.test(document.querySelector('.toast')?.innerText ?? '')`, 3*time.Second), "deleting says how many go with it")
	check(waitJS(sam, `document.querySelector('li.task > .task-line .chips') === null`, 3*time.Second), "Party has nothing under it now")
	click(sam, `document.querySelector('.toast .link')`)
	check(waitJS(sam, `document.querySelector('li.task > .task-line .chips')?.innerText.includes('☑ 0/3')`, 3*time.Second), "Undo brings the whole branch back, with its counts")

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
