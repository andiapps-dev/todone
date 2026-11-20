package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/cdproto/serviceworker"
	"github.com/chromedp/chromedp"
)

// setReminder sets the reminder of the idx-th open task to `minutes` from now
// (negative = already due) by opening the task and driving the real input.
func setReminder(ctx context.Context, idx, minutes int) {
	click(ctx, fmt.Sprintf(`document.querySelectorAll('li.task .task-main')[%d]`, idx))
	must(chromedp.Run(ctx, chromedp.WaitVisible(`input[aria-label="Reminder time"]`, chromedp.ByQuery)), "reminder box")
	eval(ctx, fmt.Sprintf(`(() => {
		const el = document.querySelector('input[aria-label="Reminder time"]');
		const d = new Date(Date.now() + (%d) * 60000), p = n => String(n).padStart(2, '0');
		el.value = d.getFullYear() + '-' + p(d.getMonth() + 1) + '-' + p(d.getDate()) + 'T' + p(d.getHours()) + ':' + p(d.getMinutes());
		el.dispatchEvent(new Event('change', {bubbles: true}));
	})()`, minutes), nil)
	click(ctx, `document.querySelector('.sheet-close')`)
	waitJS(ctx, `!document.querySelector('.sheet')`, 3*time.Second)
}

func serverReminders() []map[string]any {
	pr := api("/api/sync/pull", map[string]any{"cursors": map[string]int{}})
	var out []map[string]any
	ents, _ := pr["entities"].([]any)
	for _, e := range ents {
		m := e.(map[string]any)
		if m["type"] == "reminder" {
			out = append(out, m)
		}
	}
	return out
}

