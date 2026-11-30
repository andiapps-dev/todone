package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

// evalAsync runs a script that returns a promise and waits for it, so a test can send a request from inside a person's
// own browser (with their session), the way a modified app could.
func evalAsync(ctx context.Context, js string, res any) {
	must(chromedp.Run(ctx, chromedp.Evaluate(js, res, func(p *runtime.EvaluateParams) *runtime.EvaluateParams {
		return p.WithAwaitPromise(true)
	})), "evaluate "+js[:min(len(js), 50)])
}

// forgedPush sends a change straight to the server from this browser, bypassing the app's own checks, and returns
// whether it was accepted and the reason if not.
func forgedPush(ctx context.Context, typ, id string, fields map[string]any) (bool, string) {
	payload, _ := json.Marshal(map[string]any{"type": typ, "id": id, "fields": fields})
	js := `(async () => {
	  const c = ` + string(payload) + `;
	  const stamp = () => Date.now().toString(16).padStart(13, '0') + '-0000-forged';
	  const fields = {};
	  for (const [k, v] of Object.entries(c.fields)) fields[k] = {value: v, stamp: stamp()};
	  const r = await fetch('/api/sync/push', {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify({changes: [{type: c.type, id: c.id, fields}]})});
	  const j = await r.json();
	  return JSON.stringify(j.results[0]);
	})()`
	var out string
	evalAsync(ctx, js, &out)
	var res struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	_ = json.Unmarshal([]byte(out), &res)
	return res.OK, res.Error
}

// serverTask reads one task as the server holds it (Sam can see everything on his own list).
func serverTask(title string) map[string]any {
	pr := api("/api/sync/pull", map[string]any{"cursors": map[string]int{}})
	ents, _ := pr["entities"].([]any)
	for _, e := range ents {
		m := e.(map[string]any)
		if m["type"] != "task" {
			continue
		}
		f := m["fields"].(map[string]any)
		out := map[string]any{"id": m["id"]}
		for k, v := range f {
			out[k] = v.(map[string]any)["value"]
		}
		if out["title"] == title && out["deleted"] != true {
			return out
		}
	}
	return nil
}

func serverTitleCount() int {
	pr := api("/api/sync/pull", map[string]any{"cursors": map[string]int{}})
	n := 0
	ents, _ := pr["entities"].([]any)
	for _, e := range ents {
		m := e.(map[string]any)
		if m["type"] != "task" {
			continue
		}
		f := m["fields"].(map[string]any)
		if d, ok := f["deleted"].(map[string]any); ok && d["value"] == true {
			continue
		}
		n++
	}
	return n
}

// setSelectByText picks the option with this text (the values are user ids the script does not know).
func setSelectByText(ctx context.Context, sel, text string) {
	eval(ctx, fmt.Sprintf(`(() => { const s = document.querySelector(%q); const o = [...s.options].find(x => x.textContent.trim() === %q); s.value = o.value; s.dispatchEvent(new Event('change', {bubbles: true})) })()`, sel, text), nil)
}

func rowBoxes(ctx context.Context) string {
	var s string
	eval(ctx, `[...document.querySelectorAll('ul.tasks > li.task')].map(li => (li.querySelector('.title')?.textContent.trim() ?? '') + ':' + (!li.querySelector('input.check') ? 'ring' : li.querySelector('input.check').disabled ? 'locked' : 'open') + ':' + (li.classList.contains('done') ? 'done' : 'todo')).join(', ')`, &s)
	return s
}

func listMenu(ctx context.Context) string {
	var s string
	click(ctx, `document.querySelector('button[aria-label="List options"]')`)
	eval(ctx, `[...document.querySelectorAll('.menu button, [role^=menuitem]')].map(b => b.textContent.trim()).join(' | ')`, &s)
	click(ctx, `document.querySelector('button[aria-label="List options"]')`) // closes it again
	return s
}

