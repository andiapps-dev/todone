package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/chromedp/chromedp"
)

// A reminder on an item under another task, sent by the real scheduler, and the link it carries opened the way a
// tapped notification opens it. Reported: it showed the list instead of the item.
func tapLinkScenarios() {
	tokenKim := os.Getenv("E2E_TOKEN_KIM")
	if tokenKim == "" {
		fmt.Println("(no E2E_TOKEN_KIM: skipping the notification link scenarios)")
		return
	}
	kim, closeKim := session(tokenKim) // her notification settings are left alone by the other scenarios
	defer closeKim()

	fmt.Println("following a reminder's notification")
	typeInto(kim, `input[aria-label="New list name"]`, "Health")
	must(chromedp.Run(kim, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "enter Health")
	typeInto(kim, `input[aria-label="New task"]`, "MRI")
	check(waitJS(kim, `[...document.querySelectorAll('li.task .title')].some(t => t.textContent === 'MRI')`, 4*time.Second), "a task for the MRI")
	zoomTask(kim, `[...document.querySelectorAll('li.task .task-main')].find(b => b.innerText.includes('MRI'))`)
	typeInto(kim, `input[aria-label^="New task under"]`, "Call the imaging centre")
	check(waitJS(kim, `document.querySelectorAll('li.task').length === 1`, 4*time.Second), "with an item under it")
	setReminderOn(kim, `[...document.querySelectorAll('li.task .task-main')].find(b => b.innerText.includes('Call the imaging'))`, 3)
	check(waitJS(kim, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 10*time.Second), "and a reminder on it, sent to the server")

	// The scheduler, run as if the reminder's moment had come.
	res, err := http.Post(base+"/__test/pass?now="+time.Now().Add(4*time.Minute).UTC().Format(time.RFC3339), "application/json", nil)
	must(err, "run the scheduler")
	defer res.Body.Close()
	var pass struct {
		Sent []struct{ User, Title, URL string }
	}
	must(json.NewDecoder(res.Body).Decode(&pass), "read what was sent")
	url := ""
	for _, n := range pass.Sent {
		if n.Title == "Call the imaging centre" {
			url = n.URL
		}
	}
	check(url != "", "the reminder is notified, with a link (%s)", url)
	if url == "" {
		return
	}

	arrived := `document.querySelector('.sheet .sheet-title')?.value === 'Call the imaging centre' && document.querySelector('.zoom-title')?.innerText === 'MRI'`
	// The app closed: the link opens it.
	must(chromedp.Run(kim, chromedp.Navigate("about:blank")), "close the app")
	must(chromedp.Run(kim, chromedp.Navigate(base+url)), "open the notification's link")
	check(waitJS(kim, arrived, 10*time.Second), "opening it from closed lands on the item, ready to act on, under its task")
	// The app open somewhere else: the window is taken to the link.
	click(kim, `document.querySelector('.sheet-close')`)
	eval(kim, `location.hash = '#/today'`, nil)
	check(waitJS(kim, `!document.querySelector('.sheet') && location.hash === '#/today'`, 4*time.Second), "elsewhere in the app")
	eval(kim, fmt.Sprintf(`location.hash = %q`, url[1:]), nil)
	check(waitJS(kim, arrived, 8*time.Second), "an open app taken to the link lands on the item too")
}
