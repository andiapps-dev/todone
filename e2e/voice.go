package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

// A pretend browser speech recognizer: headless Chrome has no microphone. It "hears" window.__say, or fails
// the way a browser does when the microphone is blocked (window.__mode = 'denied').
const fakeRecognizer = `(() => {
  window.__mode = 'ok';
  class Fake {
    start() {
      setTimeout(() => {
        if (window.__mode === 'denied') { this.onerror && this.onerror({ error: 'not-allowed' }); this.onend && this.onend(); return; }
        const r = Object.assign([{ transcript: window.__say || '' }], { isFinal: true });
        this.onresult && this.onresult({ resultIndex: 0, results: [r] });
        this.onend && this.onend();
      }, 60);
    }
    stop() {}
    abort() {}
  }
  window.SpeechRecognition = Fake;
  window.webkitSpeechRecognition = Fake;
})();`

// A browser with no speech recognition at all (Firefox, an iPhone Home Screen app).
const noRecognizer = `(() => { delete window.SpeechRecognition; delete window.webkitSpeechRecognition; })();`

func voiceSession(token, script string) (context.Context, func()) {
	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath("/usr/bin/google-chrome"), chromedp.Flag("no-sandbox", true), chromedp.Flag("headless", true),
		chromedp.WindowSize(420, 900))
	actx, c1 := chromedp.NewExecAllocator(context.Background(), opts...)
	ctx, c2 := chromedp.NewContext(actx)
	ctx, c3 := context.WithTimeout(ctx, 180*time.Second)
	must(chromedp.Run(ctx, network.Enable(), emulation.SetTimezoneOverride("America/New_York"),
		chromedp.ActionFunc(func(c context.Context) error {
			_, err := page.AddScriptToEvaluateOnNewDocument(script).Do(c)
			return err
		}),
		chromedp.ActionFunc(func(c context.Context) error {
			return network.SetCookie("todone_session", token).WithURL(base).WithHTTPOnly(true).Do(c)
		}),
		chromedp.Navigate(base+"/"), chromedp.WaitVisible(`form.composer input`, chromedp.ByQuery)), "open a signed-in session")
	return ctx, func() { c3(); c2(); c1() }
}

func openVoice(ctx context.Context) {
	click(ctx, `document.querySelector('button[aria-label="Add by voice"]')`)
	must(chromedp.Run(ctx, chromedp.WaitVisible(`.say`, chromedp.ByQuery)), "the voice panel")
}

func closeSheet(ctx context.Context) {
	click(ctx, `document.querySelector('.sheet-close')`)
	waitJS(ctx, `!document.querySelector('.sheet')`, 3*time.Second)
}

