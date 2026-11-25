package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/chromedp/chromedp"
)

// Everyone / Me / a person in real browsers, three people on one list. Other scenarios share the server, so only
// the tasks made here (their titles start "Me:") are looked at, and a count is compared with its own page.

// shownMe is the "Me:" tasks on screen, finished ones left out of the pages that only show open tasks.
const shownMe = `[...document.querySelectorAll('ul.tasks li.task .title')].map(t => t.textContent.trim()).filter(t => t.startsWith('Me:')).sort().join(', ')`

func shows(ctx context.Context, want, what string, a ...any) {
	ok := waitJS(ctx, fmt.Sprintf(`%s === %q`, shownMe, want), 8*time.Second)
	var got string
	if !ok {
		eval(ctx, shownMe, &got)
		got = " (shows: " + got + ")"
	}
	check(ok, "%s%s", fmt.Sprintf(what, a...), got)
}

func whoseTab(ctx context.Context, name string) {
	must(chromedp.Run(ctx, chromedp.WaitVisible(`.seg`, chromedp.ByQuery)), "the Everyone / Me control")
	click(ctx, fmt.Sprintf(`[...document.querySelectorAll('.seg > button')].find(b => b.innerText.trim() === %q)`, name))
}

// pickPerson narrows to one person through the People menu (offered when two or more others have tasks).
func pickPerson(ctx context.Context, name string) {
	must(chromedp.Run(ctx, chromedp.WaitVisible(`.seg .seg-more`, chromedp.ByQuery)), "the People menu")
	click(ctx, `document.querySelector('.seg .seg-more')`)
	click(ctx, fmt.Sprintf(`[...document.querySelectorAll('[role=menuitem].person')].find(b => b.querySelector('.person-name').innerText.trim() === %q)`, name))
}

func goTo(ctx context.Context, hash string) {
	eval(ctx, fmt.Sprintf(`location.hash = %q`, hash), nil)
}

// countMatchesPage compares the home page's Today number with how many rows the Today page then shows.
func countMatchesPage(ctx context.Context, who, choice string) {
	goTo(ctx, "#/")
	must(chromedp.Run(ctx, chromedp.WaitVisible(`a.view-card[href="#/today"]`, chromedp.ByQuery)), who+" goes home")
	time.Sleep(300 * time.Millisecond)
	var count, rows int
	eval(ctx, `Number(document.querySelector('a.view-card[href="#/today"] .view-count').textContent)`, &count)
	goTo(ctx, "#/today")
	must(chromedp.Run(ctx, chromedp.WaitVisible(`.result-count`, chromedp.ByQuery)), who+" opens Today")
	time.Sleep(300 * time.Millisecond)
	eval(ctx, `document.querySelectorAll('ul.results:not(.done-list) li.task').length`, &rows)
	check(count == rows, "%s's Today count matches the page with %s (%d on the home page, %d rows)", who, choice, count, rows)
}

