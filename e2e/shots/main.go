// Command shots seeds realistic data through the real API and photographs the
// app's screens in a phone-sized browser, so design work starts from what a
// person actually sees.
//
//	./shots.sh <output-dir> [light|dark]
package main

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

var (
	base       = os.Getenv("E2E_BASE")
	tokenSam   = os.Getenv("E2E_TOKEN")
	tokenKim   = os.Getenv("E2E_TOKEN_KIM")
	tokenOlga  = os.Getenv("E2E_TOKEN_OLGA")
	tokenLee = os.Getenv("E2E_TOKEN_LEE")
	tokenVera  = os.Getenv("E2E_TOKEN_VERA")
	counter    int
	wall       = time.Now().UnixMilli()
)

func stamp() string {
	counter++
	return fmt.Sprintf("%013x-%04x-shots", wall, counter)
}

func f(v any) map[string]any { return map[string]any{"value": v, "stamp": stamp()} }

func change(typ, id string, kv ...any) map[string]any {
	fields := map[string]any{}
	for i := 0; i < len(kv); i += 2 {
		fields[kv[i].(string)] = f(kv[i+1])
	}
	return map[string]any{"type": typ, "id": id, "fields": fields}
}

var idn int

func id() string {
	idn++
	return fmt.Sprintf("00000000-0000-4000-8000-%012x", 0x5000+idn)
}

func call(token, method, path string, body any) {
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, base+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: "todone_session", Value: token})
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		panic(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	if res.StatusCode >= 300 {
		panic(fmt.Sprintf("%s %s: %d %s", method, path, res.StatusCode, data))
	}
	if strings.Contains(string(data), `"ok":false`) {
		panic(fmt.Sprintf("push rejected: %s", data))
	}
}

