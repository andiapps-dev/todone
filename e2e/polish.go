package main

import (
	"fmt"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
)

// Things only a real browser can tell: whether a label is cut off, a menu item wraps, or something shows through under
// a bar. All of these were seen in screenshots.
func polishScenarios() {
	fmt.Println("layout details on a phone and a computer")
	ctx, done := session(token)
	defer done()

	size := func(w, h int64, mobile bool) {
		must(chromedp.Run(ctx, emulation.SetDeviceMetricsOverride(w, h, 1, mobile)), "screen size")
		time.Sleep(300 * time.Millisecond)
	}
	visible := func(sel string) {
		must(chromedp.Run(ctx, chromedp.WaitVisible(sel, chromedp.ByQuery)), sel)
	}
	size(360, 740, true) // a small phone

	typeInto(ctx, `input[aria-label="New list name"]`, "Polish")
	visible(`input[aria-label="New task"]`)
	typeInto(ctx, `input[aria-label="New task"]`, "A second task")
	typeInto(ctx, `input[aria-label="New task"]`, "Plan the offsite for the whole team next spring")
	row := `[...document.querySelectorAll('li.task .task-main')].find(b => b.innerText.includes('Plan the offsite'))`
	check(waitJS(ctx, `document.querySelectorAll('li.task').length === 2`, 6*time.Second), "two tasks")

	menuItem(ctx, "Add categories")
	typeInto(ctx, `input[aria-label="New category"]`, "Events")
	check(waitJS(ctx, `[...document.querySelectorAll('.sheet input')].some(i => i.value === 'Events')`, 4*time.Second), "a category, so the select bar offers one")
	click(ctx, `document.querySelector('.sheet-close')`)

	menuItem(ctx, "Select tasks")
	click(ctx, row)
	visible(`.select-bar .sb-btn span`)
	check(waitJS(ctx, `(() => { const s = [...document.querySelectorAll('.select-bar .sb-btn span')]; return s.some(x => x.textContent === 'Category') && s.every(x => x.scrollWidth <= x.clientWidth) })()`, 3*time.Second), "every word in the select bar is whole")
	check(waitJS(ctx, `document.querySelector('.select-bar .sb-actions').scrollWidth <= window.innerWidth`, 2*time.Second), "and the bar still fits the screen")
	click(ctx, `document.querySelector('[aria-label="Cancel selecting"]')`)

	openTask(ctx, row)
	visible(`.sheet-foot`)
	check(waitJS(ctx, `(() => { const body = document.querySelector('.sheet-body'), foot = document.querySelector('.sheet-foot'); return body.scrollHeight > body.clientHeight && Math.abs(body.getBoundingClientRect().bottom - foot.getBoundingClientRect().bottom) < 1.5 })()`, 3*time.Second), "nothing shows under the bar at the foot of a task's details")
	check(waitJS(ctx, `(() => { const s = document.querySelector('select[aria-label="Repeat"]'); return s.disabled && getComputedStyle(s).appearance === 'none' })()`, 3*time.Second), "a choice that cannot be made yet has no arrow")
	click(ctx, `document.querySelector('.sheet-close')`)

	zoomTask(ctx, row)
	visible(`input[aria-label^="New task under"]`)
	check(waitJS(ctx, `(() => { const i = document.querySelector('input[aria-label^="New task under"]'); const c = document.createElement('canvas').getContext('2d'); c.font = getComputedStyle(i).font; const s = getComputedStyle(i); return c.measureText(i.placeholder).width <= i.clientWidth - parseFloat(s.paddingLeft) - parseFloat(s.paddingRight) })()`, 3*time.Second), "the add bar's hint is not cut off")

	size(1280, 800, false)
	eval(ctx, `location.hash = location.hash.replace(/\/z\/.*/, '')`, nil)
	visible(`button[aria-label="List options"]`)
	click(ctx, `document.querySelector('button[aria-label="List options"]')`)
	visible(`.menu [role^=menuitem]`)
	// A wrapped label is no taller than the row's minimum height, so count the lines of text themselves.
	check(waitJS(ctx, `(() => { const lines = (b) => new Set([...b.childNodes].filter((n) => n.nodeType === 3 && n.textContent.trim()).flatMap((n) => { const r = document.createRange(); r.selectNodeContents(n); return [...r.getClientRects()].map((x) => Math.round(x.top)) })).size; const b = [...document.querySelectorAll('.menu [role^=menuitem]')]; return b.some((x) => x.textContent.includes('Group by category')) && b.every((x) => lines(x) <= 1) })()`, 3*time.Second), "no menu item wraps onto two lines on a computer")
}