func meScenarios() {
	tokenKim, tokenLee := os.Getenv("E2E_TOKEN_KIM"), os.Getenv("E2E_TOKEN_LEE")
	if tokenKim == "" || tokenLee == "" {
		fmt.Println("(no E2E_TOKEN_KIM or E2E_TOKEN_LEE: skipping the Me scenarios)")
		return
	}
	sam, closeSam := session(token)
	defer closeSam()
	kim, closeKim := session(tokenKim)
	defer closeKim()
	lee, closeLee := session(tokenLee)
	defer closeLee()

	fmt.Println("Everyone / Me: three people on one list")
	typeInto(sam, `input[aria-label="New list name"]`, "Me private")
	typeInto(sam, `input[aria-label="New task"]`, "Me: passport today")
	check(waitJS(sam, `[...document.querySelectorAll('li.task .title')].some(t => t.textContent.trim() === 'Me: passport')`, 5*time.Second), "Sam has a task on a list only he uses")
	goTo(sam, "#/")
	typeInto(sam, `input[aria-label="New list name"]`, "Me chores")
	must(chromedp.Run(sam, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "Sam enters Me chores")
	for _, t := range []string{"Me: nobody", "Me: lee", "Me: kim", "Me: sam"} { // new tasks go on top
		typeInto(sam, `input[aria-label="New task"]`, t+" today")
	}
	check(waitJS(sam, `document.querySelectorAll('ul.tasks > li.task').length === 4`, 5*time.Second), "and a shared list with four")
	var chores string
	eval(sam, `location.hash`, &chores)
	menuItem(sam, "Share & people")
	must(chromedp.Run(sam, chromedp.WaitVisible(`input[aria-label="Username to share with"]`, chromedp.ByQuery)), "Sam opens People")
	setSelect(sam, `select[aria-label="Access level"]`, "editor")
	typeInto(sam, `input[aria-label="Username to share with"]`, "kim")
	check(waitJS(sam, `!!document.querySelector('select[aria-label="Access for Kim"]')`, 8*time.Second), "Kim is on it")
	typeInto(sam, `input[aria-label="Username to share with"]`, "lee")
	check(waitJS(sam, `!!document.querySelector('select[aria-label="Access for Lee"]')`, 8*time.Second), "so is Lee")
	click(sam, `document.querySelector('.sheet-close')`)
	for _, p := range [][2]string{{"Me: sam", "Sam"}, {"Me: kim", "Kim"}, {"Me: lee", "Lee"}} {
		openTask(sam, fmt.Sprintf(`[...document.querySelectorAll('li.task .task-main')].find(b => b.innerText.includes(%q))`, p[0]))
		must(chromedp.Run(sam, chromedp.WaitVisible(`select[aria-label="Assigned to"]`, chromedp.ByQuery)), "details of "+p[0])
		eval(sam, fmt.Sprintf(`(() => { const s = document.querySelector('select[aria-label="Assigned to"]'); const o = [...s.options].find(x => x.textContent.trim().startsWith(%q)); s.value = o.value; s.dispatchEvent(new Event('change', {bubbles: true})) })()`, p[1]), nil)
		eval(sam, `history.back()`, nil)
		check(waitJS(sam, `!document.querySelector('.sheet')`, 5*time.Second), "%s is given to %s", p[0], p[1])
	}
	check(waitJS(sam, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 10*time.Second), "all of it is sent")

	fmt.Println("each person's Today")
	goTo(sam, "#/today")
	shows(sam, "Me: kim, Me: lee, Me: nobody, Me: passport, Me: sam", "with Everyone, Sam sees all five")
	whoseTab(sam, "Me")
	shows(sam, "Me: passport, Me: sam", "with Me, Sam sees his own and the one on his private list")
	whoseTab(sam, "Everyone")
	for name, c := range map[string]struct {
		ctx  context.Context
		want string
	}{"Kim": {kim, "Me: kim"}, "Lee": {lee, "Me: lee"}} {
		check(waitJS(c.ctx, `[...document.querySelectorAll('ul.lists .list-name')].some(n => n.textContent.includes('Me chores'))`, 20*time.Second), "the list reaches %s", name)
		goTo(c.ctx, "#/today")
		check(waitJS(c.ctx, fmt.Sprintf(`(%s).includes('Me: nobody')`, shownMe), 20*time.Second), "%s sees the shared tasks", name)
		whoseTab(c.ctx, "Me")
		shows(c.ctx, c.want, "with Me, %s sees only their own: not the unassigned one, not Sam's private one", name)
	}

	fmt.Println("the counts, and the choice being remembered")
	countMatchesPage(sam, "Sam", "Everyone")
	whoseTab(sam, "Me")
	countMatchesPage(sam, "Sam", "Me")
	countMatchesPage(kim, "Kim", "Me")
	eval(sam, `location.reload()`, nil)
	must(chromedp.Run(sam, chromedp.WaitVisible(`.seg`, chromedp.ByQuery)), "Sam reloads")
	shows(sam, "Me: passport, Me: sam", "Me is still on after a reload")
	goTo(sam, chores)
	shows(sam, "Me: sam", "and carries into the shared list")

	fmt.Println("adding while someone is showing")
	pickPerson(sam, "Kim")
	shows(sam, "Me: kim", "picking Kim shows only Kim's")
	check(waitJS(sam, `document.querySelector('input[aria-label="New task"]')?.placeholder === 'Add a task for Kim'`, 3*time.Second), "the add box says who it is for")
	typeInto(sam, `input[aria-label="New task"]`, "Me: for kim today")
	shows(sam, "Me: for kim, Me: kim", "what Sam adds stays on screen")
	shows(kim, "Me: for kim, Me: kim", "and arrives under Kim's own Me")
	goTo(kim, chores)
	shows(kim, "Me: for kim, Me: kim", "in the list too")
	check(waitJS(kim, `document.querySelector('input[aria-label="New task"]')?.placeholder === 'Add a task for you'`, 3*time.Second), "Kim's add box says it is for her")
	typeInto(kim, `input[aria-label="New task"]`, "Me: kim adds today")
	shows(kim, "Me: for kim, Me: kim, Me: kim adds", "what Kim adds stays on her screen")
	shows(sam, "Me: for kim, Me: kim, Me: kim adds", "and Sam, still showing Kim, gets it as hers")

	fmt.Println("clearing done tasks cannot reach what is not showing")
	click(kim, `[...document.querySelectorAll('li.task')].find(li => li.querySelector('.title')?.textContent.trim() === 'Me: kim').querySelector('.check')`)
	check(waitJS(sam, `[...document.querySelectorAll('li.task.done')].some(li => li.innerText.includes('Me: kim'))`, 20*time.Second), "Kim finishes one")
	whoseTab(sam, "Everyone")
	whoseTab(sam, "Me")
	shows(sam, "Me: sam", "Sam goes back to Me")
	click(sam, `[...document.querySelectorAll('li.task')].find(li => li.querySelector('.title')?.textContent.trim() === 'Me: sam').querySelector('.check')`)
	check(waitJS(sam, `!!document.querySelector('li.task.done')`, 5*time.Second), "and finishes his own")
	menu := listMenu(sam)
	check(strings.Contains(menu, "Clear done (1)") && !strings.Contains(menu, "Uncheck all"), "his menu counts one done task and does not offer Uncheck all (%s)", menu)
	menuItem(sam, "Clear done")
	check(waitJS(sam, `!document.querySelector('li.task.done') && !!document.querySelector('.sync-dot[data-pending="0"]')`, 10*time.Second), "Clear done runs and is sent")
	check(serverTask("Me: sam") == nil, "his own is gone")
	k := serverTask("Me: kim")
	check(k != nil && k["completed"] == true, "Kim's finished task is untouched on the server")
	check(serverTask("Me: nobody") != nil && serverTask("Me: lee") != nil, "and so is everything else")
	whoseTab(sam, "Everyone")

	fmt.Println("recent activity: what the others did")
	goTo(sam, "#/")
	click(sam, `document.querySelector('button[aria-label="Account"]')`)
	click(sam, `[...document.querySelectorAll('[role=menuitem]')].find(b => b.innerText.trim() === 'Recent activity')`)
	// Other scenarios share the server and this one adds several alike, so look inside folded rows too.
	const said = `[...document.querySelectorAll('ul.activity > li')].map(li => li.textContent.replace(/\s+/g, ' ')).join(' | ')`
	check(waitJS(sam, `(`+said+`).includes('Kim completed “Me: kim”') && (`+said+`).includes('Me chores')`, 10*time.Second), "Sam sees from the account menu that Kim completed her task, and in which list")
	check(waitJS(sam, `!/(^|\| )You /.test(`+said+`)`, 3*time.Second), "his own changes are left out at first")
	click(sam, `[...document.querySelectorAll('.search-box .btn')].find(b => b.innerText.startsWith('Filters'))`)
	setSelect(sam, `select[aria-label="Whose changes"]`, "all")
	check(waitJS(sam, `/(^|\| )You /.test(`+said+`)`, 5*time.Second), "and Everyone adds them")
	setSelect(sam, `select[aria-label="Kind of change"]`, "completed")
	check(waitJS(sam, `(`+said+`).includes('completed') && !/ added | gave /.test(`+said+`)`, 5*time.Second), "narrowing to Completed leaves only completions")
	typeText := `(() => { const i = document.querySelector('input[aria-label="Filter by task name"]'); i.value = 'me: kim'; i.dispatchEvent(new Event('input', {bubbles: true})) })()`
	eval(sam, typeText, nil)
	setSelect(sam, `select[aria-label="When"]`, "today")
	check(waitJS(sam, `(`+said+`).includes('Me: kim') && !(`+said+`).includes('Me: sam')`, 5*time.Second), "typing a name and picking Today narrows further")
	goTo(kim, "#/activity")
	check(waitJS(kim, `(`+said+`).includes('Sam gave') && (`+said+`).includes('to you')`, 10*time.Second), "Kim sees that Sam gave her a task")
}
