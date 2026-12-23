// Command e2e drives the real ToDone PWA in headless Chrome against the real
// server and database. It checks the things that only a browser can prove:
// the app shell loading with no network, offline edits surviving a reload and
// syncing on reconnect, drag-to-reorder, and bulk check with undo.
//
//	./e2e.sh        (builds the app, starts Postgres + the server, runs this)
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

var (
	base   = os.Getenv("E2E_BASE")
	token  = os.Getenv("E2E_TOKEN")
	failed int
)

func check(ok bool, format string, a ...any) {
	if ok {
		fmt.Printf("  ✓ %s\n", fmt.Sprintf(format, a...))
		return
	}
	failed++
	fmt.Printf("  ✗ %s\n", fmt.Sprintf(format, a...))
}

func must(err error, what string) {
	if err != nil {
		fmt.Printf("FATAL: %s: %v\n", what, err)
		os.Exit(2)
	}
}

// api calls the server directly (as the signed-in user) to see what really arrived.
func api(path string, body any) map[string]any {
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", base+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: "todone_session", Value: token})
	res, err := http.DefaultClient.Do(req)
	must(err, path)
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	var out map[string]any
	_ = json.Unmarshal(data, &out)
	return out
}

// serverTaskTitles returns the live top-level task titles the server holds, in position order.
func serverTitles() []string {
	pr := api("/api/sync/pull", map[string]any{"cursors": map[string]int{}})
	type row struct{ title, pos string }
	var rows []row
	ents, _ := pr["entities"].([]any)
	for _, e := range ents {
		m := e.(map[string]any)
		if m["type"] != "task" {
			continue
		}
		f := m["fields"].(map[string]any)
		get := func(n string) any {
			if v, ok := f[n].(map[string]any); ok {
				return v["value"]
			}
			return nil
		}
		if get("parent_id") != nil || get("deleted") == true {
			continue
		}
		rows = append(rows, row{fmt.Sprint(get("title")), fmt.Sprint(get("position"))})
	}
	for i := range rows {
		for j := i + 1; j < len(rows); j++ {
			if rows[j].pos < rows[i].pos {
				rows[i], rows[j] = rows[j], rows[i]
			}
		}
	}
	var out []string
	for _, r := range rows {
		out = append(out, r.title)
	}
	return out
}

// backToLists goes Back (sheets, then lists) until the lists screen shows.
func backToLists(ctx context.Context) {
	for i := 0; i < 4; i++ {
		if waitJS(ctx, `!!document.querySelector('ul.lists')`, 1500*time.Millisecond) {
			return
		}
		eval(ctx, `(document.querySelector('.sheet-close') || document.querySelector('a.back-btn'))?.click()`, nil)
	}
	must(chromedp.Run(ctx, chromedp.WaitVisible(`ul.lists`, chromedp.ByQuery)), "back on the lists screen")
}

// openTask opens a task's details the way a link does, so the list stays behind them. Tapping a task goes into its own
// page (the nesting scenario covers that); the other scenarios are about what is in the details, and about the list
// that is still there when they close. `taskMain` is a script that finds the task's .task-main button.
func openTask(ctx context.Context, taskMain string) {
	eval(ctx, `(() => { const b = `+taskMain+`; const id = b.closest('li.task').dataset.id; const list = location.hash.match(/#\/l\/([0-9a-f-]{36})/)[1]; location.hash = '#/l/' + list + '/t/' + id; })()`, nil)
}

// zoomTask goes into a task's own page, where its subtasks are listed and added. `taskMain` finds its .task-main button.
func zoomTask(ctx context.Context, taskMain string) {
	eval(ctx, `(() => { const b = `+taskMain+`; const id = b.closest('li.task').dataset.id; const list = location.hash.match(/#\/l\/([0-9a-f-]{36})/)[1]; location.hash = '#/l/' + list + '/z/' + id; })()`, nil)
}

func eval(ctx context.Context, js string, res any) {
	must(chromedp.Run(ctx, chromedp.Evaluate(js, res)), "evaluate "+js[:min(len(js), 50)])
}

func waitJS(ctx context.Context, js string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		var ok bool
		if err := chromedp.Run(ctx, chromedp.Evaluate(js, &ok)); err == nil && ok {
			return true
		}
		time.Sleep(150 * time.Millisecond)
	}
	return false
}

func titles(ctx context.Context, sel string) []string {
	var out []string
	eval(ctx, fmt.Sprintf(`[...document.querySelectorAll(%q)].map(e => e.textContent.trim())`, sel), &out)
	return out
}

func typeInto(ctx context.Context, input, text string) {
	must(chromedp.Run(ctx, chromedp.WaitVisible(input, chromedp.ByQuery), chromedp.SendKeys(input, text+"\r", chromedp.ByQuery)), "type into "+input)
}

func offline(ctx context.Context, off bool) {
	must(chromedp.Run(ctx, network.EmulateNetworkConditions(off, 0, -1, -1)), "network conditions")
}

