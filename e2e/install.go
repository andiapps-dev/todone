package main

import (
	"fmt"
	"time"

	"github.com/chromedp/chromedp"
)

const (
	androidUA = "Mozilla/5.0 (Linux; Android 14; SM-S918B) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Mobile Safari/537.36"
	iosUA     = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Mobile/15E148 Safari/604.1"
)

func installScenarios() {
	fmt.Println("install prompt")

	// An ordinary desktop browser: nothing is offered until the browser itself offers to install.
	desk, closeDesk := session(token)
	check(waitJS(desk, `!!document.querySelector('ul.lists')`, 5*time.Second) && !waitJS(desk, `!!document.querySelector('.install-banner')`, time.Second), "a desktop browser shows no install banner")
	closeDesk()

	// Android: the real install button once the browser offers one.
	and, closeAnd := sessionAs(token, androidUA)
	check(waitJS(and, `!!document.querySelector('.install-banner')`, 5*time.Second), "Android shows the install banner")
	check(waitJS(and, `['Show me how', 'Install'].includes(document.querySelector('.install-banner .btn.primary')?.textContent.trim())`, 2*time.Second), "which offers the steps, or Install if the browser already has a prompt")
	eval(and, `(() => { const e = new Event('beforeinstallprompt', {cancelable: true}); e.prompt = () => { window.__prompted = true; return Promise.resolve(); }; e.userChoice = Promise.resolve({outcome: 'accepted'}); window.dispatchEvent(e); })()`, nil)
	check(waitJS(and, `document.querySelector('.install-banner .btn.primary')?.textContent.trim() === 'Install'`, 3*time.Second), "and becomes a real Install button when it does")
	click(and, `document.querySelector('.install-banner .btn.primary')`)
	check(waitJS(and, `window.__prompted === true`, 3*time.Second), "pressing it shows the browser's install dialog")
	check(waitJS(and, `!document.querySelector('.install-banner')`, 3*time.Second), "and the banner goes once installed")
	closeAnd()

	// "Not now" is remembered.
	and2, closeAnd2 := sessionAs(token, androidUA)
	check(waitJS(and2, `!!document.querySelector('.install-banner')`, 5*time.Second), "the banner is back on a fresh visit")
	click(and2, `[...document.querySelectorAll('.install-banner .btn')].find(b => b.textContent.trim() === 'Not now')`)
	check(waitJS(and2, `!document.querySelector('.install-banner')`, 2*time.Second), "Not now hides it")
	eval(and2, `location.reload()`, nil)
	must(chromedp.Run(and2, chromedp.WaitVisible(`ul.lists`, chromedp.ByQuery)), "reloaded")
	check(!waitJS(and2, `!!document.querySelector('.install-banner')`, 1500*time.Millisecond), "and stays hidden after a reload")
	click(and2, `document.querySelector('button[aria-label="Account"]')`)
	check(waitJS(and2, `[...document.querySelectorAll('[role=menuitem]')].length > 3 && ![...document.querySelectorAll('[role=menuitem]')].some(b => b.innerText === 'Install ToDone')`, 2*time.Second), "Install ToDone is no longer in the account menu")
	eval(and2, `location.hash = '#/notifications'`, nil)
	check(waitJS(and2, `!!document.querySelector('section[aria-label="Install ToDone"] button')`, 3*time.Second), "it is in Settings, under This device")
	closeAnd2()

	// iPhone: no install button exists, so the steps are shown.
	ios, closeIos := sessionAs(token, iosUA)
	check(waitJS(ios, `document.querySelector('.install-banner')?.innerText.includes('reminders only arrive once ToDone is on your Home Screen')`, 5*time.Second), "an iPhone is told reminders need the Home Screen")
	click(ios, `document.querySelector('.install-banner .btn.primary')`)
	check(waitJS(ios, `(() => { const t = document.querySelector('.install-steps')?.innerText ?? ''; return t.includes('Share button') && t.includes('Add to Home Screen'); })()`, 3*time.Second), "and shown the Share, Add to Home Screen steps")
	closeIos()
}