func voiceScenarios() {
	fmt.Println("adding by voice in the web app")

	// The page must be allowed to use the microphone at all: with `microphone=()` in the Permissions-Policy header the
	// browser refuses it however the person set the site permission ("The microphone is blocked").
	if res, err := http.Get(base + "/"); err == nil {
		pp := res.Header.Get("Permissions-Policy")
		res.Body.Close()
		check(strings.Contains(pp, "microphone=(self)") && !strings.Contains(pp, "microphone=()"), "the app is allowed to use the microphone (%s)", pp)
	}

	// ---------------------------------------------------------- speaking
	ctx, closeCtx := voiceSession(token, fakeRecognizer)
	defer closeCtx()
	typeInto(ctx, `input[aria-label="New list name"]`, "Pantry")
	must(chromedp.Run(ctx, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "enter Pantry")
	typeInto(ctx, `input[aria-label="New task"]`, "Costco")
	check(waitJS(ctx, `document.querySelectorAll('li.task').length === 1`, 3*time.Second), "a list with a task to put things under")
	backToLists(ctx)

	check(waitJS(ctx, `!!document.querySelector('button[aria-label="Add by voice"]')`, 3*time.Second), "the Lists screen has a microphone button")
	// Tapping the microphone button opens the panel AND starts listening: no second tap.
	eval(ctx, `window.__say = 'Add milk eggs and bread to pantry'`, nil)
	openVoice(ctx)
	ok := waitJS(ctx, `document.querySelector('.say-result')?.innerText.includes('Added 3 items (milk; eggs; bread) to Pantry.')`, 8*time.Second)
	if !ok {
		var panel string
		eval(ctx, `document.querySelector('.say')?.innerText ?? '(no panel)'`, &panel)
		fmt.Printf("  (debug) the panel says: %q\n", panel)
	}
	check(ok, "what was said, with no commas, becomes three tasks in the right list")
	closeSheet(ctx)
	click(ctx, `[...document.querySelectorAll('a.list-card')].find(a => a.innerText.includes('Pantry'))`)
	check(waitJS(ctx, `['milk','eggs','bread'].every(w => [...document.querySelectorAll('li.task .title')].some(t => t.textContent.trim() === w))`, 8*time.Second), "and they appear in the list")

	// from inside a list, a sentence with no destination goes to that list; one with a date gets a due date
	eval(ctx, `window.__say = 'Add call mom tomorrow at 9am'`, nil)
	openVoice(ctx)
	check(waitJS(ctx, `/Due \w{3} \w{3} \d+, reminder at 9:00 AM/.test(document.querySelector('.say-result')?.innerText ?? '')`, 8*time.Second), "a date and time are understood and spelled out")
	closeSheet(ctx)
	check(waitJS(ctx, `[...document.querySelectorAll('li.task')].some(li => li.innerText.includes('call mom') && li.querySelector('.chip-s'))`, 8*time.Second), "the task has its due date and reminder")

	// under a task
	eval(ctx, `window.__say = 'Add rice and beans to costco pantry'`, nil)
	openVoice(ctx)
	check(waitJS(ctx, `document.querySelector('.say-result')?.innerText.includes('Pantry › Costco')`, 8*time.Second), "a task in a list can be the destination (the items become its subtasks)")
	closeSheet(ctx)

	// ---------------------------------------------------------- not sure: review
	backToLists(ctx)
	eval(ctx, `window.__say = 'Add paint to the garage list'`, nil)
	openVoice(ctx)
	check(waitJS(ctx, `document.querySelector('.say-result.review')?.innerText.includes('Needs review') && document.querySelector('.say-result')?.innerText.includes('remind you in 5 minutes')`, 8*time.Second), "something it cannot place is filed for review, and says so")
	closeSheet(ctx)
	check(waitJS(ctx, `[...document.querySelectorAll('a.list-card .list-name')].some(n => n.textContent.includes('Needs review'))`, 8*time.Second), "a Needs review list appears")
	check(!waitJS(ctx, `[...document.querySelectorAll('a.list-card .list-name')].some(n => n.textContent.toLowerCase().includes('garage'))`, 1*time.Second), "and no list was invented from the mis-heard name")

	// ---------------------------------------------------------- the microphone is blocked
	eval(ctx, `window.__mode = 'denied'`, nil)
	openVoice(ctx) // starts listening by itself, so the refusal arrives without a tap
	// Not asked yet: it says to allow it when the browser asks.
	check(waitJS(ctx, `document.querySelector('.share-error')?.innerText.includes('Allow the microphone when the browser asks')`, 5*time.Second), "a microphone that has not been asked for yet says to allow it")
	// Really blocked in the browser: it says so, in plain words.
	must(chromedp.Run(ctx, chromedp.ActionFunc(func(c context.Context) error {
		return browser.SetPermission(&browser.PermissionDescriptor{Name: "microphone"}, browser.PermissionSettingDenied).WithOrigin(base).Do(c)
	})), "block the microphone in the browser")
	click(ctx, `document.querySelector('.mic-big')`)
	check(waitJS(ctx, `document.querySelector('.share-error')?.innerText.includes('microphone is blocked')`, 5*time.Second), "a blocked microphone is explained in plain words")
	must(chromedp.Run(ctx, chromedp.ActionFunc(func(c context.Context) error {
		return browser.SetPermission(&browser.PermissionDescriptor{Name: "microphone"}, browser.PermissionSettingGranted).WithOrigin(base).Do(c)
	})), "allow the microphone again")
	eval(ctx, `window.__mode = 'ok'`, nil)

	// ---------------------------------------------------------- offline: kept, then sent
	eval(ctx, `window.__say = 'Add flour to pantry'`, nil)
	offline(ctx, true)
	click(ctx, `document.querySelector('.mic-big')`)
	check(waitJS(ctx, `document.querySelector('.say-result.queued')?.innerText.includes('saved here') && document.body.innerText.includes('1 waiting to send')`, 8*time.Second), "with no connection the sentence is kept on the device")
	offline(ctx, false)
	closeSheet(ctx)
	click(ctx, `[...document.querySelectorAll('a.list-card')].find(a => a.innerText.includes('Pantry'))`)
	check(waitJS(ctx, `[...document.querySelectorAll('li.task .title')].some(t => t.textContent.trim() === 'flour')`, 20*time.Second), "and is sent by itself once the connection is back")

	// ---------------------------------------------------------- the launcher: straight to talking
	closeCtx()
	ctxL, closeL := voiceSession(token, fakeRecognizer+`window.__say = 'add eggs to pantry';`)
	defer closeL()
	must(chromedp.Run(ctxL, chromedp.Navigate(base+"/?voice=1"), chromedp.WaitVisible(`.say`, chromedp.ByQuery)), "open the voice launcher")
	check(waitJS(ctxL, `document.querySelector('.say-result')?.innerText.includes('Added “eggs” to Pantry.')`, 10*time.Second), "opening the voice launcher listens by itself and adds what was said, with no tap")
	check(waitJS(ctxL, `location.search === ''`, 2*time.Second), "and the address is tidied, so a reload does not start listening again")
	closeL()
	if res, err := http.Get(base + "/manifest.webmanifest"); err == nil {
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		check(strings.Contains(string(b), `"url": "/?voice=1"`) && strings.Contains(string(b), "Add by voice"), "the app icon's menu offers Add by voice")
	}

	// ---------------------------------------------------------- a browser that cannot listen
	closeCtx()
	ctx2, closeCtx2 := voiceSession(token, noRecognizer)
	defer closeCtx2()
	openVoice(ctx2)
	check(waitJS(ctx2, `!document.querySelector('.mic-big') && document.querySelector('.say-status')?.innerText.includes('cannot listen')`, 3*time.Second), "with no speech recognition it says so and offers typing")
	typeInto(ctx2, `.say-form input`, "add sugar to pantry")
	check(waitJS(ctx2, `document.querySelector('.say-result')?.innerText.includes('Added “sugar” to Pantry.')`, 8*time.Second), "the typed (or keyboard-dictated) sentence goes through the same pipeline")
}
