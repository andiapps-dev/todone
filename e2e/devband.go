package main

import (
	"fmt"
	"os"
	"time"

	"github.com/chromedp/chromedp"
)

// The dev instance's band: on every screen, wherever one has scrolled to, covering nothing. The server marks the page
// when it is dev; here the same mark is put on by hand.
func devBandScenarios() {
	fmt.Println("the dev band (phone, then wide)")
	ctx, done := session(token)
	defer done()

	band := `getComputedStyle(document.body, '::after').content === '"DEV"'`
	// Whether a thing is on the screen with nothing over it, and wholly below the band.
	clear := func(sel string) string {
		return `(() => { const el = document.querySelector('` + sel + `'); if (!el) return false; const r = el.getBoundingClientRect(); const at = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2); return r.top >= 16 && r.height > 0 && (at === el || el.contains(at)) })()`
	}
	check(waitJS(ctx, `getComputedStyle(document.body, '::after').content === 'none'`, 3*time.Second), "the real one has no band")
	eval(ctx, `document.documentElement.dataset.env = 'dev'`, nil)
	check(waitJS(ctx, band, 3*time.Second), "marked as dev, the home page has it")
	typeInto(ctx, `input[aria-label="New list name"]`, "Dev checks")
	must(chromedp.Run(ctx, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "enter the list")
	for i := 1; i <= 20; i++ {
		typeInto(ctx, `input[aria-label="New task"]`, fmt.Sprintf("Thing %02d", i))
	}
	check(waitJS(ctx, band+` && `+clear(`button[aria-label="List options"]`), 4*time.Second), "a list has it, and its top buttons are below it and tappable")
	eval(ctx, `window.scrollTo(0, document.body.scrollHeight)`, nil)
	check(waitJS(ctx, `window.scrollY > 100 && `+band+` && `+clear(`button[aria-label="List options"]`), 4*time.Second), "scrolled to the bottom: still there, with the pinned bar below it")
	if path := os.Getenv("E2E_SHOT_DEV"); path != "" {
		var png []byte
		time.Sleep(700 * time.Millisecond)
		must(chromedp.Run(ctx, chromedp.CaptureScreenshot(&png)), "shot")
		_ = os.WriteFile(path, png, 0o600)
	}
	openTask(ctx, `document.querySelector('ul.tasks > li.task .task-main')`)
	check(waitJS(ctx, band+` && !!document.querySelector('.sheet') && `+clear(`.sheet-close`), 4*time.Second), "with details open over the page it shows, and their close button is below it")
	click(ctx, `document.querySelector('.sheet-close')`)

	must(chromedp.Run(ctx, chromedp.EmulateViewport(1280, 800)), "a computer-sized screen")
	check(waitJS(ctx, band+` && `+clear(`.sidebar .brand`), 4*time.Second), "on a computer the left nav starts below it")
}
