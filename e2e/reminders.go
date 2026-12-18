package main

import (
	"context"
	"fmt"
	"os"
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
	setReminderOn(ctx, fmt.Sprintf(`document.querySelectorAll('li.task .task-main')[%d]`, idx), minutes)
}

// setReminderOn does the same for the task whose row is found by the given script (a task can be asked for by its
// title, which does not depend on where new tasks are put).
func setReminderOn(ctx context.Context, taskMain string, minutes int) {
	openTask(ctx, taskMain)
	openCustom(ctx)
	setReminderTime(ctx, minutes)
	click(ctx, `document.querySelector('.sheet-close')`)
	waitJS(ctx, `!document.querySelector('.sheet')`, 3*time.Second)
}

// setReminderTime sets, in the open picker, a reminder `minutes` from now. The picker refuses a time that has passed,
// so "already due" (zero or less) is the current minute; if that minute turns over part way, it is tried again.
func setReminderTime(ctx context.Context, minutes int) {
	for range 3 {
		var t []int
		var day string
		eval(ctx, fmt.Sprintf(`(() => { const d = new Date(Date.now() + %d * 60000); return [d.getHours(), d.getMinutes()] })()`, max(minutes, 0)), &t)
		eval(ctx, fmt.Sprintf(`(() => { const d = new Date(Date.now() + %d * 60000), p = n => String(n).padStart(2, '0'); return d.getFullYear() + '-' + p(d.getMonth() + 1) + '-' + p(d.getDate()) })()`, max(minutes, 0)), &day)
		var there bool
		eval(ctx, fmt.Sprintf(`!!document.querySelector('.rem-picker [data-day="%s"]')`, day), &there)
		if !there {
			click(ctx, `document.querySelector('.rem-picker [aria-label="Next month"]')`)
		}
		click(ctx, fmt.Sprintf(`document.querySelector('.rem-picker [data-day="%s"]')`, day))
		pickTime(ctx, ".rem-picker", t[0], t[1])
		var ready bool
		eval(ctx, `!document.querySelector('.rem-picker .rem-set').disabled`, &ready)
		if ready {
			click(ctx, `document.querySelector('.rem-picker .rem-set')`)
			return
		}
	}
	fmt.Println("FATAL: could not set a reminder")
	os.Exit(2)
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

// dueWait is how long a check may take to see an already-due reminder as due. "Already due" is the current minute, and
// the app looks at the clock every 30 seconds, so just after the minute turns it has not caught up yet.
const dueWait = 35 * time.Second

func reminderScenarios() {
	sam, closeSam := session(token)
	defer closeSam()

	fmt.Println("reminders")
	typeInto(sam, `input[aria-label="New list name"]`, "Chores")
	must(chromedp.Run(sam, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "enter Chores")
	// New tasks go to the top, so Call mom first leaves the list reading Pay bill, Call mom.
	typeInto(sam, `input[aria-label="New task"]`, "Call mom")
	typeInto(sam, `input[aria-label="New task"]`, "Pay bill")
	check(waitJS(sam, `document.querySelectorAll('li.task').length === 2`, 4*time.Second), "a list with two tasks")
	var listHash string
	eval(sam, `location.hash`, &listHash)

	check(waitJS(sam, `!!document.querySelector('.bell') && document.querySelector('.bell b') === null`, 3*time.Second), "the bell shows no count when nothing is due")
	setReminder(sam, 0, -2)
	check(waitJS(sam, `!!document.querySelectorAll('li.task')[0].querySelector('.chip-s.bad')`, dueWait), "a reminder that is already due is shown as due on the task")
	check(waitJS(sam, `document.querySelectorAll('li.task')[0].querySelector('.chips').innerText.includes('Today')`, 3*time.Second), "and says when, in words")
	check(waitJS(sam, `document.querySelector('.bell b')?.textContent === '1'`, dueWait), "the bell counts it")

	click(sam, `document.querySelector('a.bell')`)
	must(chromedp.Run(sam, chromedp.WaitVisible(`li.reminder`, chromedp.ByQuery)), "open Reminders")
	check(strings.Contains(strings.ToLower(pageText(sam)), "due now") && strings.Contains(pageText(sam), "Pay bill") && strings.Contains(pageText(sam), "Chores"), "the Reminders view lists it under Due now, with its list")

	click(sam, `[...document.querySelectorAll('li.reminder .btn')].find(b => b.textContent.trim() === '10 min')`)
	check(waitJS(sam, `!document.querySelector('li.reminder.due')`, 4*time.Second), "Snooze 10 min takes it off Due now")
	eval(sam, `location.hash = '#/reminders/upcoming'`, nil)
	check(waitJS(sam, `[...document.querySelectorAll('li.reminder')].some(li => li.innerText.includes('Pay bill'))`, 4*time.Second), "and it appears under Upcoming")
	check(waitJS(sam, `document.querySelector('.bell b') === null`, 4*time.Second), "and the bell clears")
	check(waitJS(sam, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 10*time.Second), "synced")
	rs := serverReminders()
	snoozed := false
	for _, r := range rs { // other scenarios may have left their own reminders; look for this one
		v, _ := r["fields"].(map[string]any)["remind_at"].(map[string]any)["value"].(string)
		if t, err := time.Parse(time.RFC3339, v); err == nil && time.Until(t) > 8*time.Minute && time.Until(t) < 12*time.Minute {
			snoozed = true
		}
	}
	check(snoozed, "the server holds the reminder, about 10 minutes from now")

	// Ticking in the list of reminders completes the task itself.
	eval(sam, fmt.Sprintf(`location.hash = %q`, listHash), nil)
	must(chromedp.Run(sam, chromedp.WaitVisible(`li.task`, chromedp.ByQuery)), "back to the list")
	setReminder(sam, 1, -3)
	check(waitJS(sam, `document.querySelector('.bell b')?.textContent === '1'`, dueWait), "a second due reminder is counted")
	click(sam, `document.querySelector('a.bell')`)
	must(chromedp.Run(sam, chromedp.WaitVisible(`li.reminder.due`, chromedp.ByQuery)), "open Reminders again")
	click(sam, `document.querySelector('li.reminder.due input.check')`)
	check(waitJS(sam, `document.body.innerText.includes('Marked done')`, 3*time.Second), "Done confirms with an Undo")
	check(waitJS(sam, `!document.body.innerText.includes('Call mom')`, 3*time.Second), "and the finished task leaves the reminders")

	// Several reminders, presets, repeat, acknowledge, the three tabs and preferences.
	fmt.Println("advanced reminders")
	eval(sam, fmt.Sprintf(`location.hash = %q`, listHash), nil)
	must(chromedp.Run(sam, chromedp.WaitVisible(`li.task`, chromedp.ByQuery)), "back to the list for presets")
	openTask(sam, `[...document.querySelectorAll('li.task .task-main')].find(b => b.innerText.includes('Pay bill'))`)
	check(waitJS(sam, `!document.querySelector('.when-head') && document.querySelectorAll('.rem-row').length === 1 && !document.querySelector('.rem-picker')`, 3*time.Second), "the reminders are on view without opening anything, and the picker is folded away")
	must(chromedp.Run(sam, chromedp.WaitVisible(`.rem-section`, chromedp.ByQuery)), "task sheet with reminders")
	// add sets one in the popup for the 10th of next month at one of the chip times, with whatever repeat is chosen.
	add := func(clock int) {
		openCustom(sam)
		click(sam, `document.querySelector('.rem-picker [aria-label="Next month"]')`)
		click(sam, `document.querySelector('.rem-picker .cal-day[data-day$="-10"]')`)
		click(sam, fmt.Sprintf(`document.querySelectorAll('.rem-picker .time-chips .chip-btn')[%d]`, clock))
		click(sam, `document.querySelector('.rem-picker .rem-set')`)
	}
	repeatEach := func(how string) {
		openCustom(sam)
		unfold(sam, "repeat")
		setSelect(sam, `select[aria-label="Repeat this reminder"]`, how)
	}
	day := func(group, name string) {
		click(sam, fmt.Sprintf(`[...document.querySelectorAll('[aria-label="%s"] .day')].find(b => b.textContent === %q)`, group, name))
	}
	add(0)
	openRemind(sam)
	click(sam, whenItem("In 1 hour"))
	repeatEach("daily")
	add(1)
	check(waitJS(sam, `document.querySelectorAll('.rem-row').length === 4`, 4*time.Second), "a task can have several reminders (the snoozed one and three new ones)")
	check(waitJS(sam, `[...document.querySelectorAll('.rem-row')].some(li => li.innerText.includes('every day'))`, 3*time.Second), "one of them repeats every day")
	// Weekly on chosen weekdays, and monthly on chosen days of the month.
	repeatEach("weekly")
	check(waitJS(sam, `!!document.querySelector('[aria-label="Days of the week"]')`, 3*time.Second), "choosing weekly offers the days of the week")
	day("Days of the week", "Mon")
	day("Days of the week", "Wed")
	add(1)
	check(waitJS(sam, `[...document.querySelectorAll('.rem-row')].some(li => li.innerText.includes('every Mon, Wed'))`, 4*time.Second), "a weekly reminder shows the days it repeats on")
	repeatEach("monthly")
	check(waitJS(sam, `!!document.querySelector('[aria-label="Days of the month"]') && !document.querySelector('[aria-label="Days of the week"]')`, 3*time.Second), "choosing monthly offers the days of the month instead")
	day("Days of the month", "1")
	day("Days of the month", "15")
	day("Days of the month", "Last day")
	add(2)
	check(waitJS(sam, `[...document.querySelectorAll('.rem-row')].some(li => li.innerText.includes('monthly on the 1st, 15th and last day'))`, 4*time.Second), "a monthly reminder shows its days, including the last day")
	// Time zone choice for a repeating reminder.
	repeatEach("daily")
	check(waitJS(sam, `!!document.querySelector('select[aria-label="Time zone for this reminder"]')`, 3*time.Second), "a repeating reminder offers a time zone choice")
	check(waitJS(sam, `document.querySelector('select[aria-label="Time zone for this reminder"]').value === 'follow'`, 2*time.Second), "which follows the person's zone by default")
	setSelect(sam, `select[aria-label="Time zone for this reminder"]`, "fixed")
	add(3)
	check(waitJS(sam, `[...document.querySelectorAll('.rem-row')].some(li => li.innerText.includes('every day') && li.innerText.includes('stays on'))`, 4*time.Second), "a reminder tied to a zone says which")
	check(waitJS(sam, `[...document.querySelectorAll('.rem-row')].filter(li => li.innerText.includes('every Mon, Wed')).every(li => !li.innerText.includes('stays on'))`, 2*time.Second), "while a following one does not")
	pickDue(sam, "2020-01-02")
	click(sam, `document.querySelector('.sheet-close')`)
	check(waitJS(sam, `document.querySelectorAll('li.task')[0].querySelector('.chips').innerText.includes('+6')`, 4*time.Second), "the task row says it has more than one reminder")

	eval(sam, `location.hash = '#/reminders/upcoming'`, nil)
	check(waitJS(sam, `document.querySelectorAll('li.reminder').length >= 3 && !!document.querySelector('h2.section')`, 4*time.Second), "the Upcoming screen lists them grouped by day")
	eval(sam, `location.hash = '#/reminders/overdue'`, nil)
	check(waitJS(sam, `[...document.querySelectorAll('ul.results .title')].some(t => t.textContent === 'Pay bill')`, 4*time.Second), "the Overdue screen lists a task whose due date has passed")

	eval(sam, fmt.Sprintf(`location.hash = %q`, listHash), nil)
	must(chromedp.Run(sam, chromedp.WaitVisible(`li.task`, chromedp.ByQuery)), "list again")
	typeInto(sam, `input[aria-label="New task"]`, "Water plants")
	check(waitJS(sam, `[...document.querySelectorAll('li.task .title')].some(t => t.textContent === 'Water plants')`, 3*time.Second), "a new task")
	openTask(sam, `[...document.querySelectorAll('li.task .task-main')].find(b => b.innerText.includes('Water plants'))`)
	openCustom(sam)
	setReminderTime(sam, 0)
	click(sam, `document.querySelector('.sheet-close')`)
	eval(sam, `location.hash = '#/reminders'`, nil)
	must(chromedp.Run(sam, chromedp.WaitVisible(`li.reminder.due`, chromedp.ByQuery)), "a due reminder")
	var before int
	eval(sam, `document.querySelectorAll('li.reminder.due').length`, &before)
	click(sam, `[...document.querySelectorAll('li.reminder.due')].find(li => li.innerText.includes('Water plants')).querySelector('.rem-actions .btn:first-child')`)
	check(waitJS(sam, fmt.Sprintf(`document.querySelectorAll('li.reminder.due').length === %d && !document.querySelector('li.reminder.due')?.innerText.includes('Water plants')`, before-1), 4*time.Second), "Got it acknowledges a reminder without finishing the task")
	eval(sam, fmt.Sprintf(`location.hash = %q`, listHash), nil)
	check(waitJS(sam, `[...document.querySelectorAll('li.task')].some(li => li.innerText.includes('Water plants') && !li.classList.contains('done'))`, 4*time.Second), "the task is still open")

	eval(sam, `location.hash = '#/settings'`, nil)
	check(waitJS(sam, `/Time zone:\s*\S+/.test(document.body.innerText) && !document.body.innerText.includes('not reported yet')`, 6*time.Second), "the app has told the server which time zone this device is in")
	must(chromedp.Run(sam, chromedp.WaitVisible(`section[aria-label="Your day"] input[type=checkbox]`, chromedp.ByQuery)), "preferences load")
	click(sam, `[...document.querySelectorAll('section[aria-label="Your day"] label')].find(l => l.innerText.includes('Quiet hours')).querySelector('input')`)
	check(waitJS(sam, `!!document.querySelector('button[aria-label^="Quiet hours start"]') && document.querySelector('section[aria-label="Your day"]').innerText.includes('Saved')`, 5*time.Second), "turning on quiet hours shows the times and saves")
	setSelect(sam, `select[aria-label="Snooze length"]`, "30")
	check(waitJS(sam, `document.querySelector('select[aria-label="Snooze length"]').value === '30'`, 3*time.Second), "snooze length can be changed")
	eval(sam, `location.reload()`, nil)
	must(chromedp.Run(sam, chromedp.WaitVisible(`select[aria-label="Snooze length"]`, chromedp.ByQuery)), "preferences after reload")
	check(waitJS(sam, `document.querySelector('select[aria-label="Snooze length"]').value === '30' && !!document.querySelector('button[aria-label^="Quiet hours start"]')`, 5*time.Second), "and they are remembered by the server")

	// Offline: the reminders list is the fallback for phones that cannot schedule alerts on the device.
	fmt.Println("reminders offline")
	eval(sam, fmt.Sprintf(`location.hash = %q`, listHash), nil)
	must(chromedp.Run(sam, chromedp.WaitVisible(`li.task`, chromedp.ByQuery)), "list")
	// A task of its own: the same time is never set twice on one task, so "Pay bill", which already has one for this minute, would refuse.
	typeInto(sam, `input[aria-label="New task"]`, "Offline bill")
	check(waitJS(sam, `[...document.querySelectorAll('li.task .title')].some(t => t.textContent === 'Offline bill')`, 3*time.Second), "a task to remind about with no connection")
	offline(sam, true)
	setReminderOn(sam, `[...document.querySelectorAll('li.task .task-main')].find(b => b.innerText.includes('Offline bill'))`, -1)
	click(sam, `document.querySelector('a.bell')`)
	must(chromedp.Run(sam, chromedp.WaitVisible(`li.reminder`, chromedp.ByQuery)), "Reminders offline")
	check(strings.Contains(pageText(sam), "Offline bill") && waitJS(sam, `!!document.querySelector('li.reminder.due')`, dueWait), "a reminder set with no connection shows as due in the app")
	check(waitJS(sam, `/Offline/.test(document.querySelector('.pill')?.textContent)`, 8*time.Second), "while the app says it is offline")
	offline(sam, false)
	eval(sam, `window.dispatchEvent(new Event('online'))`, nil)
	check(waitJS(sam, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 15*time.Second), "it syncs when the connection returns")

	// Notification permission page.
	eval(sam, `location.hash = '#/notifications'`, nil)
	check(waitJS(sam, `document.body.innerText.includes('Get reminders as notifications') || document.body.innerText.includes('Not set up yet')`, 8*time.Second), "Settings explains the state of this device")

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
