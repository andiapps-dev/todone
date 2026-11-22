package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

// keyboardScenarios drives the app with real key presses in a real browser: moving between tasks, ticking, starring,
// reordering, going in and up a level, and where the focus ends up each time.
func keyboardScenarios() {
	sam, closeSam := session(token)
	defer func() { closeSam() }()

	press := func(key string, mods ...input.Modifier) {
		var m input.Modifier
		for _, x := range mods {
			m |= x
		}
		must(chromedp.Run(sam, chromedp.KeyEvent(key, chromedp.KeyModifiers(m))), "press a key")
		time.Sleep(120 * time.Millisecond)
	}
	onTask := func(title string) bool {
		return waitJS(sam, fmt.Sprintf(`document.activeElement?.closest('li.task')?.querySelector('.title')?.textContent.trim() === %q`, title), 2*time.Second)
	}
	order := func() string { return strings.Join(taskTitles(sam), ",") }

	fmt.Println("keyboard")
	typeInto(sam, `input[aria-label="New list name"]`, "Keys")
	must(chromedp.Run(sam, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "enter Keys")
	for _, t := range []string{"C", "B", "A"} { // new tasks go to the top, so this reads A, B, C
		typeInto(sam, `input[aria-label="New task"]`, t)
	}
	check(waitJS(sam, `document.querySelectorAll('ul.tasks > li.task').length === 3`, 4*time.Second) && order() == "A,B,C", "three tasks, in reading order (%s)", order())

	// Moving between tasks.
	eval(sam, `document.querySelector('li.task .task-main').focus()`, nil)
	check(onTask("A"), "the first task has the focus")
	press(kb.ArrowDown)
	check(onTask("B"), "↓ moves to the next task")
	press("j")
	check(onTask("C"), "j moves to the next task")
	press("k")
	check(onTask("B"), "k moves back")
	press(kb.ArrowDown)
	press(kb.ArrowDown)
	check(waitJS(sam, `document.activeElement === document.querySelector('form.composer input')`, 2*time.Second), "↓ past the last task is the add bar")
	press(kb.Escape)
	check(onTask("A"), "Esc in the add bar goes back to the first task")

	// Ticking, starring, and the task keeps the focus.
	press(kb.ArrowDown) // B
	press("x")
	check(waitJS(sam, `[...document.querySelectorAll('li.task.done .title')].some(t => t.textContent === 'B')`, 3*time.Second) && onTask("B"), "x ticks the task and the focus stays on it")
	press("x")
	check(waitJS(sam, `!document.querySelector('li.task.done')`, 3*time.Second), "x again unticks it")
	press("s")
	check(waitJS(sam, `!!document.querySelector('li.task .star-btn.on')`, 3*time.Second), "s stars it")
	check(waitJS(sam, `document.querySelector('[role="status"].sr-only')?.textContent.includes('B: important')`, 2*time.Second), "and a screen reader is told")

	// Reordering, which is a real change that reaches the server.
	press(kb.ArrowDown, input.ModifierShift)
	check(waitJS(sam, `[...document.querySelectorAll('ul.tasks > li.task .title')].map(t => t.textContent).join() === 'A,C,B'`, 3*time.Second) && onTask("B"), "Shift+↓ moves the task down and the focus goes with it (%s)", order())
	check(waitJS(sam, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 8*time.Second), "and it synced")
	must(chromedp.Run(sam, chromedp.Reload(), chromedp.WaitVisible(`li.task`, chromedp.ByQuery)), "reload")
	check(waitJS(sam, `[...document.querySelectorAll('ul.tasks > li.task .title')].map(t => t.textContent).join() === 'A,C,B'`, 6*time.Second), "after a reload the new order is still there (%s)", order())

	// Going in and up.
	eval(sam, `[...document.querySelectorAll('li.task .task-main')].find(b => b.innerText.includes('C')).focus()`, nil)
	press(kb.ArrowRight)
	check(waitJS(sam, `document.querySelector('.zoom-title')?.textContent.trim() === 'C' && /\/z\//.test(location.hash)`, 3*time.Second), "→ goes into the task")
	check(waitJS(sam, `document.activeElement === document.querySelector('form.composer input')`, 3*time.Second), "an empty task opens onto the add bar")
	typeInto(sam, `input[aria-label^="New task under"]`, "Sub one")
	check(waitJS(sam, `document.querySelectorAll('ul.tasks > li.task').length === 1`, 3*time.Second), "a subtask is typed straight in")
	press(kb.Escape)
	check(onTask("Sub one"), "Esc leaves the add bar for the subtask")
	press(kb.ArrowLeft)
	check(waitJS(sam, `!document.querySelector('.zoom-head')`, 3*time.Second) && onTask("C"), "← goes up and the focus is back on the task you came out of")

	// Details, and the focus coming back.
	press("e")
	check(waitJS(sam, `!!document.querySelector('.sheet input.sheet-title')`, 3*time.Second), "e opens the details")
	press(kb.Escape)
	check(waitJS(sam, `!document.querySelector('.sheet')`, 3*time.Second) && onTask("C"), "Esc closes them and the focus is back on the task")

	// Escape goes up a level, but only when nothing else is open.
	press(kb.ArrowRight)
	check(waitJS(sam, `!!document.querySelector('.zoom-head')`, 3*time.Second), "into C again")
	press(kb.Escape)
	check(waitJS(sam, `!document.querySelector('.zoom-head')`, 3*time.Second), "Esc goes up a level")
	press(kb.Escape)
	check(waitJS(sam, `!!document.querySelector('ul.tasks') && /^#\/l\/[0-9a-f-]{36}$/.test(location.hash)`, 2*time.Second), "and does nothing at the top of a list")

	// Delete, with an Undo.
	eval(sam, `[...document.querySelectorAll('li.task .task-main')].find(b => b.innerText.includes('A')).focus()`, nil)
	press(kb.Delete)
	check(waitJS(sam, `![...document.querySelectorAll('li.task .title')].some(t => t.textContent === 'A') && /Deleted/.test(document.querySelector('.toast')?.innerText ?? '')`, 3*time.Second), "Delete removes it and offers Undo")
	click(sam, `document.querySelector('.toast .link')`)
	check(waitJS(sam, `[...document.querySelectorAll('li.task .title')].some(t => t.textContent === 'A')`, 3*time.Second), "Undo brings it back")

	// Help.
	eval(sam, `document.body.focus()`, nil)
	press("?")
	check(waitJS(sam, `/Move between tasks/.test(document.querySelector('.sheet')?.innerText ?? '') && /Go up a level/.test(document.querySelector('.sheet')?.innerText ?? '')`, 3*time.Second), "? lists the keys for a task")
}