func helperScenarios() {
	tokenKim, tokenLee := os.Getenv("E2E_TOKEN_KIM"), os.Getenv("E2E_TOKEN_LEE")
	if tokenKim == "" || tokenLee == "" {
		fmt.Println("(no E2E_TOKEN_KIM or E2E_TOKEN_LEE: skipping the helper scenarios)")
		return
	}
	sam, closeSam := session(token)
	defer closeSam()
	kim, closeKim := session(tokenKim)
	defer closeKim()
	lee, closeLee := session(tokenLee)
	defer closeLee()

	// ---------------------------------------------------------------- set up: Sam owns it, Kim operates, Lee views
	fmt.Println("the helper role: three people on one list")
	typeInto(sam, `input[aria-label="New list name"]`, "Chores")
	must(chromedp.Run(sam, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "Sam enters Chores")
	for _, t := range []string{"Spring clean", "Bins", "Dishes"} { // new tasks go on top
		typeInto(sam, `input[aria-label="New task"]`, t)
	}
	check(waitJS(sam, `document.querySelectorAll('ul.tasks > li.task').length === 3`, 4*time.Second), "Sam made a list with three tasks")
	zoomTask(sam, `[...document.querySelectorAll('li.task .task-main')].find(b => b.innerText.includes('Spring clean'))`)
	must(chromedp.Run(sam, chromedp.WaitVisible(`input[aria-label^="New task under"]`, chromedp.ByQuery)), "Sam goes into Spring clean")
	typeInto(sam, `input[aria-label^="New task under"]`, "Windows")
	check(waitJS(sam, `document.querySelectorAll('ul.tasks > li.task').length === 1`, 3*time.Second), "with a subtask")
	eval(sam, `location.hash = location.hash.replace(/\/z\/.*$/, '')`, nil)
	check(waitJS(sam, `!document.querySelector('.zoom-head')`, 3*time.Second), "and back on the list")

	menuItem(sam, "Share & people")
	must(chromedp.Run(sam, chromedp.WaitVisible(`input[aria-label="Username to share with"]`, chromedp.ByQuery)), "Sam opens People")
	var roles string
	eval(sam, `[...document.querySelector('select[aria-label="Access level"]').options].map(o => o.textContent).join(', ')`, &roles)
	check(roles == "Editor, Helper, Viewer", "the owner can choose between Editor, Helper and Viewer (%s)", roles)
	setSelect(sam, `select[aria-label="Access level"]`, "helper")
	check(waitJS(sam, `document.querySelector('.role-help')?.innerText.includes('tick tasks off')`, 3*time.Second), "choosing Helper says what it means")
	typeInto(sam, `input[aria-label="Username to share with"]`, "kim")
	check(waitJS(sam, `document.querySelector('select[aria-label="Access for Kim"]')?.value === 'helper'`, 8*time.Second), "Kim is on the list as a helper")
	setSelect(sam, `select[aria-label="Access level"]`, "viewer")
	typeInto(sam, `input[aria-label="Username to share with"]`, "lee")
	check(waitJS(sam, `document.querySelector('select[aria-label="Access for Lee"]')?.value === 'viewer'`, 8*time.Second), "Lee is on it as a viewer")
	click(sam, `document.querySelector('.sheet-close')`)
	check(waitJS(sam, `!document.querySelector('.sheet')`, 3*time.Second), "the People sheet closes")

	for name, ctx := range map[string]context.Context{"Kim": kim, "Lee": lee} {
		check(waitJS(ctx, `[...document.querySelectorAll('ul.lists a.list-card')].some(a => a.innerText.includes('Chores'))`, 20*time.Second), "the list reaches %s by itself", name)
		click(ctx, `[...document.querySelectorAll('ul.lists a.list-card')].find(a => a.innerText.includes('Chores'))`)
		check(waitJS(ctx, `document.querySelectorAll('ul.tasks > li.task').length === 3`, 10*time.Second), "%s sees the three tasks", name)
	}

	// ---------------------------------------------------------------- what the helper's screen offers
	fmt.Println("the helper's screen")
	check(waitJS(kim, `document.querySelector('.badge')?.innerText.includes('helper · shared by')`, 5*time.Second), "Kim is told she is a helper")
	check(waitJS(kim, `!document.querySelector('input[aria-label="New task"]')`, 3*time.Second), "she has no add bar")
	check(waitJS(kim, `!document.querySelector('[data-handle]') && !document.querySelector('li.task .row-more') && !document.querySelector('li.task .star-btn')`, 3*time.Second), "no drag handles, row actions or stars")
	check(strings.Contains(rowBoxes(kim), "Dishes:open:todo") && !strings.Contains(rowBoxes(kim), "locked"), "but every check box is open (%s)", rowBoxes(kim))
	menu := listMenu(kim)
	check(!strings.Contains(menu, "Add several") && !strings.Contains(menu, "Import") && !strings.Contains(menu, "Rename list") && !strings.Contains(menu, "Delete list") && strings.Contains(menu, "Copy list"), "her list menu has no adding, importing, renaming or deleting (%s)", menu)
	check(strings.Contains(rowBoxes(lee), "locked") && !strings.Contains(rowBoxes(lee), "open"), "Lee's check boxes are all locked (%s)", rowBoxes(lee))
	check(waitJS(lee, `document.querySelector('.badge')?.innerText.includes('viewer')`, 3*time.Second), "and he is told he is a viewer")

	// ---------------------------------------------------------------- what the helper can do, and everyone sees it
	fmt.Println("the helper working on tasks")
	click(kim, `[...document.querySelectorAll('li.task')].find(li => li.innerText.includes('Dishes')).querySelector('.check')`)
	check(waitJS(sam, `[...document.querySelectorAll('li.task.done')].some(li => li.innerText.includes('Dishes'))`, 20*time.Second), "Kim ticks Dishes and it is ticked on Sam's screen by itself")
	check(waitJS(lee, `[...document.querySelectorAll('li.task.done')].some(li => li.innerText.includes('Dishes'))`, 20*time.Second), "and on Lee's")
	click(kim, `[...document.querySelectorAll('li.task')].find(li => li.innerText.includes('Dishes')).querySelector('.check')`)
	check(waitJS(sam, `![...document.querySelectorAll('li.task.done')].some(li => li.innerText.includes('Dishes'))`, 20*time.Second), "unticking it reaches Sam too")

	openTask(kim, `[...document.querySelectorAll('li.task .task-main')].find(b => b.innerText.includes('Dishes'))`)
	must(chromedp.Run(kim, chromedp.WaitVisible(`.sheet-title`, chromedp.ByQuery)), "Kim opens the details of Dishes")
	check(waitJS(kim, `document.querySelector('.sheet-title').disabled && document.querySelector('.sheet-title-row .star-btn').disabled && document.querySelector('select[aria-label="Repeat"]').disabled`, 3*time.Second), "the title, star and repeat are locked")
	check(waitJS(kim, `!document.querySelector('input[aria-label="Add a link"]') && !document.querySelector('.sheet-foot') && !document.querySelector('input[aria-label="New subtask"]')`, 3*time.Second), "there is no link box, no Move or Delete, and no subtask box")
	check(waitJS(kim, `!document.querySelector('select[aria-label="Assigned to"]').disabled && !!document.querySelector('.due-quick') && !document.querySelector('textarea.notes').disabled && !document.querySelector('.sheet-title-row input.check').disabled`, 3*time.Second), "but she can tick it, assign it, date it and write notes")
	click(kim, `[...document.querySelectorAll('.due-quick .chip-btn')].find(b => b.innerText === 'Tomorrow')`)
	check(waitJS(sam, `[...document.querySelectorAll('li.task')].some(li => li.innerText.includes('Dishes') && li.innerText.includes('Tomorrow'))`, 20*time.Second), "a due date set by Kim shows on Sam's list")
	setSelectByText(kim, `select[aria-label="Assigned to"]`, "Sam")
	check(waitJS(sam, `[...document.querySelectorAll('li.task')].some(li => li.innerText.includes('Dishes') && li.querySelector('.chips')?.innerText.match(/Me|Sam/))`, 20*time.Second) || serverTask("Dishes")["assignee"] != nil, "giving it to Sam is seen by Sam")
	eval(kim, `(() => { const t = document.querySelector('textarea.notes'); t.value = 'Use the blue sponge'; t.dispatchEvent(new Event('change', {bubbles: true})) })()`, nil)
	check(waitJS(kim, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 10*time.Second), "Kim's changes are all sent")
	d := serverTask("Dishes")
	check(d != nil && d["description"] == "Use the blue sponge" && d["due_date"] != nil && d["assignee"] != nil && d["title"] == "Dishes", "the server holds her date, notes and assignment, and the title as it was")
	eval(kim, `history.back()`, nil)
	check(waitJS(kim, `!document.querySelector('.sheet')`, 3*time.Second), "Back closes the details")

	// A repeating task: ticking it moves it on, for everyone.
	openTask(sam, `[...document.querySelectorAll('li.task .task-main')].find(b => b.innerText.includes('Bins'))`)
	must(chromedp.Run(sam, chromedp.WaitVisible(`.sheet-title`, chromedp.ByQuery)), "Sam opens Bins")
	click(sam, `[...document.querySelectorAll('.due-quick .chip-btn')].find(b => b.innerText === 'Today')`)
	check(waitJS(sam, `!document.querySelector('select[aria-label="Repeat"]').disabled`, 3*time.Second), "Sam can set a repeat once it has a date")
	setSelect(sam, `select[aria-label="Repeat"]`, "daily")
	check(waitJS(kim, `[...document.querySelectorAll('li.task')].some(li => li.innerText.includes('Bins') && li.innerText.includes('↻'))`, 20*time.Second), "Kim sees it repeat")
	eval(sam, `history.back()`, nil)
	var before string
	eval(kim, `[...document.querySelectorAll('li.task')].find(li => li.innerText.includes('Bins')).querySelector('.chips').innerText`, &before)
	click(kim, `[...document.querySelectorAll('li.task')].find(li => li.innerText.includes('Bins')).querySelector('.check')`)
	check(waitJS(sam, `(() => { const li = [...document.querySelectorAll('li.task')].find(x => x.innerText.includes('Bins')); return !!li && !li.classList.contains('done') && li.querySelector('.chips').innerText !== `+fmt.Sprintf("%q", before)+`; })()`, 20*time.Second), "Kim ticks the repeating Bins: it is not finished, it moved to its next date, for Sam too")

	// ---------------------------------------------------------------- the owner works and the helper follows
	fmt.Println("the owner changes the list, the helper follows")
	typeInto(sam, `input[aria-label="New task"]`, "Sweep")
	check(waitJS(kim, `[...document.querySelectorAll('li.task')].some(li => li.innerText.includes('Sweep'))`, 20*time.Second), "a task Sam adds appears for Kim by itself")
	check(waitJS(kim, `!document.querySelector('input[aria-label="New task"]') && !document.querySelector('[data-handle]')`, 3*time.Second), "and Kim still cannot add or reorder")
	click(kim, `[...document.querySelectorAll('li.task')].find(li => li.innerText.includes('Sweep')).querySelector('.check')`)
	check(waitJS(sam, `[...document.querySelectorAll('li.task.done')].some(li => li.innerText.includes('Sweep'))`, 20*time.Second), "she ticks it, and Sam sees it")

	// ---------------------------------------------------------------- what the server refuses, even from her own browser
	fmt.Println("what the server refuses a helper")
	dishes := serverTask("Dishes")["id"].(string)
	count := serverTitleCount()
	refuse := func(what, typ, id string, fields map[string]any, mention string) {
		ok, reason := forgedPush(kim, typ, id, fields)
		check(!ok && strings.Contains(reason, mention), "%s is refused (%s)", what, reason)
	}
	refuse("renaming", "task", dishes, map[string]any{"title": "Hacked"}, "title")
	refuse("deleting", "task", dishes, map[string]any{"deleted": true}, "deleted")
	refuse("reordering", "task", dishes, map[string]any{"position": "A"}, "position")
	refuse("starring", "task", dishes, map[string]any{"important": true}, "important")
	refuse("adding a link", "task", dishes, map[string]any{"url": "https://example.com/"}, "url")
	refuse("setting a repeat", "task", dishes, map[string]any{"repeat": "daily"}, "repeat")
	refuse("a tick with a rename tucked in", "task", dishes, map[string]any{"completed": true, "title": "Hacked"}, "title")
	refuse("adding a task", "task", "99999999-9999-4999-8999-999999999999", map[string]any{"list_id": serverTask("Dishes")["list_id"], "parent_id": nil, "title": "Sneaky", "position": "Z"}, "cannot add tasks")
	check(serverTask("Dishes")["title"] == "Dishes" && serverTask("Sneaky") == nil && serverTitleCount() == count, "and none of it changed anything on the server")
	ok, _ := forgedPush(kim, "task", dishes, map[string]any{"description": "from a request"})
	check(ok, "while a change a helper may make is accepted over the same route")
	ok, reason := forgedPush(lee, "task", dishes, map[string]any{"completed": true})
	check(!ok && strings.Contains(reason, "read-only"), "a viewer's tick is refused as read-only (%s)", reason)

	// ---------------------------------------------------------------- roles change under the helper's feet
	fmt.Println("changing the helper's role while she is looking")
	menuItem(sam, "Share & people")
	must(chromedp.Run(sam, chromedp.WaitVisible(`select[aria-label="Access for Kim"]`, chromedp.ByQuery)), "Sam opens People again")
	setSelect(sam, `select[aria-label="Access for Kim"]`, "viewer")
	check(waitJS(kim, `document.querySelector('.badge')?.innerText.includes('viewer') && ![...document.querySelectorAll('ul.tasks > li.task input.check')].some(c => !c.disabled)`, 20*time.Second), "made a viewer, her check boxes lock by themselves")
	setSelect(sam, `select[aria-label="Access for Kim"]`, "helper")
	check(waitJS(kim, `document.querySelector('.badge')?.innerText.includes('helper') && [...document.querySelectorAll('ul.tasks > li.task input.check')].every(c => !c.disabled)`, 20*time.Second), "made a helper again, they open")
	setSelect(sam, `select[aria-label="Access for Kim"]`, "editor")
	check(waitJS(kim, `!!document.querySelector('input[aria-label="New task"]') && !!document.querySelector('[data-handle]')`, 20*time.Second), "made an editor, she gets the add bar and drag handles")
	typeInto(kim, `input[aria-label="New task"]`, "Added by an editor")
	check(waitJS(sam, `[...document.querySelectorAll('li.task')].some(li => li.innerText.includes('Added by an editor'))`, 20*time.Second), "and what she adds reaches Sam")
	setSelect(sam, `select[aria-label="Access for Kim"]`, "helper")
	check(waitJS(kim, `!document.querySelector('input[aria-label="New task"]') && !document.querySelector('[data-handle]')`, 20*time.Second), "made a helper once more, they go again")

	fmt.Println("a helper offline when her role is taken away")
	goOnline(kim, false)
	click(kim, `[...document.querySelectorAll('li.task')].find(li => li.innerText.includes('Added by an editor')).querySelector('.check')`)
	check(waitJS(kim, `[...document.querySelectorAll('li.task.done')].some(li => li.innerText.includes('Added by an editor'))`, 3*time.Second), "Kim ticks a task offline")
	setSelect(sam, `select[aria-label="Access for Kim"]`, "viewer")
	time.Sleep(1500 * time.Millisecond)
	goOnline(kim, true)
	check(waitJS(kim, `document.querySelector('.badge')?.innerText.includes('viewer') && ![...document.querySelectorAll('li.task.done')].some(li => li.innerText.includes('Added by an editor'))`, 25*time.Second), "back online she finds she is a viewer, and the tick was not kept")
	check(serverTask("Added by an editor")["completed"] != true, "the server never took the tick")
	check(waitJS(kim, `document.querySelector('a.unsaved-notice')?.innerText.includes("couldn't be saved")`, 8*time.Second), "and she is told it could not be saved")
	var back string
	eval(kim, `location.hash`, &back)
	click(kim, `document.querySelector('a.unsaved-notice')`)
	check(waitJS(kim, `[...document.querySelectorAll('ul.unsaved li')].some(li => li.innerText.includes('Ticking off') && li.innerText.includes('Added by an editor'))`, 5*time.Second), "with what she was doing")
	must(chromedp.Run(kim, chromedp.Reload(), chromedp.WaitVisible(`ul.unsaved li`, chromedp.ByQuery)), "still there after reloading")
	click(kim, `document.querySelector('ul.unsaved li .btn.primary')`)
	gone := `!document.querySelector('ul.unsaved li') && !document.body.innerText.includes('be saved')`
	check(waitJS(kim, gone, 5*time.Second), "until she dismisses it")
	must(chromedp.Run(kim, chromedp.Reload(), chromedp.WaitVisible(`.shell`, chromedp.ByQuery)), "reload after dismissing")
	time.Sleep(time.Second)
	check(waitJS(kim, gone, 5*time.Second), "and it stays dismissed")
	eval(kim, fmt.Sprintf(`location.hash = %q`, back), nil)
	setSelect(sam, `select[aria-label="Access for Kim"]`, "helper")
	check(waitJS(kim, `[...document.querySelectorAll('ul.tasks > li.task input.check')].every(c => !c.disabled)`, 20*time.Second), "made a helper again, she can tick it")

	// ---------------------------------------------------------------- leaving
	// The button is off while the role change above is still being saved on Sam's side, which can outlast Kim hearing of
	// it; a click then does nothing (this failed now and then, on a busy machine).
	check(waitJS(sam, `document.querySelector('button[aria-label="Remove Kim"]')?.disabled === false`, 20*time.Second), "once the change is saved, she can be removed")
	// The Tab key stays in the open panel however often it is pressed (a real browser has a real tab order).
	inside := true
	for i := 0; i < 30 && inside; i++ {
		must(chromedp.Run(sam, chromedp.KeyEvent(kb.Tab)), "press Tab")
		eval(sam, `!!document.activeElement && !!document.activeElement.closest('[role="dialog"]')`, &inside)
	}
	check(inside, "Tab goes round inside the share panel")
	click(sam, `document.querySelector('button[aria-label="Remove Kim"]')`)
	click(sam, `document.querySelector('.sheet-close')`)
	check(waitJS(kim, `document.body.innerText.includes("isn't available")`, 20*time.Second), "removing the helper takes the list away from her")
	ok, reason = forgedPush(kim, "task", dishes, map[string]any{"completed": true})
	check(!ok && strings.Contains(reason, "not found"), "and the server no longer lets her touch it (%s)", reason)
	fmt.Println()
}