// reminderID mirrors the app: a UUIDv5 (OID namespace) of "userID|taskID".
func reminderID(user, task string) string {
	ns := []byte{0x6b, 0xa7, 0xb8, 0x12, 0x9d, 0xad, 0x11, 0xd1, 0x80, 0xb4, 0x00, 0xc0, 0x4f, 0xd4, 0x30, 0xc8}
	h := sha1.Sum(append(ns, []byte(user+"|"+task)...))
	d := h[:16]
	d[6] = (d[6] & 0x0f) | 0x50
	d[8] = (d[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", d[0:4], d[4:6], d[6:8], d[8:10], d[10:16])
}

func me(token string) string {
	req, _ := http.NewRequest("GET", base+"/api/me", nil)
	req.AddCookie(&http.Cookie{Name: "todone_session", Value: token})
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		panic(err)
	}
	defer res.Body.Close()
	var m struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(res.Body).Decode(&m)
	return m.ID
}

func push(token string, cs ...map[string]any) {
	call(token, "POST", "/api/sync/push", map[string]any{"changes": cs})
}

func seed() {
	pos := func(i int) string { return string(rune('A'+i)) + "V" }
	list := func(tok, name string, tasks ...[]any) (string, []string) {
		lid := id()
		cs := []map[string]any{change("list", lid, "name", name)}
		var ids []string
		for i, t := range tasks {
			tid := id()
			ids = append(ids, tid)
			kv := []any{"list_id", lid, "parent_id", nil, "title", t[0], "position", pos(i)}
			if len(t) > 1 && t[1] == true {
				kv = append(kv, "completed", true)
			}
			if len(t) > 2 && t[2] != nil {
				kv = append(kv, "due_date", t[2])
			}
			cs = append(cs, change("task", tid, kv...))
		}
		push(tok, cs...)
		return lid, ids
	}
	sub := func(tok, lid, parent, title string, done bool, i int) string {
		kv := []any{"list_id", lid, "parent_id", parent, "title", title, "position", pos(i)}
		if done {
			kv = append(kv, "completed", true)
		}
		tid := id()
		push(tok, change("task", tid, kv...))
		return tid
	}

	gl, gt := list(tokenSam, "Groceries",
		[]any{"Milk"}, []any{"Eggs"}, []any{"Bread", true}, []any{"Shoprite"}, []any{"Costco", false, "2026-11-10"}, []any{"Pay vet bill"})
	sub(tokenSam, gl, gt[3], "Bananas", false, 0)
	sub(tokenSam, gl, gt[3], "Apples", false, 1)
	sub(tokenSam, gl, gt[3], "Yogurt", true, 2)
	push(tokenSam, change("reminder", reminderID(me(tokenSam), gt[5]), "task_id", gt[5], "remind_at", time.Now().Add(-2*time.Hour).UTC().Format(time.RFC3339)))

	list(tokenSam, "Weekend plans", []any{"Call the plumber"}, []any{"Mow the lawn", false, "2026-12-06"}, []any{"Book dinner"})
	list(tokenSam, "Packing for Boston", []any{"Passports", true}, []any{"Chargers", true}, []any{"Rain jackets", true})
	list(tokenSam, "Ideas")

	// A plan four levels deep, like a birthday party checklist.
	pl, pt := list(tokenSam, "Birthday Party", []any{"Open decisions"}, []any{"Party preparation"}, []any{"After the party"})
	clothes := sub(tokenSam, pl, pt[0], "Alex's clothes", false, 0)
	sub(tokenSam, pl, clothes, "Shirt", true, 0)
	sub(tokenSam, pl, clothes, "White loafers", false, 1)
	sub(tokenSam, pl, pt[0], "Gift card box", false, 1)
	music := sub(tokenSam, pl, pt[0], "Music", true, 2)
	sub(tokenSam, pl, music, "Playlist from Jordan", true, 0)
	week := sub(tokenSam, pl, pt[1], "Week of the party", true, 0)
	sub(tokenSam, pl, week, "Order cake from ShopRite on 46", true, 0)
	dayOf := sub(tokenSam, pl, pt[1], "Day of the party", false, 1)
	atHome := sub(tokenSam, pl, dayOf, "At home", false, 0)
	sub(tokenSam, pl, atHome, "Order 3 pies", false, 0)
	sub(tokenSam, pl, atHome, "Set up the bar", false, 1)
	sub(tokenSam, pl, atHome, "Napkins, plates, forks", false, 2)
	sub(tokenSam, pl, dayOf, "Pictures at the venue", false, 1)
	sub(tokenSam, pl, pt[2], "Pick up the car", false, 0)
	push(tokenSam, change("task", pt[1], "due_date", time.Now().Add(72*time.Hour).Format("2006-01-02")))

	// The party is shared with four people, and work due today is given out among them.
	if tokenOlga != "" {
		for _, who := range []string{"kim", "olga", "lee", "vera"} {
			call(tokenSam, "PUT", "/api/lists/"+pl+"/members/"+who, map[string]string{"role": "editor"})
		}
		due := time.Now().Format("2006-01-02")
		give := func(tid, tok string) {
			kv := []any{"due_date", due}
			if tok != "" {
				kv = append(kv, "assignee", me(tok))
			}
			push(tokenSam, change("task", tid, kv...))
		}
		give(pt[0], tokenKim)
		give(atHome, tokenKim)
		give(clothes, tokenLee)
		give(pt[2], tokenOlga)
		give(week, tokenVera)
		give(dayOf, "")
	}

	// 1.30: very long names everywhere, so a layout that only works for short ones shows up.
	longT := "Renew the registration for the family minivan and also ask the garage about the strange rattling noise from the back left wheel before the long trip"
	ll, lt := list(tokenSam, "Everything we need to sort out before the big family reunion at the lake house in August",
		[]any{longT, false, time.Now().Add(-24 * time.Hour).Format("2006-01-02")},
		[]any{"https://example.com/a/very/long/link/with/no/spaces/that/keeps/going/and/going/and/going/forever?x=1234567890abcdef"},
		[]any{"Supercalifragilisticexpialidocious_Pneumonoultramicroscopicsilicovolcanoconiosis_Hippopotomonstrosesquippedaliophobia"},
		[]any{"Short one"})
	sub(tokenSam, ll, lt[0], "Ask whether the garage can also check the brakes, the tyre pressure and the spare wheel while the car is in", false, 0)
	push(tokenSam, change("reminder", reminderID(me(tokenSam), lt[0]), "task_id", lt[0], "remind_at", time.Now().Add(-30*time.Minute).UTC().Format(time.RFC3339)))

	kl, kt := list(tokenKim, "Family chores", []any{"Take out recycling"}, []any{"Walk the dog", true}, []any{"Fold laundry"})
	call(tokenKim, "PUT", "/api/lists/"+kl+"/members/sam", map[string]string{"role": "editor"})
	// Due today on a shared list: one is Kim's, one is mine, and Milk (on my own list) is nobody's.
	today := time.Now().Format("2006-01-02")
	push(tokenKim, change("task", kt[0], "due_date", today, "assignee", me(tokenKim)), change("task", kt[2], "due_date", today, "assignee", me(tokenSam)))
	push(tokenSam, change("task", gt[0], "due_date", today), change("task", gt[5], "due_date", time.Now().Add(-48*time.Hour).Format("2006-01-02")))
}

func main() {
	if len(os.Args) < 2 || base == "" || tokenSam == "" {
		fmt.Println("usage: shots <out-dir> [light|dark]  (E2E_BASE, E2E_TOKEN, E2E_TOKEN_KIM)")
		os.Exit(2)
	}
	out := os.Args[1]
	scheme := "light"
	if len(os.Args) > 2 {
		scheme = os.Args[2]
	}
	_ = os.MkdirAll(out, 0o755)
	seed()

	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath("/usr/bin/google-chrome"), chromedp.Flag("no-sandbox", true), chromedp.Flag("headless", true))
	actx, c1 := chromedp.NewExecAllocator(context.Background(), opts...)
	defer c1()
	ctx, c2 := chromedp.NewContext(actx)
	defer c2()
	ctx, c3 := context.WithTimeout(ctx, 150*time.Second)
	defer c3()

	must := func(err error, what string) {
		if err != nil {
			fmt.Printf("FATAL %s: %v\n", what, err)
			os.Exit(1)
		}
	}
	must(chromedp.Run(ctx, network.Enable(),
		emulation.SetDeviceMetricsOverride(shotWidth(), shotHeight(), 2, shotWidth() < 700),
		emulation.SetEmulatedMedia().WithFeatures([]*emulation.MediaFeature{{Name: "prefers-color-scheme", Value: scheme}}),
		chromedp.ActionFunc(func(c context.Context) error {
			return network.SetCookie("todone_session", tokenSam).WithURL(base).WithHTTPOnly(true).Do(c)
		}),
		chromedp.Navigate(base+"/")), "open")

	wait := func(js string) {
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			var ok bool
			_ = chromedp.Run(ctx, chromedp.Evaluate(js, &ok))
			if ok {
				return
			}
			time.Sleep(150 * time.Millisecond)
		}
	}
	shot := func(name string) {
		time.Sleep(500 * time.Millisecond)
		var buf []byte
		must(chromedp.Run(ctx, chromedp.CaptureScreenshot(&buf)), "screenshot "+name)
		p := filepath.Join(out, name+".png")
		must(os.WriteFile(p, buf, 0o644), "write")
		fmt.Println("wrote", p)
	}
	eval := func(js string) { _ = chromedp.Run(ctx, chromedp.Evaluate(js, nil)) }

	wait(`document.body.innerText.includes('Groceries')`)
	wait(`!!document.querySelector('.bell')`)
	shot("1-lists")

	eval(`[...document.querySelectorAll('.group-head')].find(b => b.innerText.includes('Completed'))?.click()`)
	shot("1b-lists-completed-open")

	eval(`[...document.querySelectorAll('a.list-card')].find(a => a.innerText.includes('Groceries'))?.click()`)
	wait(`document.querySelectorAll('li.task').length > 3`)
	shot("2-list")

	eval(`[...document.querySelectorAll('.group-head')].find(b => b.innerText.includes('Completed'))?.click()`)
	shot("2b-list-completed-open")

	// Costco has nothing under it, so tapping it opens its details (Shoprite has subtasks: tapping that goes into it).
	eval(`[...document.querySelectorAll('.task-main')].find(b => b.innerText.includes('Costco'))?.click()`)
	wait(`!!document.querySelector('.sheet')`)
	shot("3-task-sheet")

	// Due, repeat and reminders: a date, a "due day" reminder and one for an hour from now, with the Repeat row open.
	eval(`document.querySelector('.zoom-details')?.click()`)
	wait(`!!document.querySelector('.when-section')`)
	eval(`[...document.querySelectorAll('.due-quick .chip-btn')].find(b => b.innerText === 'Tomorrow')?.click()`)
	eval(`[...document.querySelectorAll('.presets[aria-label="Remind me"] .chip-btn')].find(b => b.innerText.startsWith('On the due day'))?.click()`)
	eval(`document.querySelector('.rem-section')?.scrollIntoView({block: 'start'})`)
	shot("3a-due-day-time-row")
	eval(`document.querySelector('.due-day-row .rem-set')?.click()`)
	eval(`[...document.querySelectorAll('.presets[aria-label="Remind me"] .chip-btn')].find(b => b.innerText === 'In 1 hour')?.click()`)
	eval(`document.querySelector('.repeat-row')?.click()`)
	eval(`document.querySelector('.when-section')?.scrollIntoView({block: 'start'})`)
	shot("3b-due-and-reminders")
	eval(`[...document.querySelectorAll('.presets[aria-label="Remind me"] .chip-btn')].find(b => b.innerText.startsWith('Pick date'))?.click()`)
	eval(`document.querySelector('.rem-section')?.scrollIntoView({block: 'start'})`)
	shot("3c-reminder-picker")
	eval(`document.querySelector('.sheet-close')?.click()`)
	wait(`!document.querySelector('.sheet')`)

	eval(`history.back()`)
	wait(`!document.querySelector('.sheet')`)
	eval(`document.querySelector('button[aria-label="List options"]')?.click()`)
	shot("4-list-menu")

	eval(`location.hash = '#/reminders'`)
	wait(`document.body.innerText.includes('Reminders')`)
	shot("5-reminders")

	// The smart views, search and settings.
	eval(`location.hash = '#/today'`)
	wait(`document.body.innerText.includes('Today')`)
	shot("12-today")
	if tokenOlga != "" {
		eval(`document.querySelector('.seg .seg-more')?.click()`)
		time.Sleep(300 * time.Millisecond)
		shot("12b-today-people-menu")
		eval(`document.querySelector('[role="menuitem"].person')?.click()`)
		time.Sleep(300 * time.Millisecond)
		shot("12c-today-one-person")
		eval(`location.hash = '#/'`)
		time.Sleep(300 * time.Millisecond)
		eval(`[...document.querySelectorAll('a.list-card')].find(a => a.innerText.includes('Birthday Party'))?.click()`)
		wait(`document.body.innerText.includes('Open decisions')`)
		shot("12d-party-list-people")
		eval(`location.hash = '#/today'`)
		wait(`document.body.innerText.includes('Today')`)
	}
	eval(`location.hash = '#/important'`)
	wait(`document.body.innerText.includes('Important')`)
	shot("13-important")
	eval(`location.hash = '#/search'`)
	wait(`!!document.querySelector('input[aria-label="Search"]')`)
	shot("14-search")
	eval(`location.hash = '#/connect'`)
	wait(`!!document.querySelector('.connect')`)
	shot("15-connect")
	eval(`window.scrollTo(0, 700); document.scrollingElement.scrollTop = 700`)
	shot("15b-connect-scrolled")
	eval(`document.scrollingElement.scrollTop = 0; [...document.querySelectorAll('.tabs .tab')].find(b => b.innerText.includes('API'))?.click()`)
	wait(`!!document.querySelector('.connect-facts')`)
	shot("15c-connect-api")
	eval(`document.querySelector('input[aria-label="Name for the key"]').focus()`)
	eval(`(() => { const i = document.querySelector('input[aria-label="Name for the key"]'); Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set.call(i, 'Nightly backup'); i.dispatchEvent(new Event('input', { bubbles: true })); })()`)
	eval(`document.querySelector('.connect form button[type=submit]').click()`)
	wait(`!!document.querySelector('.token-box')`)
	eval(`document.querySelector('.token-box').scrollIntoView({block: 'start'})`)
	shot("15d-connect-api-newkey")
	eval(`document.scrollingElement.scrollTop = 99999`)
	shot("15e-connect-api-bottom")
	// a key that was made and used, so the page has activity to show
	eval(`fetch('/api/v1/keys', {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify({label: 'Nightly backup', scopes: ['read']})}).then(r => r.json()).then(k => fetch('/api/v1/me', {headers: {Authorization: 'Bearer ' + k.token, 'X-Forwarded-For': '203.0.113.7'}}))`)
	time.Sleep(800 * time.Millisecond)
	eval(`location.hash = '#/settings'`)
	eval(`location.hash = '#/connect'`)
	wait(`!!document.querySelector('.key-history')`)
	eval(`document.querySelector('.key-history').setAttribute('open', ''); document.querySelector('.key-history').scrollIntoView({block: 'start'})`)
	shot("15g-key-activity")
	eval(`location.href = '/api/docs'`)
	wait(`document.querySelectorAll('.swagger-ui .opblock').length > 10`)
	shot("15f-api-reference")
	eval(`location.href = '/#/settings'`)
	wait(`document.body.innerText.includes('Your day')`)
	shot("16-settings")
	eval(`location.hash = '#/activity'`)
	wait(`document.body.innerText.includes('Activity')`)
	shot("16e-activity")
	eval(`document.querySelector('.search-box .btn')?.click()`)
	eval(`(() => { const s = document.querySelector('select[aria-label="Whose changes"]'); s.value = 'all'; s.dispatchEvent(new Event('change', {bubbles: true})) })()`)
	shot("16f-activity-all")
	eval(`location.hash = '#/'`)
	wait(`!!document.querySelector('.view-card')`)
	eval(`location.hash = '#/settings/sharing'`)
	wait(`!!document.querySelector('.share-pref')`)
	shot("16b-settings-lower")
	eval(`location.hash = '#/help'`)
	wait(`!!document.querySelector('.help')`)
	shot("16c-help")
	eval(`document.querySelectorAll('.help details')[1].open = true`)
	shot("16d-help-voice")

	// Nested tasks: a plan four levels deep.
	eval(`location.hash = '#/'`)
	wait(`document.body.innerText.includes('Birthday Party')`)
	eval(`[...document.querySelectorAll('a.list-card')].find(a => a.innerText.includes('Birthday Party'))?.click()`)
	wait(`document.querySelectorAll('li.task').length >= 3`)
	shot("6-nested-collapsed")
	// Go in a level at a time: each task's subtasks become the page.
	eval(`[...document.querySelectorAll('li.task')].find(li => li.querySelector(':scope > .task-line .title')?.innerText === 'Party preparation')?.querySelector(':scope > .task-line .task-main')?.click()`)
	time.Sleep(300 * time.Millisecond)
	eval(`[...document.querySelectorAll('li.task')].find(li => li.querySelector(':scope > .task-line .title')?.innerText === 'Day of the party')?.querySelector(':scope > .task-line .task-main')?.click()`)
	time.Sleep(300 * time.Millisecond)
	eval(`[...document.querySelectorAll('li.task')].find(li => li.querySelector(':scope > .task-line .title')?.innerText === 'At home')?.querySelector(':scope > .task-line .task-main')?.click()`)
	time.Sleep(300 * time.Millisecond)
	shot("7-nested-expanded")

	eval(`[...document.querySelectorAll('.task-main')].find(b => b.innerText.includes('Order 3 pies'))?.click()`)
	wait(`!!document.querySelector('.sheet .crumbs')`)
	shot("8-deep-task-sheet")

	eval(`history.back()`)
	wait(`!document.querySelector('.sheet')`)
	// Back up to the top of the list (the first step of the trail), then into Party preparation and its details.
	eval(`document.querySelector('.zoom-crumbs a')?.click()`)
	wait(`!document.querySelector('.zoom-head')`)
	eval(`[...document.querySelectorAll('.task-main')].find(b => b.innerText.includes('Party preparation'))?.click()`)
	wait(`!!document.querySelector('.zoom-details')`)
	eval(`document.querySelector('.zoom-details')?.click()`)
	wait(`!!document.querySelector('.sheet .sheet-title')`)
	shot("9-task-with-nested-subtasks")

	eval(`history.back()`)
	wait(`!document.querySelector('.sheet')`)
	eval(`document.querySelector('.zoom-crumbs a')?.click()`)
	wait(`!document.querySelector('.zoom-head')`)
	eval(`document.querySelector('button[aria-label="List options"]')?.click()`)
	shot("10-list-menu-nested")
	eval(`[...document.querySelectorAll('[role="menuitem"]')].find(b => b.innerText.includes('Import a checklist'))?.click()`)
	wait(`!!document.querySelector('.import textarea')`)
	eval(`(() => { const t = document.querySelector('.import textarea'); t.value = '# Moving\n- [ ] Boxes\n    - [x] Kitchen\n    - [ ] Books\n- [ ] Truck\n    - [ ] Reserve\n        - [ ] Call before 5pm\n            - [ ] Ask about the ramp\n                - [ ] Deposit'; t.dispatchEvent(new Event('input', { bubbles: true })); })()`)
	shot("11-import-checklist")

	// Quick actions on a task, and picking several.
	eval(`location.hash = '#/'`)
	wait(`!!document.querySelector('a.list-card')`)
	eval(`[...document.querySelectorAll('a.list-card')].find(a => a.innerText.includes('Weekend plans'))?.click()`)
	wait(`!!document.querySelector('li.task .task-line')`)
	eval(`document.querySelector('li.task .task-line')?.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true }))`)
	wait(`!!document.querySelector('.actions')`)
	shot("12-task-actions")
	eval(`[...document.querySelectorAll('.action-list button')].find(b => b.innerText.includes('Select tasks'))?.click()`)
	wait(`!!document.querySelector('.select-bar')`)
	eval(`[...document.querySelectorAll('li.task .task-main')].slice(1, 3).forEach(b => b.click())`)
	shot("13-select-several")

	// 1.6: Move… (list, then place), Trash, list appearance.
	eval(`document.querySelector('.select-bar button[aria-label="Move the selected tasks to another list"]')?.click()`)
	wait(`!!document.querySelector('[role="menuitem"]')`)
	shot("14-select-move-lists")
	eval(`document.querySelector('[role="menuitem"]')?.click()`)
	wait(`!!document.querySelector('[aria-label^="Place in"]')`)
	shot("15-select-move-place")
	eval(`window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))`)
	eval(`document.querySelector('.select-bar button[aria-label="Cancel selecting"]')?.click()`)
	eval(`document.querySelector('li.task .task-line')?.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true }))`)
	wait(`!!document.querySelector('.actions')`)
	eval(`[...document.querySelectorAll('.action-list button')].find(b => b.innerText.includes('Move…'))?.click()`)
	wait(`!!document.querySelector('[aria-label="Move to"]')`)
	shot("16-task-move-lists")
	eval(`window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))`)
	eval(`location.hash = '#/trash'`)
	wait(`!!document.querySelector('.trash, .empty-state')`)
	shot("17-trash")

	// Menus at each level: the list, inside a task, and on a subtask.
	eval(`location.hash = '#/'`)
	wait(`!!document.querySelector('a.list-card')`)
	eval(`[...document.querySelectorAll('a.list-card')].find(a => a.innerText.includes('Birthday Party'))?.click()`)
	wait(`!!document.querySelector('li.task .task-line')`)
	eval(`document.querySelector('button[aria-label="List options"]')?.click()`)
	shot("20-menu-list-level")
	eval(`document.querySelector('button[aria-label="List options"]')?.click()`)
	eval(`document.querySelector('li.task .zoom-go')?.click()`)
	wait(`!!document.querySelector('.zoom-head')`)
	eval(`document.querySelector('button[aria-label="List options"]')?.click()`)
	shot("21-menu-inside-task")
	eval(`document.querySelector('button[aria-label="List options"]')?.click()`)
	eval(`document.querySelector('li.task .task-line')?.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true }))`)
	wait(`!!document.querySelector('.actions')`)
	shot("22-actions-on-subtask")
	eval(`window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))`)
	eval(`document.querySelector('.zoom-details')?.click()`)
	wait(`!!document.querySelector('.sheet .sheet-foot')`)
	eval(`document.querySelector('.sheet .sheet-foot')?.scrollIntoView()`)
	shot("23-details-of-task")

	// The account menu, and the selection bar's Date menu.
	eval(`window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))`)
	eval(`location.hash = '#/'`)
	wait(`!!document.querySelector('button[aria-label="Account"]')`)
	eval(`document.querySelector('button[aria-label="Account"]')?.click()`)
	shot("24-account-menu")
	eval(`document.querySelector('button[aria-label="Account"]')?.click()`)
	eval(`[...document.querySelectorAll('a.list-card')].find(a => a.innerText.includes('Weekend plans'))?.click()`)
	wait(`!!document.querySelector('li.task .task-line')`)
	eval(`document.querySelector('li.task .task-line')?.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true }))`)
	wait(`!!document.querySelector('.actions')`)
	eval(`[...document.querySelectorAll('.action-list button')].find(b => b.innerText.includes('Select tasks'))?.click()`)
	wait(`!!document.querySelector('.select-bar')`)
	eval(`document.querySelector('.select-bar button[aria-label="Schedule the selected tasks"]')?.click()`)
	shot("25-select-date-menu")

	// 1.30: the same screens with very long names.
	eval(`window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))`)
	eval(`location.hash = '#/'`)
	wait(`!!document.querySelector('a.list-card')`)
	shot("30-long-home")
	eval(`[...document.querySelectorAll('a.list-card')].find(a => a.innerText.includes('big family reunion'))?.click()`)
	wait(`document.querySelectorAll('li.task').length >= 4`)
	shot("31-long-list")
	eval(`[...document.querySelectorAll('li.task')].find(li => li.innerText.includes('Renew the registration'))?.querySelector(':scope > .task-line .task-main')?.click()`)
	wait(`!!document.querySelector('.zoom-head')`)
	shot("32-long-zoom")
	eval(`document.querySelector('.zoom-details')?.click()`)
	wait(`!!document.querySelector('.sheet .sheet-foot')`)
	shot("33-long-sheet")
	eval(`history.back()`)
	wait(`!document.querySelector('.sheet')`)
	eval(`document.querySelector('.zoom-crumbs a')?.click()`)
	wait(`!document.querySelector('.zoom-head')`)
	eval(`document.querySelector('li.task .task-line')?.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true }))`)
	wait(`!!document.querySelector('.actions')`)
	eval(`[...document.querySelectorAll('.action-list button')].find(b => b.innerText.includes('Select tasks'))?.click()`)
	wait(`!!document.querySelector('.select-bar')`)
	eval(`[...document.querySelectorAll('li.task .task-main')].slice(0, 2).forEach(b => b.click())`)
	shot("34-long-select")
	eval(`location.hash = '#/reminders'`)
	wait(`document.body.innerText.includes('Reminders')`)
	shot("35-long-reminders")
	eval(`location.hash = '#/today'`)
	time.Sleep(600 * time.Millisecond)
	shot("36-long-today")
	eval(`location.hash = '#/connect'`)
	wait(`document.body.innerText.includes('Connect')`)
	shot("37-long-connect")
}

// shotWidth and shotHeight are the screen size photographed: a phone by default; SHOTS_W / SHOTS_H (for example
// 1280 and 800) show how the app uses a wide screen.
func shotWidth() int64  { return envInt("SHOTS_W", 390) }
func shotHeight() int64 { return envInt("SHOTS_H", 844) }

func envInt(k string, def int64) int64 {
	var n int64
	if _, err := fmt.Sscan(os.Getenv(k), &n); err != nil || n <= 0 {
		return def
	}
	return n
}