func reminderScenarios() {
	sam, closeSam := session(token)
	defer closeSam()

	fmt.Println("reminders")
	typeInto(sam, `input[aria-label="New list name"]`, "Chores")
	must(chromedp.Run(sam, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "enter Chores")
	typeInto(sam, `input[aria-label="New task"]`, "Pay bill")
	typeInto(sam, `input[aria-label="New task"]`, "Call mom")
	check(waitJS(sam, `document.querySelectorAll('li.task').length === 2`, 4*time.Second), "a list with two tasks")
	var listHash string
	eval(sam, `location.hash`, &listHash)

	check(waitJS(sam, `!!document.querySelector('.bell') && document.querySelector('.bell b') === null`, 3*time.Second), "the bell shows no count when nothing is due")
	setReminder(sam, 0, -2)
	check(waitJS(sam, `!!document.querySelectorAll('li.task')[0].querySelector('.chip-s.bad')`, 4*time.Second), "a reminder that is already due is shown as due on the task")
	check(waitJS(sam, `document.querySelectorAll('li.task')[0].querySelector('.chips').innerText.includes('Today')`, 3*time.Second), "and says when, in words")
	check(waitJS(sam, `document.querySelector('.bell b')?.textContent === '1'`, 4*time.Second), "the bell counts it")

	click(sam, `document.querySelector('a.bell')`)
	must(chromedp.Run(sam, chromedp.WaitVisible(`ul.reminders li`, chromedp.ByQuery)), "open Reminders")
	check(strings.Contains(strings.ToLower(pageText(sam)), "due now") && strings.Contains(pageText(sam), "Pay bill") && strings.Contains(pageText(sam), "Chores"), "the Reminders view lists it under Due now, with its list")

	click(sam, `[...document.querySelectorAll('li.reminder .btn')].find(b => b.textContent.trim() === '10 min')`)
	check(waitJS(sam, `document.body.innerText.toLowerCase().includes('upcoming') && !document.body.innerText.toLowerCase().includes('due now')`, 4*time.Second), "Snooze 10 min moves it to Upcoming")
	check(waitJS(sam, `document.querySelector('.bell b') === null`, 4*time.Second), "and the bell clears")
	check(waitJS(sam, `!!document.querySelector('.sync-dot')`, 10*time.Second), "synced")
	rs := serverReminders()
	snoozed := false
	for _, r := range rs { // other scenarios may have left their own reminders; look for this one
		v, _ := r["fields"].(map[string]any)["remind_at"].(map[string]any)["value"].(string)
		if t, err := time.Parse(time.RFC3339, v); err == nil && time.Until(t) > 8*time.Minute && time.Until(t) < 12*time.Minute {
			snoozed = true
		}
	}
	check(snoozed, "the server holds the reminder, about 10 minutes from now")

	// Done from the list of reminders completes the task itself.
	eval(sam, fmt.Sprintf(`location.hash = %q`, listHash), nil)
	must(chromedp.Run(sam, chromedp.WaitVisible(`li.task`, chromedp.ByQuery)), "back to the list")
	setReminder(sam, 1, -3)
	check(waitJS(sam, `document.querySelector('.bell b')?.textContent === '1'`, 4*time.Second), "a second due reminder is counted")
	click(sam, `document.querySelector('a.bell')`)
	must(chromedp.Run(sam, chromedp.WaitVisible(`li.reminder.due`, chromedp.ByQuery)), "open Reminders again")
	click(sam, `document.querySelector('li.reminder.due .btn.primary')`)
	check(waitJS(sam, `document.body.innerText.includes('Marked done')`, 3*time.Second), "Done confirms with an Undo")
	check(waitJS(sam, `!document.body.innerText.includes('Call mom')`, 3*time.Second), "and the finished task leaves the reminders")

	// Offline: the reminders list is the fallback for phones that cannot schedule alerts on the device.
	fmt.Println("reminders offline")
	eval(sam, fmt.Sprintf(`location.hash = %q`, listHash), nil)
	must(chromedp.Run(sam, chromedp.WaitVisible(`li.task`, chromedp.ByQuery)), "list")
	offline(sam, true)
	setReminder(sam, 0, -1)
	click(sam, `document.querySelector('a.bell')`)
	must(chromedp.Run(sam, chromedp.WaitVisible(`ul.reminders li`, chromedp.ByQuery)), "Reminders offline")
	check(strings.Contains(pageText(sam), "Pay bill") && strings.Contains(strings.ToLower(pageText(sam)), "due now"), "a reminder set with no connection shows as due in the app")
	check(waitJS(sam, `/Offline/.test(document.querySelector('.pill')?.textContent)`, 8*time.Second), "while the app says it is offline")
	offline(sam, false)
	eval(sam, `window.dispatchEvent(new Event('online'))`, nil)
	check(waitJS(sam, `!!document.querySelector('.sync-dot')`, 15*time.Second), "it syncs when the connection returns")

	// Notification permission page.
	eval(sam, `location.hash = '#/notifications'`, nil)
	check(waitJS(sam, `document.body.innerText.includes('Get reminders as notifications') || document.body.innerText.includes('Not set up yet')`, 8*time.Second), "the Notifications screen explains the state of this device")

	// The service worker: deliver a real push message and inspect the notification it shows.
	fmt.Println("push notification handling")
	var regID string
	chromedp.ListenTarget(sam, func(ev any) {
		if e, ok := ev.(*serviceworker.EventWorkerRegistrationUpdated); ok {
			for _, r := range e.Registrations {
				if strings.HasPrefix(r.ScopeURL, base) {
					regID = string(r.RegistrationID)
				}
			}
		}
	})
	must(chromedp.Run(sam,
		chromedp.ActionFunc(func(c context.Context) error {
			return browser.GrantPermissions([]browser.PermissionType{browser.PermissionTypeNotifications}).WithOrigin(base).Do(c)
		}),
		serviceworker.Enable()), "grant notifications and watch workers")
	eval(sam, `navigator.serviceWorker.getRegistration().then(r => r && r.update())`, nil)
	check(waitStr(&regID, 8*time.Second), "the service worker is registered for the app")
	payload := `{"title":"Pay bill","body":"Chores","url":"/#/l/x","id":"6b3a2e2a-6d1c-4b1f-9d0e-0a3f5c7d9e11","tag":"reminder-1","snoozeLabel":"Snooze 10m"}`
	must(chromedp.Run(sam, serviceworker.DeliverPushMessage(base, serviceworker.RegistrationID(regID), payload)), "deliver a push")
	var shown []map[string]any
	waitNotification := func() bool {
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			must(chromedp.Run(sam, chromedp.Evaluate(
				`navigator.serviceWorker.ready.then(r => r.getNotifications()).then(ns => ns.map(n => ({title: n.title, body: n.body, requireInteraction: n.requireInteraction, actions: (n.actions || []).map(a => a.title)})))`,
				&shown, func(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) })), "list notifications")
			if len(shown) > 0 {
				return true
			}
			time.Sleep(200 * time.Millisecond)
		}
		return false
	}
	got := waitNotification()
	check(got, "a push message becomes a notification")
	if got {
		n := shown[0]
		acts := fmt.Sprint(n["actions"])
		check(n["title"] == "Pay bill" && n["body"] == "Chores", "with the task as its title and the list as its text")
		check(strings.Contains(acts, "Done") && strings.Contains(acts, "Snooze 10m"), "and Done and Snooze buttons (%s)", acts)
		check(n["requireInteraction"] == true, "and it stays until you act on it")
	}
}

func waitStr(p *string, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if *p != "" {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}
