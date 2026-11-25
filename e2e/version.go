package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/chromedp/chromedp"
)

// setServerBuild makes the test server report a different build, as if it had just been redeployed (test-only hook).
func setServerBuild(id string) {
	res, err := http.Post(base+"/__test/build?id="+url.QueryEscape(id), "text/plain", nil)
	must(err, "set the server's build")
	res.Body.Close()
}

// realBuild is the build identity the app was really built with (build.json is served with the app).
func realBuild() string {
	res, err := http.Get(base + "/build.json")
	must(err, "fetch build.json")
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	var v struct {
		Build string `json:"build"`
	}
	_ = json.Unmarshal(b, &v)
	return v.Build
}

// versionScenarios: a page that is open when the server is updated underneath it. It must say so, in the middle of the
// screen and unmissably, refuse to be used, send nothing (the server refuses its writes too), keep what was done, and
// recover with a reload.
func versionScenarios() {
	fmt.Println("a page that is open when the server is updated")
	real := realBuild()
	check(real != "", "the app was built with an identity, served as build.json (%s)", real)
	sam, closeSam := session(token)
	defer closeSam()

	// A list to write in, made while everything matches.
	typeInto(sam, `input[aria-label="New list name"]`, "Before the update")
	must(chromedp.Run(sam, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "enter the list")
	typeInto(sam, `input[aria-label="New task"]`, "Sent before")
	check(waitJS(sam, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 10*time.Second), "everything is sent while the page matches the server")
	check(waitJS(sam, `!document.querySelector('.mismatch-card')`, time.Second), "and nothing is said")

	// The server is redeployed as a different build; the page open in this browser does not know. The task is typed
	// first and the build changed before it is sent (an edit waits a moment): the other way round, any background sync
	// could put the dialog up in the middle of the typing, and then there would be no task to keep.
	typeInto(sam, `input[aria-label="New task"]`, "Written by an old page")
	setServerBuild("changed-" + real)

	check(waitJS(sam, `!!document.querySelector('.mismatch-card[role="alertdialog"]')`, 15*time.Second), "the page says so as soon as it is told")
	var text string
	eval(sam, `document.querySelector('.mismatch-card').innerText`, &text)
	check(strings.Contains(text, "ToDone has been rebuilt") && strings.Contains(text, "could save things the wrong way round") && strings.Contains(text, "Reload now"), "in plain words, with the way out (%q)", strings.ReplaceAll(text, "\n", " / "))
	var centred bool
	eval(sam, `(() => { const r = document.querySelector('.mismatch-card').getBoundingClientRect(); return Math.abs((r.left + r.right) / 2 - innerWidth / 2) < 4 && Math.abs((r.top + r.bottom) / 2 - innerHeight / 2) < innerHeight * 0.2 && r.width > 280 && r.bottom <= innerHeight && r.top >= 0 })()`, &centred)
	check(centred, "in the middle of the screen, whole")
	var covers bool
	eval(sam, `(() => { const at = (x, y) => document.elementFromPoint(x, y)?.closest('.mismatch-scrim') !== null; return at(5, 5) && at(innerWidth - 5, innerHeight - 5) && at(innerWidth / 2, innerHeight - 30) })()`, &covers)
	check(covers, "over everything, including the add bar")
	check(waitJS(sam, `document.querySelector('.shell').hasAttribute('inert')`, 2*time.Second), "with the page behind switched off")

	must(chromedp.Run(sam, chromedp.KeyEvent("\x1b")), "press Escape")
	time.Sleep(300 * time.Millisecond)
	check(waitJS(sam, `!!document.querySelector('.mismatch-card')`, time.Second), "Escape does not dismiss it")

	// What the old page wrote never reached the server (it refused: 426), and the page stopped trying.
	time.Sleep(2 * time.Second)
	titles := serverTitles()
	has := func(t string) bool {
		for _, x := range titles {
			if x == t {
				return true
			}
		}
		return false
	}
	check(has("Sent before") && !has("Written by an old page"), "the server holds what was sent before, and not what the old page tried to write (%v)", titles)
	check(waitJS(sam, `document.querySelector('.sync-dot')?.getAttribute('data-pending') !== '0'`, 3*time.Second), "which the page still holds, waiting to be sent")

	// Reload while the server still says a different build: the browser serves the same old files, so it tells the
	// person, and offers to clear them.
	click(sam, `[...document.querySelectorAll('.mismatch-card button')].find(b => b.innerText.includes('Reload now'))`)
	check(waitJS(sam, `!!document.querySelector('.mismatch-card') && document.querySelector('.mismatch-card').innerText.includes('keeping the old app files')`, 30*time.Second), "if reloading does not help, it says the browser is keeping the old files")
	var buttons string
	eval(sam, `[...document.querySelectorAll('.mismatch-card button')].map(b => b.innerText.trim()).join(' | ')`, &buttons)
	check(buttons == "Clear the app files and reload | Just reload", "and offers to clear them (%s)", buttons)

	// The server is now the build this page was made for: clearing the files and reloading starts clean, and the page
	// sends what it was holding.
	setServerBuild(real)
	click(sam, `[...document.querySelectorAll('.mismatch-card button')].find(b => b.innerText.includes('Clear the app files'))`)
	check(waitJS(sam, `!document.querySelector('.mismatch-card') && !!document.querySelector('ul.lists, input[aria-label="New task"]')`, 30*time.Second), "after clearing, the page loads clean and says nothing")
	check(waitJS(sam, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 30*time.Second), "and sends what it had been holding")
	titles = serverTitles()
	check(has("Written by an old page"), "so the work done on the old page is not lost (%v)", titles)
	fmt.Println()
}
