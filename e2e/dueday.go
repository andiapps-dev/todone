package main

import (
	"fmt"
	"time"

	"github.com/chromedp/chromedp"
)

// dueDayReminder returns the fields of the reminder this scenario made (the only one with on_due) as the server holds it.
func dueDayReminder() (map[string]any, bool) {
	for _, r := range serverReminders() {
		f, _ := r["fields"].(map[string]any)
		if _, ok := f["on_due"]; ok {
			return f, true
		}
	}
	return nil, false
}

// serverRemindAt is the reminder's remind_at on the server, and whether it is set (null while the task has no date).
func serverRemindAt(f map[string]any) (string, bool) {
	m, _ := f["remind_at"].(map[string]any)
	v, ok := m["value"].(string)
	return v, ok
}

// waitRemindAt waits until the server's remind_at for the due-day reminder satisfies ok.
func waitRemindAt(ok func(at string, set bool) bool, timeout time.Duration) bool {
	end := time.Now().Add(timeout)
	for time.Now().Before(end) {
		if f, found := dueDayReminder(); found {
			at, set := serverRemindAt(f)
			if ok(at, set) {
				return true
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	return false
}

func dueDayScenarios() {
	sam, closeSam := session(token)
	defer closeSam()

	fmt.Println("reminders on the due day")
	typeInto(sam, `input[aria-label="New list name"]`, "Bins")
	must(chromedp.Run(sam, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "enter Bins")
	typeInto(sam, `input[aria-label="New task"]`, "Take out garbage")
	check(waitJS(sam, `document.querySelectorAll('li.task').length === 1`, 4*time.Second), "a list with one task")
	openTask(sam, `[...document.querySelectorAll('li.task .task-main')].find(b => b.innerText.includes('Take out garbage'))`)
	must(chromedp.Run(sam, chromedp.WaitVisible(`.rem-section`, chromedp.ByQuery)), "the task sheet")

	// Without a date there is nothing to follow.
	check(waitJS(sam, `[...document.querySelectorAll('.presets[aria-label="Remind me"] .chip-btn')].find(b => b.innerText.startsWith('On the due day'))?.disabled === true`, 3*time.Second), "On the due day is unavailable until the task has a date")
	check(waitJS(sam, `document.querySelector('.repeat-row select')?.disabled === true && document.querySelector('.repeat-row select').selectedOptions[0].innerText.includes('Needs a date')`, 3*time.Second), "and so is Repeat, which says what it needs")

	// A real mouse click on "Pick date…" must ask the browser for its calendar. The date field sits invisibly over the
	// chip, and on desktop Chrome a plain click on a date field only selects a part of it, so the chip looked dead.
	eval(sam, `window.__pickerAsked = 0; HTMLInputElement.prototype.showPicker = function () { window.__pickerAsked++ }`, nil)
	must(chromedp.Run(sam, chromedp.Click(`.due-quick .pick-date`, chromedp.ByQuery)), "clicking Pick date")
	check(waitJS(sam, `window.__pickerAsked === 1`, 3*time.Second), "clicking Pick date asks for the calendar")

	// A date far away, so nothing here ever counts as due.
	setSelect(sam, `input[aria-label="Due date"]`, "2031-05-04")
	check(waitJS(sam, `!!document.querySelector('.custom-due')?.innerText.match(/May|2031/)`, 3*time.Second), "a picked date shows as its own chip")
	// Tapping the chip opens a time row (it starts at the morning time); 7 PM is chosen and added.
	click(sam, `[...document.querySelectorAll('.presets[aria-label="Remind me"] .chip-btn')].find(b => b.innerText.startsWith('On the due day'))`)
	check(waitJS(sam, `!!document.querySelector('.due-day-row input[type="time"]') && document.querySelector('.due-day-row input[type="time"]').value !== ''`, 3*time.Second), "tapping On the due day opens a time row, filled with the morning time")
	setSelect(sam, `.due-day-row input[type="time"]`, "19:00")
	click(sam, `document.querySelector('.due-day-row button')`)
	check(waitJS(sam, `document.querySelectorAll('.rem-row').length === 1 && document.querySelector('.rem-row').innerText.includes('on the due day')`, 3*time.Second), "the reminder is listed, marked as following the due day")
	check(waitJS(sam, `document.body.innerText.includes('Reminder set')`, 3*time.Second), "and a message says it was set")
	check(waitJS(sam, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 10*time.Second), "synced")
	check(waitRemindAt(func(at string, set bool) bool {
		return set && at != "" && at[:4] == "2031" && (at[:10] == "2031-05-04" || at[:10] == "2031-05-03")
	}, 8*time.Second), "the server holds it on the due date (2031-05-04, in the person's zone)")
	f, _ := dueDayReminder()
	if m, ok := f["on_due"].(map[string]any); ok {
		check(m["value"] == "19:00", "and knows it is a due-day reminder at the chosen clock time (19:00)")
	}

	// The date moves: so does the reminder, on the server too.
	var first string
	if f, ok := dueDayReminder(); ok {
		first, _ = serverRemindAt(f)
	}
	setSelect(sam, `input[aria-label="Due date"]`, "2031-06-10")
	check(waitJS(sam, `!!document.querySelector('.rem-row').innerText.match(/Jun|2031/)`, 3*time.Second), "changing the date moves the reminder on the sheet")
	check(waitRemindAt(func(at string, set bool) bool {
		return set && at != first && (at[:10] == "2031-06-10" || at[:10] == "2031-06-09")
	}, 10*time.Second), "and on the server")

	// The date is cleared: the reminder waits, and nothing can fire.
	click(sam, `[...document.querySelectorAll('.due-quick .chip-btn')].find(b => b.innerText === 'No date')`)
	check(waitJS(sam, `document.querySelector('.rem-row').innerText.includes('waiting for a due date')`, 3*time.Second), "clearing the date leaves the reminder waiting, and says so")
	check(waitRemindAt(func(_ string, set bool) bool { return !set }, 10*time.Second), "the server has no time for it, so it cannot fire on the old day")

	// A date again, then a repeat: ticking the task moves the reminder with it.
	setSelect(sam, `input[aria-label="Due date"]`, "2031-05-04")
	check(waitRemindAt(func(at string, set bool) bool { return set && (at[:10] == "2031-05-04" || at[:10] == "2031-05-03") }, 10*time.Second), "a new date brings it back")
	setSelect(sam, `select[aria-label="Repeat"]`, "weekly")
	check(waitJS(sam, `document.body.innerText.includes('Every week')`, 3*time.Second), "the task repeats weekly")
	check(waitJS(sam, `document.body.innerText.includes('Reminders move with a repeating task')`, 3*time.Second), "and the sheet says its reminders move with it")
	click(sam, `document.querySelector('.sheet-title-row input.check')`)
	check(waitJS(sam, `document.body.innerText.includes('reminder moved')`, 4*time.Second), "ticking it says the reminder moved")
	check(waitJS(sam, `document.querySelector('.rem-row').innerText.match(/May|2031/) !== null`, 3*time.Second), "the reminder is now a week later on the sheet")
	check(waitRemindAt(func(at string, set bool) bool { return set && (at[:10] == "2031-05-11" || at[:10] == "2031-05-10") }, 10*time.Second), "and on the server")

	// Undo puts both back.
	click(sam, `[...document.querySelectorAll('.toast button')].find(b => b.innerText.includes('Undo'))`)
	check(waitRemindAt(func(at string, set bool) bool { return set && (at[:10] == "2031-05-04" || at[:10] == "2031-05-03") }, 10*time.Second), "Undo moves the reminder back too")
}

// openFromViewScenarios: a task with nothing under it, tapped in Today, opens its details at once, as it does in its
// list; closing them returns to Today. Its page is for subtasks, reached from the details.
func openFromViewScenarios() {
	sam, closeSam := session(token)
	defer closeSam()

	fmt.Println("opening a task from a view")
	typeInto(sam, `input[aria-label="New list name"]`, "Views")
	must(chromedp.Run(sam, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "enter Views")
	typeInto(sam, `input[aria-label="New task"]`, "Tap me")
	check(waitJS(sam, `document.querySelectorAll('li.task').length === 1`, 4*time.Second), "a list with one task")
	openTask(sam, `[...document.querySelectorAll('li.task .task-main')].find(b => b.innerText.includes('Tap me'))`) // opens its details
	must(chromedp.Run(sam, chromedp.WaitVisible(`.due-quick`, chromedp.ByQuery)), "the details")
	click(sam, `[...document.querySelectorAll('.due-quick .chip-btn')].find(b => b.innerText === 'Today')`)
	check(waitJS(sam, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 10*time.Second), "synced")

	eval(sam, `location.hash = '#/today'`, nil)
	must(chromedp.Run(sam, chromedp.WaitVisible(`a.task-main`, chromedp.ByQuery)), "Today lists it")
	click(sam, `[...document.querySelectorAll('a.task-main')].find(a => a.innerText.includes('Tap me'))`)
	check(waitJS(sam, `/\/t\/[0-9a-f-]+$/.test(location.hash) && !!document.querySelector('.sheet .sheet-title') && !!document.querySelector('.rem-section')`, 4*time.Second), "tapping it opens its details at once")
	check(waitJS(sam, `document.querySelector('.sheet .sheet-title').value === 'Tap me'`, 2*time.Second), "with its name there to change")
	check(waitJS(sam, `(() => { const b = document.querySelector('.sheet .sheet-title'); return document.activeElement === b && b.selectionStart === b.value.length && b.selectionEnd === b.value.length })()`, 2*time.Second), "and the cursor already at the end of it")
	// A long name is shown whole: the box grows instead of running off the end.
	long := "Tap me and then book the hall, confirm the caterer, pay the deposit and send everyone the directions"
	eval(sam, fmt.Sprintf(`(() => { const b = document.querySelector('.sheet .sheet-title'); b.value = %q; b.dispatchEvent(new Event('input', {bubbles: true})); b.dispatchEvent(new Event('change', {bubbles: true})) })()`, long), nil)
	check(waitJS(sam, `(() => { const b = document.querySelector('.sheet .sheet-title'); return b.clientHeight > 60 && b.scrollHeight <= b.clientHeight + 1 && b.getBoundingClientRect().right <= innerWidth })()`, 3*time.Second), "a long name wraps onto more lines, all of it in view")
	eval(sam, `(() => { const b = document.querySelector('.sheet .sheet-title'); b.value = 'Tap me'; b.dispatchEvent(new Event('input', {bubbles: true})); b.dispatchEvent(new Event('change', {bubbles: true})) })()`, nil)
	check(waitJS(sam, `document.querySelector('.sheet .sheet-title').clientHeight < 60`, 3*time.Second), "and shrinks back for a short one")
	click(sam, `document.querySelector('.sheet-close')`)
	check(waitJS(sam, `location.hash === '#/today' && !document.querySelector('.sheet') && [...document.querySelectorAll('a.task-main')].some(a => a.innerText.includes('Tap me'))`, 4*time.Second), "closing them returns to Today")
	click(sam, `[...document.querySelectorAll('a.task-main')].find(a => a.innerText.includes('Tap me'))`)
	check(waitJS(sam, `!!document.querySelector('.sheet') && !document.querySelector('.sheet .subs-link')`, 4*time.Second), "the details of a task with no subtasks have no Subtasks row")
	eval(sam, `location.hash = location.hash.replace(/\/t\/.*$/, '')`, nil) // its list
	check(waitJS(sam, `!document.querySelector('.sheet') && !!document.querySelector('[aria-label="Subtasks of “Tap me”"]')`, 4*time.Second), "its row in the list has a ›")
	click(sam, `document.querySelector('[aria-label="Subtasks of “Tap me”"]')`)
	check(waitJS(sam, `!document.querySelector('.sheet') && document.activeElement?.getAttribute('aria-label')?.startsWith('New task under')`, 4*time.Second), "which leads to the task's page, ready to type in its add box")
	typeInto(sam, `input[aria-label^="New task under"]`, "A step")
	eval(sam, `location.hash = '#/today'`, nil)
	click(sam, `[...document.querySelectorAll('a.task-main')].find(a => a.innerText.includes('Tap me'))`)
	check(waitJS(sam, `!document.querySelector('.sheet') && !!document.querySelector('.zoom-details') && document.body.innerText.includes('A step')`, 4*time.Second), "and with a subtask, tapping it goes to that page")
}
