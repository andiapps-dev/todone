package main

import (
	"fmt"
	"os"
	"time"

	"github.com/chromedp/chromedp"
)

// Choosing where to move a task, on a computer-sized window. Asked for: it starts where the task is, with the top one
// tap away. Reported: the box was too narrow. Layout and scrolling can only be checked in a real browser.
func moveScenarios() {
	fmt.Println("moving a task starts where it is (wide window)")
	ctx, done := wideSession(token)
	defer done()

	row := func(title string) string {
		return `[...document.querySelectorAll('li.task')].find(r => r.querySelector('.title')?.textContent === '` + title + `')`
	}
	typeInto(ctx, `input[aria-label="New list name"]`, "Long list")
	must(chromedp.Run(ctx, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "enter Long list")
	// Added newest first, so "Item 01" ends up at the bottom of a list far longer than the box.
	for i := 1; i <= 24; i++ {
		typeInto(ctx, `input[aria-label="New task"]`, fmt.Sprintf("Item %02d", i))
	}
	check(waitJS(ctx, `document.querySelectorAll('li.task').length === 24`, 6*time.Second), "a long list")
	click(ctx, row("Item 02")+`.querySelector('.row-more')`)
	click(ctx, `[...document.querySelectorAll('.action-list button')].find(b => b.innerText.trim() === 'Move…')`)
	check(waitJS(ctx, `document.querySelector('.sheet.popover.roomy')?.getBoundingClientRect().width >= 470`, 4*time.Second), "the pop-up widens for choosing where to move")
	check(waitJS(ctx, `(() => { const box = document.querySelector('.place-list'), at = box?.querySelector('.moving'); if (!at) return false; const b = box.getBoundingClientRect(), r = at.getBoundingClientRect(); return box.scrollHeight > box.clientHeight && box.scrollTop > 0 && r.top >= b.top && r.bottom <= b.bottom })()`, 4*time.Second), "scrolled to where the task is")
	check(waitJS(ctx, `(() => { const s = document.querySelector('.sheet').getBoundingClientRect(), t = document.querySelector('.place-first').getBoundingClientRect(); return t.top >= s.top && t.bottom <= s.bottom && t.top >= 0 && s.bottom <= window.innerHeight + 1 && s.right <= window.innerWidth })()`, 3*time.Second), "with the top of the list in view and the whole box on the screen")
	if path := os.Getenv("E2E_SHOT_MOVE"); path != "" {
		var png []byte
		time.Sleep(700 * time.Millisecond)
		must(chromedp.Run(ctx, chromedp.CaptureScreenshot(&png)), "shot")
		_ = os.WriteFile(path, png, 0o600)
	}
	click(ctx, `document.querySelector('.place-first')`)
	check(waitJS(ctx, `document.querySelector('ul.tasks > li.task .title')?.textContent === 'Item 02'`, 4*time.Second), "one tap puts it at the top")
}
