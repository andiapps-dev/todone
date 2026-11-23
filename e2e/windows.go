package main

import (
	"fmt"
	"time"

	"github.com/chromedp/chromedp"
)

// twoWindowsScenarios: signing out in one window while another window of the app is open on the same browser. The
// browser keeps each person's data in a local database that signing out deletes; a window that still holds it open
// used to block the delete, and the next load of the app then waited behind it for ever, on "Loading…".
func twoWindowsScenarios() {
	a, closeA := session(token)
	defer closeA()

	fmt.Println("two windows, one signs out")
	// A second window of the same browser (it shares the local database with the first).
	b, closeB := chromedp.NewContext(a)
	defer closeB()
	must(chromedp.Run(b, chromedp.Navigate(base+"/"), chromedp.WaitVisible(`form.composer input`, chromedp.ByQuery)), "open a second window")
	eval(b, `window.confirm = () => true`, nil)
	var dbName string
	eval(b, `'todone-' + JSON.parse(localStorage.getItem('todone.user')).id`, &dbName)

	// Sign out in the second window, as a person does.
	click(b, `document.querySelector('button[aria-label="Account"]')`)
	click(b, `[...document.querySelectorAll('[role="menuitem"]')].find(m => m.innerText.includes('Sign out'))`)
	check(waitJS(b, `!!document.querySelector('.gate a.btn.primary')`, 8*time.Second), "the second window is signed out")

	// What the next sign-in does first: open that person's local database again. It must not wait for ever.
	eval(b, fmt.Sprintf(`(() => { window.__opened = 'waiting'; const q = indexedDB.open(%q); q.onsuccess = () => { q.result.close(); window.__opened = 'opened'; }; q.onerror = () => { window.__opened = 'error'; }; })()`, dbName), nil)
	check(waitJS(b, `window.__opened === 'opened'`, 6*time.Second), "the local database can be opened again after signing out while another window was open")

	// The first window learns it was signed out, instead of carrying on with a database that has been removed.
	check(waitJS(a, `!!document.querySelector('.gate a.btn.primary')`, 6*time.Second), "the first window shows the sign-in page too")
}