func main() {
	if base == "" || token == "" {
		fmt.Println("set E2E_BASE and E2E_TOKEN (./e2e.sh does)")
		os.Exit(2)
	}
	// E2E_ONLY=voice (or nesting) runs just that scenario (much faster when working on it).
	if only := os.Getenv("E2E_ONLY"); only == "dueday" || only == "voice" || only == "nesting" || only == "sharedefault" || only == "signedout" || only == "keyboard" || only == "windows" || only == "trash" || only == "helper" || only == "live" || only == "version" || only == "me" || only == "taplink" || only == "extras" || only == "move" || only == "devband" || only == "history" || only == "remindfor" {
		switch only {
		case "signedout":
			signedOutScenarios()
		case "dueday":
			dueDayScenarios()
			openFromViewScenarios()
		case "keyboard":
			keyboardScenarios()
		case "windows":
			twoWindowsScenarios()
		case "trash":
			trashScenarios()
		case "history":
			historyScenarios()
		case "remindfor":
			remindForScenarios()
		case "helper":
			helperScenarios()
		case "live":
			liveUpdateScenarios()
		case "taplink":
			tapLinkScenarios()
		case "devband":
			devBandScenarios()
		case "move":
			moveScenarios()
		case "extras":
			extrasScenarios()
		case "me":
			meScenarios()
		case "version":
			versionScenarios()
		case "voice":
			voiceScenarios()
		case "sharedefault":
			shareDefaultScenarios()
		default:
			nestingScenarios()
		}
		fmt.Println()
		if failed > 0 {
			fmt.Printf("RESULT: %d check(s) FAILED\n", failed)
			os.Exit(1)
		}
		fmt.Println("RESULT: all checks passed")
		return
	}
	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath("/usr/bin/google-chrome"), chromedp.Flag("no-sandbox", true), chromedp.Flag("headless", true),
		chromedp.WindowSize(420, 900))
	actx, cancel := chromedp.NewExecAllocator(context.Background(), opts...)
	defer cancel()
	ctx, cancel2 := chromedp.NewContext(actx)
	defer cancel2()
	ctx, cancel3 := context.WithTimeout(ctx, 300*time.Second)
	defer cancel3()

	// ---------------------------------------------------------------- signed out
	fmt.Println("signed out")
	must(chromedp.Run(ctx, network.Enable(), chromedp.Navigate(base+"/"), chromedp.WaitVisible(`a.btn.primary`, chromedp.ByQuery)), "load signed out")
	var txt string
	eval(ctx, `document.body.innerText`, &txt)
	check(strings.Contains(txt, "Sign in") && strings.Contains(txt, "lists"), "a signed-out visitor is offered sign-in")
	var href string
	eval(ctx, `document.querySelector('a.btn.primary').getAttribute('href')`, &href)
	check(strings.HasPrefix(href, "/auth/login"), "the sign-in button goes to the Authelia login (%s)", href)

	// ------------------------------------------------------------------ signed in
	fmt.Println("signed in: lists, tasks, subtasks")
	must(chromedp.Run(ctx,
		chromedp.ActionFunc(func(c context.Context) error {
			return network.SetCookie("todone_session", token).WithURL(base).WithHTTPOnly(true).Do(c)
		}),
		chromedp.Navigate(base+"/"), chromedp.WaitVisible(`form.composer input`, chromedp.ByQuery)), "load signed in")
	check(waitJS(ctx, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 8*time.Second), "the status settles to the calm \"up to date\" dot")
	check(waitJS(ctx, `!!navigator.serviceWorker.controller`, 10*time.Second), "the service worker is installed and in control")

	typeInto(ctx, `input[aria-label="New list name"]`, "Groceries")
	must(chromedp.Run(ctx, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "enter the new list")
	// New tasks go to the top, so typing them last-first leaves the list reading Shoprite, Costco, Aldi.
	for _, t := range []string{"Aldi", "Costco", "Shoprite"} {
		typeInto(ctx, `input[aria-label="New task"]`, t)
	}
	check(waitJS(ctx, `document.querySelectorAll('li.task').length === 3`, 4*time.Second), "three tasks were added without leaving the screen")

	// A task's details open over the list, and the address changes so Back closes them.
	openTask(ctx, `document.querySelector('li.task .task-main')`)
	must(chromedp.Run(ctx, chromedp.WaitVisible(`.sheet`, chromedp.ByQuery)), "open the task")
	check(waitJS(ctx, `location.hash.includes('/t/')`, 2*time.Second), "tapping a task opens its details (and the address changes, so Back closes it)")
	check(waitJS(ctx, `!document.querySelector('input[aria-label="New subtask"]')`, 1*time.Second), "the details have no field for subtasks: those are added on the task's own page")
	eval(ctx, `history.back()`, nil)
	check(waitJS(ctx, `!document.querySelector('.sheet')`, 3*time.Second), "Back closes them")

	// subtasks under Shoprite, added on its own page
	zoomTask(ctx, `document.querySelector('li.task .task-main')`)
	must(chromedp.Run(ctx, chromedp.WaitVisible(`input[aria-label^="New task under"]`, chromedp.ByQuery)), "go into the task")
	for _, s := range []string{"Banana", "Milk", "Eggs"} {
		typeInto(ctx, `input[aria-label^="New task under"]`, s)
	}
	check(waitJS(ctx, `document.querySelectorAll('ul.tasks > li.task').length === 3`, 4*time.Second), "three subtasks were added on the task's page")
	eval(ctx, `location.hash = location.hash.replace('/z/', '/t/')`, nil) // its details, over the list
	check(waitJS(ctx, `document.querySelector('.sheet .subs-link')?.innerText.includes('0 of 3 done') && !document.querySelector('.sheet li.sub')`, 4*time.Second), "the details count them rather than listing them")

	// The subtasks are on the task's own page, reached from the details; bulk check + undo is in its menu.
	click(ctx, `document.querySelector('.sheet .subs-link')`)
	check(waitJS(ctx, `!document.querySelector('.sheet') && document.querySelectorAll('ul.tasks > li.task').length === 3`, 4*time.Second), "the row goes to the task's page, which lists the three")
	click(ctx, `document.querySelector('button[aria-label="List options"]')`)
	click(ctx, `[...document.querySelectorAll('[role^=menuitem]')].find(b => b.innerText.startsWith('Check all'))`)
	check(waitJS(ctx, `[...document.querySelectorAll('ul.tasks > li.task .check')].every(c => c.checked)`, 3*time.Second), "Check all ticks every subtask")
	check(waitJS(ctx, `document.querySelector('.toast')?.textContent.includes('Checked 3 subtasks')`, 3*time.Second), "a toast offers Undo")
	must(chromedp.Run(ctx, chromedp.Click(`.toast .link`, chromedp.ByQuery)), "undo")
	check(waitJS(ctx, `[...document.querySelectorAll('ul.tasks > li.task .check')].every(c => !c.checked)`, 3*time.Second), "Undo unticks them again")
	var parentDone bool
	eval(ctx, `document.querySelector('li.task .check').checked`, &parentDone)
	check(!parentDone, "the parent task keeps its own status through all of that")
	eval(ctx, `history.go(-3)`, nil) // back past the task's page, its details and its page again: the list, where we started
	check(waitJS(ctx, `!document.querySelector('.sheet') && !document.querySelector('.zoom-head') && !location.hash.includes('/t/') && !location.hash.includes('/z/')`, 3*time.Second), "Back returns to the list")

	check(waitJS(ctx, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 8*time.Second), "everything synced to the server")
	check(len(serverTitles()) == 3, "the server holds the three tasks (%v)", serverTitles())

	// ---------------------------------------------------------------- drag reorder
	fmt.Println("drag to reorder")
	check(waitJS(ctx, `document.querySelectorAll('li.task [data-handle]').length === 3`, 2*time.Second), "every task has a drag handle, with no mode to switch on first")
	var hx, hy, ty float64
	eval(ctx, `(() => { const h = document.querySelectorAll('li.task')[2].querySelector('[data-handle]').getBoundingClientRect(); return h.x + h.width/2 })()`, &hx)
	eval(ctx, `(() => { const h = document.querySelectorAll('li.task')[2].querySelector('[data-handle]').getBoundingClientRect(); return h.y + h.height/2 })()`, &hy)
	eval(ctx, `document.querySelectorAll('li.task')[0].getBoundingClientRect().y + 4`, &ty) // above the first row's midpoint
	must(chromedp.Run(ctx, chromedp.ActionFunc(func(c context.Context) error {
		if err := input.DispatchMouseEvent(input.MouseMoved, hx, hy).Do(c); err != nil {
			return err
		}
		if err := input.DispatchMouseEvent(input.MousePressed, hx, hy).WithButton(input.Left).WithClickCount(1).Do(c); err != nil {
			return err
		}
		for i := 1; i <= 12; i++ {
			y := hy + (ty-hy)*float64(i)/12
			if err := input.DispatchMouseEvent(input.MouseMoved, hx, y).WithButton(input.Left).Do(c); err != nil {
				return err
			}
			time.Sleep(25 * time.Millisecond)
		}
		return input.DispatchMouseEvent(input.MouseReleased, hx, ty).WithButton(input.Left).WithClickCount(1).Do(c)
	})), "drag")
	check(waitJS(ctx, `document.querySelectorAll('li.task .title')[0].textContent.trim() === 'Aldi'`, 3*time.Second), "dragging Aldi to the top reorders the list on screen (%v)", titles(ctx, "li.task .title"))
	check(waitJS(ctx, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 8*time.Second), "the new order synced")
	srv := serverTitles()
	check(len(srv) == 3 && srv[0] == "Aldi", "the server has the new manual order (%v)", srv)

	// ---------------------------------------------------------------- offline
	fmt.Println("offline: reload, keep working, reconnect")
	offline(ctx, true)
	must(chromedp.Run(ctx, chromedp.Reload(), chromedp.WaitVisible(`li.task`, chromedp.ByQuery)), "reload offline")
	check(true, "the app reloads with no network (served by the service worker)")
	check(waitJS(ctx, `document.querySelectorAll('li.task').length === 3`, 4*time.Second), "yesterday's data is still there, from the device")
	typeInto(ctx, `input[aria-label="New task"]`, "Added offline")
	check(waitJS(ctx, `document.querySelectorAll('li.task').length === 4`, 3*time.Second), "a task can be added with no connection")
	check(waitJS(ctx, `/Offline/.test(document.querySelector('.pill')?.textContent) && /1 waiting/.test(document.querySelector('.pill')?.textContent)`, 8*time.Second), "the status says Offline with 1 change waiting")
	check(len(serverTitles()) == 3, "the server has not seen it yet")

	offline(ctx, false)
	must(chromedp.Run(ctx, chromedp.Evaluate(`window.dispatchEvent(new Event('online'))`, nil)), "online event")
	check(waitJS(ctx, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 15*time.Second), "on reconnect it syncs by itself")
	srv = serverTitles()
	check(len(srv) == 4 && srv[0] == "Added offline", "the offline task reached the server, at the top (%v)", srv)

	// ------------------------------------------------------------ survives a restart
	fmt.Println("offline edit, then close and reopen")
	offline(ctx, true)
	var ticked string
	eval(ctx, `document.querySelector('li.task .title').textContent.trim()`, &ticked)
	must(chromedp.Run(ctx, chromedp.Click(`li.task .check`, chromedp.ByQuery)), "tick a task offline")
	check(waitJS(ctx, `[...document.querySelectorAll('li.task')].some(li => li.querySelector('.title').textContent.trim() === `+fmt.Sprintf("%q", ticked)+` && li.classList.contains('done'))`, 3*time.Second), "a ticked task stays where it is, struck through")
	time.Sleep(400 * time.Millisecond) // a person cannot tap and reload within a millisecond; the IndexedDB write takes a few ms
	must(chromedp.Run(ctx, chromedp.Reload(), chromedp.WaitVisible(`li.task`, chromedp.ByQuery)), "reload offline again")
	check(waitJS(ctx, `[...document.querySelectorAll('li.task.done .title')].some(t => t.textContent.trim() === `+fmt.Sprintf("%q", ticked)+`)`, 4*time.Second), "an edit made offline is still there after a reload")
	check(waitJS(ctx, `/1 waiting/.test(document.querySelector('.pill')?.textContent)`, 8*time.Second), "and it is still waiting to sync")
	offline(ctx, false)
	must(chromedp.Run(ctx, chromedp.Evaluate(`window.dispatchEvent(new Event('online'))`, nil)), "online event")
	check(waitJS(ctx, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 15*time.Second), "it syncs once reconnected")

	// ---------------------------------------------------------------- navigation
	fmt.Println("navigation")
	must(chromedp.Run(ctx, chromedp.Click(`a.back-btn`, chromedp.ByQuery), chromedp.WaitVisible(`ul.lists`, chromedp.ByQuery)), "back to lists")
	eval(ctx, `document.querySelector('ul.lists').innerText`, &txt)
	check(strings.Contains(txt, "Groceries") && strings.Contains(txt, "3 left"), "the lists screen shows the list with live counts (%q)", strings.ReplaceAll(txt, "\n", " | "))

	// ------------------------------------------------------- completed lists
	fmt.Println("completed lists")
	typeInto(ctx, `input[aria-label="New list name"]`, "Finished")
	must(chromedp.Run(ctx, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "enter Finished")
	typeInto(ctx, `input[aria-label="New task"]`, "Only task")
	check(waitJS(ctx, `document.querySelectorAll('li.task').length === 1`, 3*time.Second), "a new list with one task")
	must(chromedp.Run(ctx, chromedp.Click(`li.task .check`, chromedp.ByQuery)), "finish the only task")
	must(chromedp.Run(ctx, chromedp.Click(`a.back-btn`, chromedp.ByQuery), chromedp.WaitVisible(`ul.lists`, chromedp.ByQuery)), "back to lists")
	check(waitJS(ctx, `![...document.querySelectorAll('ul.lists:not(.completed) .list-name')].some(n => n.textContent.trim() === 'Finished')`, 3*time.Second), "a list with every task done leaves the main lists")
	check(waitJS(ctx, `[...document.querySelectorAll('.group-head')].some(b => b.innerText.includes('Completed') && b.innerText.includes('1'))`, 3*time.Second), "and is counted under Completed")
	var open bool
	eval(ctx, `!!document.querySelector('ul.lists.completed')`, &open)
	check(!open, "Completed is collapsed by default")
	click(ctx, `[...document.querySelectorAll('.group-head')].find(b => b.innerText.includes('Completed'))`)
	check(waitJS(ctx, `[...document.querySelectorAll('ul.lists.completed .list-name')].some(n => n.textContent.trim() === 'Finished')`, 3*time.Second), "tapping Completed shows the finished list")
	check(waitJS(ctx, `document.querySelector('ul.lists.completed')?.innerText.includes('All 1 done')`, 2*time.Second), "marked as all done")
	click(ctx, `[...document.querySelectorAll('ul.lists.completed a.list-card')].find(a => a.innerText.includes('Finished'))`)
	must(chromedp.Run(ctx, chromedp.WaitVisible(`li.task.done`, chromedp.ByQuery)), "open the finished list")
	click(ctx, `document.querySelector('li.task.done .check')`)
	click(ctx, `document.querySelector('a.back-btn')`)
	check(waitJS(ctx, `[...document.querySelectorAll('ul.lists:not(.completed) .list-name')].some(n => n.textContent.trim() === 'Finished')`, 4*time.Second), "un-ticking a task brings the list back to the main lists")
	check(waitJS(ctx, `!document.querySelector('.group-head')`, 3*time.Second), "and the Completed group disappears when empty")

	// ------------------------------------- pin, colour, hide finished, archive
	fmt.Println("list organisation")
	menu := func(label string) {
		click(ctx, `document.querySelector('button[aria-label="List options"]')`)
		click(ctx, `[...document.querySelectorAll('[role^=menuitem]')].find(b => b.innerText.includes('`+label+`'))`)
	}
	click(ctx, `[...document.querySelectorAll('a.list-card')].find(a => a.innerText.includes('Finished'))`)
	must(chromedp.Run(ctx, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "open Finished")
	menu("Pin to top")
	click(ctx, `document.querySelector('a.back-btn')`)
	check(waitJS(ctx, `document.querySelector('.group-label')?.innerText.toLowerCase() === 'pinned' && document.querySelector('ul.lists .list-name')?.textContent.includes('Finished')`, 3*time.Second), "a pinned list goes to the top under Pinned")
	click(ctx, `[...document.querySelectorAll('a.list-card')].find(a => a.innerText.includes('Finished'))`)
	must(chromedp.Run(ctx, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "reopen Finished")
	menu("List appearance")
	click(ctx, `document.querySelector('.swatch[data-color="red"]')`)
	click(ctx, `[...document.querySelectorAll('.icon-pick')].find(b => b.textContent.trim() === '🛒')`)
	click(ctx, `document.querySelector('[aria-label="Close"]') || document.querySelector('.sheet-close')`)
	click(ctx, `document.querySelector('a.back-btn')`)
	check(waitJS(ctx, `(() => { const a = document.querySelector('a.list-card.colored[data-color="red"]'); return !!a && a.innerText.includes('🛒'); })()`, 3*time.Second), "colour and icon show on the list card")
	click(ctx, `[...document.querySelectorAll('a.list-card')].find(a => a.innerText.includes('Groceries'))`)
	must(chromedp.Run(ctx, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "open Groceries")
	typeInto(ctx, `input[aria-label="New task"]`, "Eggs")
	check(waitJS(ctx, `[...document.querySelectorAll('li.task .title')].some(t => t.textContent === 'Eggs')`, 3*time.Second), "the new task is in Groceries")
	// Costco is still open (an earlier step ticked the first task, which now stays where it was ticked).
	click(ctx, `[...document.querySelectorAll('li.task')].find(li => li.querySelector('.title')?.textContent === 'Costco').querySelector('.check')`)
	check(waitJS(ctx, `!document.querySelector('.group-head') && [...document.querySelectorAll('ul.tasks li.task.done .title')].some(t => t.textContent === 'Costco')`, 3*time.Second), "a finished task stays where it was ticked, with no separate Done section")
	menu("Move done to bottom")
	check(waitJS(ctx, `(() => { const rows = [...document.querySelectorAll('ul.tasks > li.task')]; return rows.length > 1 && rows[rows.length - 1].classList.contains('done') && !rows[0].classList.contains('done'); })()`, 3*time.Second), "Move done to the bottom puts the finished task last")
	menu("Hide done")
	check(waitJS(ctx, `!document.querySelector('ul.tasks li.task.done') && /\d+ done tasks? hidden/.test(document.querySelector('.hidden-note')?.innerText ?? '')`, 3*time.Second), "Hide done keeps finished tasks out of sight and says how many")
	click(ctx, `document.querySelector('.hidden-note .link-btn')`)
	check(waitJS(ctx, `!!document.querySelector('ul.tasks li.task.done') && !document.querySelector('.hidden-note')`, 3*time.Second), "Show brings them back")
	menu("Archive list")
	check(waitJS(ctx, `!![...document.querySelectorAll('.group-head')].find(b => b.innerText.includes('Archived'))`, 3*time.Second) && waitJS(ctx, `![...document.querySelectorAll('ul.lists:not(.completed) .list-name')].some(n => n.textContent.includes('Groceries'))`, 3*time.Second), "an archived list leaves the main lists and is counted under Archived")
	click(ctx, `[...document.querySelectorAll('.group-head')].find(b => b.innerText.includes('Archived'))`)
	click(ctx, `[...document.querySelectorAll('ul.lists.completed a.list-card')].find(a => a.innerText.includes('Groceries'))`)
	must(chromedp.Run(ctx, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "open the archived list")
	menu("Restore from archive")
	click(ctx, `document.querySelector('a.back-btn')`)
	check(waitJS(ctx, `[...document.querySelectorAll('ul.lists:not(.completed) .list-name')].some(n => n.textContent.includes('Groceries'))`, 3*time.Second), "restoring brings it back")

	// ------------------------------------ due date and reminder on a subtask
	fmt.Println("subtask details")
	click(ctx, `[...document.querySelectorAll('a.list-card')].find(a => a.innerText.includes('Groceries'))`)
	must(chromedp.Run(ctx, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "open Groceries again")
	zoomTask(ctx, `[...document.querySelectorAll('li.task .task-main')].find(b => b.innerText.includes('Eggs'))`)
	must(chromedp.Run(ctx, chromedp.WaitVisible(`input[aria-label^="New task under"]`, chromedp.ByQuery)), "go into Eggs")
	typeInto(ctx, `input[aria-label^="New task under"]`, "Free range")
	check(waitJS(ctx, `document.querySelectorAll('ul.tasks > li.task').length === 1`, 3*time.Second), "a subtask is added")
	// A long subtask list must never squash the date and reminder rows (it once did).
	for i := 0; i < 14; i++ {
		typeInto(ctx, `input[aria-label^="New task under"]`, fmt.Sprintf("Item %d", i))
	}
	check(waitJS(ctx, `document.querySelectorAll('ul.tasks > li.task').length === 15`, 5*time.Second), "a task with many subtasks")
	eval(ctx, `location.hash = location.hash.replace('/z/', '/t/')`, nil) // its details, over the list
	check(waitJS(ctx, `document.querySelector('.sheet .subs-link')?.innerText.includes('0 of 15 done')`, 3*time.Second), "the details count them all")
	waitDetails(ctx)
	check(waitJS(ctx, `(() => { const f = document.querySelector('.field-rows:not(.assign-rows)'); const r = document.querySelector('.rem-section'); const b = document.querySelector('.sheet-body'); return !!f && !!r && f.getBoundingClientRect().height > 40 && r.getBoundingClientRect().height > 60 && b.scrollHeight > b.clientHeight; })()`, 3*time.Second), "the sheet scrolls and its due date and reminder rows keep their full height")
	click(ctx, `document.querySelector('.sheet .subs-link')`)
	check(waitJS(ctx, `!!document.querySelector('.zoom-head')`, 3*time.Second), "the row goes to the task's page")
	openTask(ctx, `document.querySelector('ul.tasks > li.task .task-main')`)
	check(waitJS(ctx, `document.querySelector('.parent-link')?.innerText.includes('Eggs') && !!document.querySelector('.rem-section') && !!document.querySelector('.due-quick') && !document.querySelector('.when-head')`, 3*time.Second), "a subtask's due date and reminders are on view too")
	pickDue(ctx, "2031-05-06")
	openCustom(ctx)
	check(waitJS(ctx, `document.querySelector('.parent-link')?.innerText.includes('Eggs') && !!document.querySelector('.date-chips .pick-date') && !!document.querySelector('.rem-picker .rem-set')`, 3*time.Second), "a subtask has its own due date and reminder, and says what it belongs to")
	click(ctx, `document.querySelector('.rem-picker .rem-set')`)
	click(ctx, `document.querySelector('.parent-link')`)
	eval(ctx, `document.querySelector('.sheet .subs-link')?.click()`, nil) // to the parent's own page, where its subtasks are listed (unless it is already behind the details)
	check(waitJS(ctx, `[...document.querySelectorAll('ul.tasks > li.task')].some(r => /2031|May/.test(r.innerText) && r.innerText.includes('🔔'))`, 3*time.Second), "both show beside the subtask in its parent")
	eval(ctx, `location.hash = location.hash.replace(/\/(z|t)\/.*$/, '')`, nil) // back to the list, where the next part starts
	check(waitJS(ctx, `!document.querySelector('.zoom-head') && !document.querySelector('.sheet')`, 3*time.Second), "and back on the list")

	// ------------------------------------------------------ who did what
	fmt.Println("activity")
	// The sheets left open above (a subtask's, then its parent's) close one Back at a time.
	for i := 0; i < 4 && waitJS(ctx, `!!document.querySelector('.sheet')`, 500*time.Millisecond); i++ {
		// A sheet can finish closing between the check above and the click, so a missing button is not an error here.
		eval(ctx, `document.querySelector('[aria-label="Close"]')?.click()`, nil)
		time.Sleep(150 * time.Millisecond)
	}
	check(waitJS(ctx, `!document.querySelector('.sheet')`, 3*time.Second), "sheets closed")
	menu("Recent activity")
	check(waitJS(ctx, `location.hash.startsWith('#/activity/') && document.querySelector('ul.activity')?.innerText.includes('You added “Eggs”')`, 3*time.Second), "recent activity says who added a task")
	click(ctx, `document.querySelector('a.back-btn')`)
	check(waitJS(ctx, `!!document.querySelector('button[aria-label="List options"]')`, 3*time.Second), "and back is the list")
	// Eggs has subtasks now, so tapping it goes into it; its own details are behind the Details button.
	click(ctx, `[...document.querySelectorAll('li.task .task-main')].find(b => b.innerText.includes('Eggs'))`)
	click(ctx, `document.querySelector('.zoom-details')`)
	check(waitJS(ctx, `document.querySelector('.who')?.innerText.includes('Last changed by You')`, 3*time.Second), "a task says who last changed it")
	click(ctx, `document.querySelector('[aria-label="Close"]')`)
	click(ctx, `document.querySelector('.zoom-crumbs a')`) // back up to the top of the list
	check(waitJS(ctx, `!document.querySelector('.zoom-head')`, 3*time.Second), "back at the top of the list")

	// ------------------------------------------- add several, clear, untick, due chips
	fmt.Println("bulk and quick actions")
	typeText := func(sel, v string) {
		eval(ctx, fmt.Sprintf(`(() => { const i = document.querySelector(%q); i.value = %q; i.dispatchEvent(new Event('input', {bubbles: true})) })()`, sel, v), nil)
	}
	menu("Add several")
	must(chromedp.Run(ctx, chromedp.WaitVisible(`textarea[aria-label="Tasks, one per line"]`, chromedp.ByQuery)), "the add-several sheet")
	typeText(`textarea[aria-label="Tasks, one per line"]`, "- Rice\n2. Beans\n[ ] Salsa\n")
	check(waitJS(ctx, `[...document.querySelectorAll('.sheet .btn.primary')].some(b => b.innerText === 'Add 3 tasks')`, 3*time.Second), "bullets and numbers are stripped and the button counts the tasks")
	click(ctx, `[...document.querySelectorAll('.sheet .btn.primary')].find(b => b.innerText === 'Add 3 tasks')`)
	check(waitJS(ctx, `['Rice', 'Beans', 'Salsa'].every(n => [...document.querySelectorAll('li.task .title')].some(t => t.textContent === n)) && document.body.innerText.includes('Added 3 tasks')`, 4*time.Second), "all three are added, with an undo")

	// Pasting a list into the add bar offers to add each line separately.
	eval(ctx, `(() => { const i = document.querySelector('input[aria-label="New task"]'); const dt = new DataTransfer(); dt.setData('text', 'Oats\nHoney'); i.dispatchEvent(new ClipboardEvent('paste', {clipboardData: dt, bubbles: true, cancelable: true})); })()`, nil)
	check(waitJS(ctx, `document.querySelector('textarea[aria-label="Tasks, one per line"]')?.value === 'Oats\nHoney' && document.querySelector('input[aria-label="New task"]').value === ''`, 3*time.Second), "pasting a list opens the add-several sheet instead of one long title")
	click(ctx, `document.querySelector('[aria-label="Close"]')`)

	// Tick two, clear finished (with undo), then untick everything.
	click(ctx, `[...document.querySelectorAll('li.task')].find(li => li.innerText.includes('Rice')).querySelector('.check')`)
	click(ctx, `[...document.querySelectorAll('li.task')].find(li => li.innerText.includes('Beans')).querySelector('.check')`)
	menu("Uncheck all")
	check(waitJS(ctx, `document.body.innerText.includes('Unchecked')`, 3*time.Second), "uncheck all reports how many")
	click(ctx, `[...document.querySelectorAll('li.task')].find(li => li.innerText.includes('Rice')).querySelector('.check')`)
	click(ctx, `[...document.querySelectorAll('li.task')].find(li => li.innerText.includes('Beans')).querySelector('.check')`)
	menu("Clear done")
	check(waitJS(ctx, `!['Rice', 'Beans'].some(n => [...document.querySelectorAll('li.task .title')].some(t => t.textContent === n)) && document.body.innerText.includes('Cleared')`, 3*time.Second), "clear finished removes ticked tasks")
	click(ctx, `document.querySelector('.toast button')`)
	check(waitJS(ctx, `['Rice', 'Beans'].every(n => [...document.querySelectorAll('ul.tasks li.task.done .title')].some(t => t.textContent === n))`, 3*time.Second), "and Undo brings them back, still done, where they were")

	// Quick due date.
	openTask(ctx, `[...document.querySelectorAll('li.task .task-main')].find(b => b.innerText.includes('Salsa'))`)
	waitDetails(ctx)
	click(ctx, `[...document.querySelectorAll('[aria-label="Due date shortcuts"] .chip-btn')].find(b => b.innerText === 'Tomorrow')`)
	check(waitJS(ctx, `document.querySelector('.due-quick .chip-btn.on')?.innerText === 'Tomorrow' && document.querySelector('.due-quick button[aria-label^="No date"]') !== null`, 3*time.Second), "a due-date shortcut sets the date")
	click(ctx, `document.querySelector('[aria-label="Close"]')`)
	check(waitJS(ctx, `!document.querySelector('.sheet')`, 3*time.Second), "sheet closed")

	// Move a task to another list.
	openTask(ctx, `[...document.querySelectorAll('li.task .task-main')].find(b => b.innerText.includes('Salsa'))`)
	click(ctx, `[...document.querySelectorAll('.sheet .move-btn')].find(b => b.innerText.startsWith('Move…'))`)
	check(waitJS(ctx, `document.querySelector('.place-top')?.innerText.includes('Groceries') && !!document.querySelector('.place-list .moving')`, 3*time.Second), "Move opens on the list the task is in, with the task marked where it is")
	click(ctx, `[...document.querySelectorAll('.sheet button')].find(b => b.innerText.trim() === 'Change list')`)
	check(waitJS(ctx, `!![...document.querySelectorAll('[aria-label="Move to"] button')].find(b => b.innerText.includes('Finished'))`, 3*time.Second), "the other lists are offered as destinations")
	check(waitJS(ctx, `[...document.querySelectorAll('[aria-label="Move to"] button')].some(b => b.innerText.includes('Groceries') && b.innerText.includes('this list'))`, 1*time.Second), "and the list it is already in, marked as such, for moving within it")
	click(ctx, `[...document.querySelectorAll('[aria-label="Move to"] button')].find(b => b.innerText.includes('Finished'))`)
	click(ctx, `document.querySelector('.place-first')`)
	check(waitJS(ctx, `document.body.innerText.includes('Moved to Finished') && ![...document.querySelectorAll('li.task .title')].some(t => t.textContent === 'Salsa')`, 4*time.Second), "the task leaves this list with a confirmation")
	click(ctx, `document.querySelector('.toast button')`)
	check(waitJS(ctx, `[...document.querySelectorAll('li.task .title')].some(t => t.textContent === 'Salsa')`, 4*time.Second), "and Undo puts it back")

	// -------------------------------------------- notes, star, Today, Important
	fmt.Println("notes, important, today")
	openTask(ctx, `[...document.querySelectorAll('li.task .task-main')].find(b => b.innerText.includes('Salsa'))`)
	check(waitJS(ctx, `!!document.querySelector('.sheet .notes-section textarea.notes')`, 3*time.Second), "the task has a notes field")
	check(waitJS(ctx, `(() => { const n = document.querySelector('.sheet .notes-section'), t = document.querySelector('.sheet .sheet-title-row'), s = document.querySelector('.sheet .inline-add');
	   return !!(t.compareDocumentPosition(n) & Node.DOCUMENT_POSITION_FOLLOWING) && (!s || !!(s.compareDocumentPosition(n) & Node.DOCUMENT_POSITION_FOLLOWING)) })()`, 2*time.Second), "and it sits at the bottom, below the title and subtasks")
	check(waitJS(ctx, `document.querySelectorAll('.sheet textarea.notes').length === 1`, 1*time.Second), "there is just the one note")
	click(ctx, `document.querySelector('.sheet .star-btn')`)
	check(waitJS(ctx, `document.querySelector('.sheet .star-btn')?.getAttribute('aria-pressed') === 'true'`, 3*time.Second), "the star marks a task Important")
	waitDetails(ctx)
	click(ctx, `[...document.querySelectorAll('[aria-label="Due date shortcuts"] .chip-btn')].find(b => b.innerText === 'Today')`)
	check(waitJS(ctx, `document.querySelector('.due-quick .chip-btn.on')?.innerText === 'Today'`, 3*time.Second), "due today is set")
	click(ctx, `document.querySelector('[aria-label="Close"]')`)
	check(waitJS(ctx, `[...document.querySelectorAll('li.task')].some(li => li.innerText.includes('Salsa') && li.querySelector('.star-btn.on'))`, 3*time.Second), "an important task shows its star in the list")
	// the star on a row works both ways, without opening the task
	rowStar := `[...document.querySelectorAll('li.task')].find(li => li.innerText.includes('Salsa'))?.querySelector('.star-btn')`
	click(ctx, rowStar)
	check(waitJS(ctx, rowStar+`?.getAttribute('aria-pressed') === 'false' && `+rowStar+`?.innerText === '☆'`, 3*time.Second), "the star on a list row takes Important off")
	click(ctx, rowStar)
	check(waitJS(ctx, rowStar+`?.getAttribute('aria-pressed') === 'true' && `+rowStar+`?.innerText === '★'`, 3*time.Second), "and puts it back on, without opening the task")

	backToLists(ctx)
	viewCount := func(name string) int {
		var n int
		eval(ctx, fmt.Sprintf(`Number([...document.querySelectorAll('.view-card')].find(c => c.innerText.includes(%q))?.querySelector('.view-count')?.innerText ?? -1)`, name), &n)
		return n
	}
	check(waitJS(ctx, `[...document.querySelectorAll('.view-card')].map(c => c.querySelector('.view-name').innerText).join('|') === 'Today|Upcoming|Important'`, 2*time.Second), "the main page has the Today, Upcoming and Important views")
	check(viewCount("Today") >= 1 && viewCount("Important") >= 1, "with counts (Today %d, Important %d)", viewCount("Today"), viewCount("Important"))
	click(ctx, `[...document.querySelectorAll('.view-card')].find(c => c.innerText.includes('Today'))`)
	check(waitJS(ctx, `[...document.querySelectorAll('ul.results .task')].some(li => li.innerText.includes('Salsa') && li.innerText.includes('Groceries'))`, 3*time.Second), "Today lists the task due today, with its list")
	click(ctx, `document.querySelector('a.back-btn')`)
	click(ctx, `[...document.querySelectorAll('.view-card')].find(c => c.innerText.includes('Important'))`)
	check(waitJS(ctx, `[...document.querySelectorAll('ul.results .task')].some(li => li.innerText.includes('Salsa'))`, 3*time.Second), "Important lists the starred task")
	click(ctx, `document.querySelector('ul.results .star-btn')`)
	check(waitJS(ctx, `![...document.querySelectorAll('ul.results .task')].some(li => li.innerText.includes('Salsa'))`, 3*time.Second), "un-starring it removes it from Important")
	click(ctx, `document.querySelector('a.back-btn')`)

	// Reopening the app (a fresh launch with no address) goes back where you were.
	fmt.Println("remembering the last place")
	click(ctx, `[...document.querySelectorAll('a.list-card')].find(a => a.innerText.includes('Groceries'))`)
	must(chromedp.Run(ctx, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "in the list")
	var listHash string
	eval(ctx, `location.hash`, &listHash)
	must(chromedp.Run(ctx, chromedp.Navigate(base+"/"), chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "relaunch")
	var after string
	eval(ctx, `location.hash`, &after)
	check(after == listHash, "relaunching returns to the list you were in (%s)", after)
	openTask(ctx, `[...document.querySelectorAll('li.task .task-main')].find(b => b.innerText.includes('Costco'))`)
	check(waitJS(ctx, `location.hash.includes('/t/') && !!document.querySelector('.sheet')`, 3*time.Second), "open a task")
	must(chromedp.Run(ctx, chromedp.Navigate(base+"/"), chromedp.WaitVisible(`.sheet`, chromedp.ByQuery)), "relaunch with a task open")
	check(waitJS(ctx, `location.hash.includes('/t/') && document.querySelector('.sheet .sheet-title')?.value === 'Costco'`, 3*time.Second), "relaunching returns to the open task")
	eval(ctx, `history.back()`, nil)
	check(waitJS(ctx, `!document.querySelector('.sheet') && !!document.querySelector('input[aria-label="New task"]')`, 3*time.Second), "Back closes the task and lands in its list")
	eval(ctx, `history.back()`, nil)
	check(waitJS(ctx, `!!document.querySelector('ul.lists')`, 3*time.Second), "and Back again reaches the Lists screen")
	must(chromedp.Run(ctx, chromedp.Navigate(base+"/#/today"), chromedp.WaitVisible(`.result-count`, chromedp.ByQuery)), "open a link to Today")
	check(waitJS(ctx, `location.hash === '#/today'`, 2*time.Second), "a link to a specific place is never overridden by the remembered one")
	must(chromedp.Run(ctx, chromedp.Navigate(base+"/#/"), chromedp.WaitVisible(`ul.lists`, chromedp.ByQuery)), "lists")

	// A routine sync does not flash the top bar.
	fmt.Println("quiet sync")
	click(ctx, `[...document.querySelectorAll('a.list-card')].find(a => a.innerText.includes('Groceries'))`)
	must(chromedp.Run(ctx, chromedp.WaitVisible(`li.task .check`, chromedp.ByQuery)), "list")
	eval(ctx, `(() => { window.__pill = false; new MutationObserver(() => { if (document.querySelector('.pill')) window.__pill = true }).observe(document.body, {subtree: true, childList: true}) })()`, nil)
	click(ctx, `document.querySelector('li.task .check')`)
	time.Sleep(3 * time.Second)
	var sawPill bool
	eval(ctx, `window.__pill`, &sawPill)
	check(!sawPill, "saving an edit only turns the dot over; no \"Syncing\" pill flashes in the top bar")
	check(waitJS(ctx, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 3*time.Second), "and the calm dot is back")
	click(ctx, `document.querySelector('li.task .check')`) // put it back
	backToLists(ctx)

	// Delete is an icon (a trash can), and still undoable.
	click(ctx, `[...document.querySelectorAll('a.list-card')].find(a => a.innerText.includes('Groceries'))`)
	must(chromedp.Run(ctx, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "open Groceries")
	typeInto(ctx, `input[aria-label="New task"]`, "Temp to delete")
	openTask(ctx, `[...document.querySelectorAll('li.task .task-main')].find(b => b.innerText.includes('Temp to delete'))`)
	check(waitJS(ctx, `!!document.querySelector('.sheet button.trash-btn[aria-label="Delete task"] svg') && ![...document.querySelectorAll('.sheet button')].some(b => b.textContent.trim() === 'Delete task')`, 3*time.Second), "Delete task is an icon button, not a text button")
	click(ctx, `document.querySelector('.sheet .trash-btn')`)
	check(waitJS(ctx, `!document.querySelector('.sheet') && ![...document.querySelectorAll('li.task .title')].some(t => t.textContent.trim() === 'Temp to delete') && document.body.innerText.includes('Deleted “Temp to delete”')`, 4*time.Second), "pressing it deletes the task and closes the sheet")
	click(ctx, `document.querySelector('.toast button')`)
	check(waitJS(ctx, `[...document.querySelectorAll('li.task .title')].some(t => t.textContent.trim() === 'Temp to delete')`, 4*time.Second), "and Undo brings it back")
	openTask(ctx, `[...document.querySelectorAll('li.task .task-main')].find(b => b.innerText.includes('Temp to delete'))`)
	click(ctx, `document.querySelector('.sheet .trash-btn')`)
	check(waitJS(ctx, `![...document.querySelectorAll('li.task .title')].some(t => t.textContent.trim() === 'Temp to delete')`, 4*time.Second), "deleted again, for good")

	// ------------------------------------------------------------ theme choice
	fmt.Println("appearance")
	backToLists(ctx)
	bg := func() string {
		var v string
		eval(ctx, `getComputedStyle(document.body).backgroundColor`, &v)
		return v
	}
	eval(ctx, `location.hash = '#/notifications'`, nil) // opens Settings at the This device tab, where Appearance is
	must(chromedp.Run(ctx, chromedp.WaitVisible(`input[name="theme"]`, chromedp.ByQuery)), "Settings has the choice of appearance")
	chooseTheme := func(label string) {
		click(ctx, fmt.Sprintf(`document.querySelector('input[name="theme"][aria-label=%q]')`, label))
	}
	chooseTheme("Dark")
	check(waitJS(ctx, `document.documentElement.getAttribute('data-theme') === 'dark' && getComputedStyle(document.body).backgroundColor === 'rgb(12, 16, 24)'`, 3*time.Second), "choosing Dark makes the app dark")
	chooseTheme("Light")
	check(waitJS(ctx, `document.documentElement.getAttribute('data-theme') === 'light' && getComputedStyle(document.body).backgroundColor === 'rgb(245, 246, 248)'`, 3*time.Second), "choosing Light makes it light")
	chooseTheme("Dark")
	eval(ctx, `location.reload()`, nil)
	must(chromedp.Run(ctx, chromedp.WaitVisible(`input[name="theme"]`, chromedp.ByQuery)), "reloaded")
	check(waitJS(ctx, `document.documentElement.getAttribute('data-theme') === 'dark'`, 3*time.Second), "the choice is remembered after a reload")
	chooseTheme("Automatic")
	check(waitJS(ctx, `!document.documentElement.hasAttribute('data-theme')`, 3*time.Second), "Automatic removes the override")
	_ = bg
	backToLists(ctx)

	// the account menu offers the person's data as a JSON download
	click(ctx, `document.querySelector('button[aria-label="Account"]')`)
	check(waitJS(ctx, `(() => { const a = [...document.querySelectorAll('.menu a[role=menuitem]')].find(x => x.innerText === 'Export my data'); return !!a && a.getAttribute('href') === '/api/export' && a.hasAttribute('download') })()`, 3*time.Second), "the account menu offers Export my data")
	var exported string
	eval(ctx, `(() => { const x = new XMLHttpRequest(); x.open('GET', '/api/export', false); x.send(); const j = JSON.parse(x.responseText); return JSON.stringify({app: j.app, lists: j.lists.length, titles: j.lists.flatMap(l => l.tasks.map(t => t.title)).length > 0}) })()`, &exported)
	check(strings.Contains(exported, `"app":"ToDone"`) && strings.Contains(exported, `"titles":true`), "and the export holds the lists and their tasks (%s)", exported)

	// ------------------------------------------------------ search and filters
	fmt.Println("search")
	backToLists(ctx) // from the open task sheet's list to all lists
	click(ctx, `document.querySelector('a[aria-label="Search all lists"]')`)
	must(chromedp.Run(ctx, chromedp.WaitVisible(`input[aria-label="Search"]`, chromedp.ByQuery)), "open search")
	typeInto(ctx, `input[aria-label="Search"]`, "eggs")
	check(waitJS(ctx, `[...document.querySelectorAll('ul.results .title')].some(t => t.textContent === 'Eggs')`, 3*time.Second), "search finds a task in another list by a word")
	setSelect(ctx, `input[aria-label="Search"]`, "")
	eval(ctx, `(() => { const i = document.querySelector('input[aria-label="Search"]'); i.value = 'zzzz-nothing'; i.dispatchEvent(new Event('input', {bubbles: true})) })()`, nil)
	check(waitJS(ctx, `document.body.innerText.includes('Nothing found')`, 3*time.Second), "and says so when nothing matches")
	eval(ctx, `(() => { const i = document.querySelector('input[aria-label="Search"]'); i.value = ''; i.dispatchEvent(new Event('input', {bubbles: true})) })()`, nil)
	click(ctx, `[...document.querySelectorAll('button')].find(b => b.innerText.startsWith('Filters'))`)
	click(ctx, `[...document.querySelectorAll('.chip-btn')].find(b => b.innerText === 'Overdue')`)
	check(waitJS(ctx, `/\d+ tasks? match/.test(document.querySelector('.result-count')?.innerText ?? '') && [...document.querySelectorAll('ul.results .task')].every(li => li.querySelector('.chip-s.bad'))`, 3*time.Second), "the Overdue filter shows only overdue tasks")
	click(ctx, `document.querySelector('a.back-btn')`)
	must(chromedp.Run(ctx, chromedp.WaitVisible(`ul.lists`, chromedp.ByQuery)), "back to lists")

	cancel3() // done with the single-user browser
	sharingScenarios()
	reminderScenarios()
	dueDayScenarios()
	openFromViewScenarios()
	signedOutScenarios()
	linkScenarios()
	shareDefaultScenarios()
	nestingScenarios()
	keyboardScenarios()
	voiceScenarios()
	installScenarios()
	trashScenarios()
	attachmentScenarios()
	historyScenarios()
	helperScenarios()
	remindForScenarios()
	meScenarios()
	tapLinkScenarios()
	devBandScenarios()
	moveScenarios()
	extrasScenarios()
	liveUpdateScenarios()
	versionScenarios()
	twoWindowsScenarios() // last: it signs the shared test user out, which ends that session for anything after it

	fmt.Println()
	if failed > 0 {
		fmt.Printf("RESULT: %d check(s) FAILED\n", failed)
		os.Exit(1)
	}
	fmt.Println("RESULT: all checks passed")
}
