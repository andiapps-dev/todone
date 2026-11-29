package main

import (
	"fmt"
	"os"
	"time"

	"github.com/chromedp/chromedp"
)

// The dev instance's line: thin, on every screen, wherever one has scrolled to, moving and covering nothing. The server
// marks the page when it is dev; here the same mark is put on by hand.
func devBandScenarios() {
	fmt.Println("the dev line (phone, then wide)")
	ctx, done := session(token)
	defer done()

	line := `(() => { const s = getComputedStyle(document.body, '::after'); return s.position === 'fixed' && s.height === '2px' && s.top === '0px' && s.backgroundColor === 'rgb(220, 38, 38)' })()`
	// Whether a thing is on the screen with nothing over it.
	clear := func(sel string) string {
		return `(() => { const el = document.querySelector('` + sel + `'); if (!el) return false; const r = el.getBoundingClientRect(); const at = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2); return r.top >= 2 && r.height > 0 && (at === el || el.contains(at)) })()`
	}
	where := `document.querySelector('button[aria-label="List options"]').getBoundingClientRect().top`
	check(waitJS(ctx, `getComputedStyle(document.body, '::after').content === 'none'`, 3*time.Second), "the real one has no line")
	typeInto(ctx, `input[aria-label="New list name"]`, "Dev checks")
	must(chromedp.Run(ctx, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "enter the list")
	for i := 1; i <= 20; i++ {
		typeInto(ctx, `input[aria-label="New task"]`, fmt.Sprintf("Thing %02d", i))
	}
	eval(ctx, `window.scrollTo(0, 0)`, nil)
	eval(ctx, `window.__before = `+where, nil)
	eval(ctx, `document.documentElement.dataset.env = 'dev'`, nil)
	check(waitJS(ctx, line+` && `+where+` === window.__before && `+clear(`button[aria-label="List options"]`), 4*time.Second), "marked as dev, a thin red line is at the top and nothing has moved for it")
	eval(ctx, `window.scrollTo(0, document.body.scrollHeight)`, nil)
	check(waitJS(ctx, `window.scrollY > 100 && `+line+` && `+clear(`button[aria-label="List options"]`), 4*time.Second), "scrolled to the bottom it is still there, covering no button")
	if path := os.Getenv("E2E_SHOT_DEV"); path != "" {
		var png []byte
		time.Sleep(700 * time.Millisecond)
		must(chromedp.Run(ctx, chromedp.CaptureScreenshot(&png)), "shot")
		_ = os.WriteFile(path, png, 0o600)
	}
	openTask(ctx, `document.querySelector('ul.tasks > li.task .task-main')`)
	check(waitJS(ctx, line+` && !!document.querySelector('.sheet') && `+clear(`.sheet-close`), 4*time.Second), "it shows with details open too, and their close button works")
	click(ctx, `document.querySelector('.sheet-close')`)

	must(chromedp.Run(ctx, chromedp.EmulateViewport(1280, 800)), "a computer-sized screen")
	check(waitJS(ctx, line+` && `+clear(`.sidebar .brand`), 4*time.Second), "and on a computer")
}
