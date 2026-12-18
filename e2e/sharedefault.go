package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/chromedp/chromedp"
)

// shareDefaultScenarios: choose where shared things go, then share from the phone's share sheet and the browser
// extension against the real server. With a default list the thing is saved straight there (no picker); asked to
// ask, the picker appears with the default marked.
func shareDefaultScenarios() {
	fmt.Println("where shared things go (default list, or ask)")
	sam, closeSam := session(token)
	defer func() { closeSam() }()

	typeInto(sam, `input[aria-label="New list name"]`, "Quick inbox")
	must(chromedp.Run(sam, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "enter Quick inbox")
	check(waitJS(sam, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 8*time.Second), "the list reached the server")

	// Choose it in the app.
	eval(sam, `location.hash = '#/settings/sharing'`, nil)
	must(chromedp.Run(sam, chromedp.WaitVisible(`.share-pref`, chromedp.ByQuery)), "the setting is on the Settings page")
	check(waitJS(sam, `document.querySelector('input[aria-label="Ask me which list each time"]')?.checked === true`, 3*time.Second), "it starts as 'ask me each time'")
	// Shown as chosen before it has loaded, and disabled until then: a click meanwhile does nothing.
	check(waitJS(sam, `document.querySelector('input[aria-label="Save straight to a list"]')?.disabled === false`, 5*time.Second), "once loaded, it can be changed")
	click(sam, `document.querySelector('input[aria-label="Save straight to a list"]')`)
	must(chromedp.Run(sam, chromedp.WaitVisible(`select[aria-label="List for shared things"]`, chromedp.ByQuery)), "a list to choose")
	eval(sam, `(() => { const s = document.querySelector('select[aria-label="List for shared things"]'); const o = [...s.options].find(o => o.textContent === 'Quick inbox'); s.value = o.value; s.dispatchEvent(new Event('change', { bubbles: true })); })()`, nil)
	check(waitJS(sam, `document.querySelector('.share-pref')?.innerText.includes('Saved') && document.querySelector('select[aria-label="List for shared things"]')?.selectedOptions[0].textContent === 'Quick inbox'`, 4*time.Second), "choosing a list is saved")

	// The extension reads the same choice with its connection code.
	made := api("/api/tokens", map[string]any{"label": "default list test"})
	code := fmt.Sprint(made["token"])
	st, targets := bearer(code, "GET", "/api/capture/targets", nil)
	var quickID string
	for _, l := range targets["lists"].([]any) {
		if m := l.(map[string]any); m["name"] == "Quick inbox" {
			quickID = fmt.Sprint(m["id"])
		}
	}
	check(st == 200 && quickID != "" && targets["defaultList"] == quickID && targets["ask"] == false, "the extension sees the same default list (%v)", targets["defaultList"])
	st, _ = bearer(code, "PUT", "/api/settings/share", map[string]any{"listId": "", "ask": true})
	check(st == 401 || st == 403, "but a connection code cannot change it (%d)", st)

	// The phone's share sheet: straight into the list, no picker.
	must(chromedp.Run(sam, chromedp.Navigate(shareURL(map[string]string{"title": "Shared straight in", "url": "https://example.com/q?id=3&utm_source=share&utm_medium=android_app"})), chromedp.WaitVisible(`.share-done`, chromedp.ByQuery)), "share with a default list")
	check(waitJS(sam, `document.querySelector('.share-done h1')?.innerText === 'Saved to “Quick inbox”'`, 3*time.Second), "saved straight to the default list")
	check(waitJS(sam, `!document.querySelector('.share-pick')`, 1*time.Second), "without asking which list")
	check(waitJS(sam, `/switch back to the app you were in/.test(document.querySelector('.share-done')?.innerText ?? '')`, 4*time.Second), "and says what to do if the browser would not close the window")
	click(sam, `[...document.querySelectorAll('.share-done .btn')].find(b => b.innerText === 'Open it')`)
	check(waitJS(sam, `location.hash.includes('/t/') && document.querySelector('.sheet .link-open')?.getAttribute('href') === 'https://example.com/q?id=3'`, 5*time.Second), "'Open it' shows the task, whose link has the share tracking removed")

	// The extension popup: straight in too.
	pg := map[string]any{"title": "Saved by the extension", "url": "https://example.com/ext", "description": "From Chrome.", "selection": ""}
	ctx, closeP := popupPage(map[string]any{"server": base, "token": code}, "https://example.com/ext", "tab", pg)
	check(waitJS(ctx, `document.querySelector('.saved')?.innerText.includes('Saved to “Quick inbox” ✓')`, 6*time.Second), "the popup saves straight to the default list")
	check(waitJS(ctx, `!document.querySelector('#list')`, 1*time.Second), "without showing a picker")
	closeP()
	click(sam, `document.querySelector('.sheet-close')`)
	eval(sam, `location.hash = '#/l/`+quickID+`'`, nil)
	check(waitJS(sam, `['Shared straight in', 'Saved by the extension'].every(n => [...document.querySelectorAll('li.task .title')].some(t => t.textContent.trim() === n))`, 6*time.Second), "both are in the list")

	// Asking each time: the picker comes back, with the default marked first.
	eval(sam, `location.hash = '#/settings/sharing'`, nil)
	must(chromedp.Run(sam, chromedp.WaitVisible(`.share-pref`, chromedp.ByQuery)), "the setting again")
	check(waitJS(sam, `document.querySelector('input[aria-label="Ask me which list each time"]')?.disabled === false`, 5*time.Second), "the current choice has loaded")
	click(sam, `document.querySelector('input[aria-label="Ask me which list each time"]')`)
	check(waitJS(sam, `document.querySelector('.share-pref')?.innerText.includes('Saved')`, 4*time.Second), "switching back to asking is saved")
	must(chromedp.Run(sam, chromedp.Navigate(shareURL(map[string]string{"title": "Asked first", "url": "https://example.com/asked"})), chromedp.WaitVisible(`.share-card`, chromedp.ByQuery)), "share when asked to ask")
	check(waitJS(sam, `document.querySelector('.share-pick.default')?.innerText.includes('Quick inbox') && document.querySelector('.share-pick')?.innerText.includes('Quick inbox')`, 3*time.Second), "the picker appears with the default marked and first")
	check(waitJS(sam, `!document.querySelector('.share-always')`, 1*time.Second), "and does not nag to stop asking")
	ctx2, closeP2 := popupPage(map[string]any{"server": base, "token": code}, "https://example.com/ext2", "tab", map[string]any{"title": "Second page", "url": "https://example.com/ext2", "description": "", "selection": ""})
	defer closeP2()
	must(chromedp.Run(ctx2, chromedp.WaitVisible(`#list`, chromedp.ByQuery)), "the popup asks too")
	check(waitJS(ctx2, `document.querySelector('#list').selectedOptions[0].textContent === 'Quick inbox'`, 3*time.Second), "with the default already chosen")
	check(!strings.Contains(pageText(ctx2), "Saved to"), "and nothing saved until Save is pressed")
}
