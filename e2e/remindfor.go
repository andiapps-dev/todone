package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/chromedp/chromedp"
)

// remindForScenarios: a reminder made for the person a task is given to, in real browsers for two people. It shows in
// the owner's details as going to the other person, shows up for the other person as "from" the owner, follows the task
// when it changes hands, and is the other person's to remove.
func remindForScenarios() {
	tokenKim := os.Getenv("E2E_TOKEN_KIM")
	if tokenKim == "" {
		fmt.Println("(no E2E_TOKEN_KIM: skipping the reminders-for-someone scenarios)")
		return
	}
	fmt.Println("a reminder for the person the task is given to")
	sam, closeSam := session(token)
	defer closeSam()
	kim, closeKim := session(tokenKim)
	defer closeKim()

	typeInto(sam, `input[aria-label="New list name"]`, "Meds")
	must(chromedp.Run(sam, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "Sam enters Meds")
	typeInto(sam, `input[aria-label="New task"]`, "Amoxicillin")
	check(waitJS(sam, `document.querySelectorAll('ul.tasks > li.task').length === 1`, 3*time.Second), "a task to take")
	menuItem(sam, "Share & people")
	must(chromedp.Run(sam, chromedp.WaitVisible(`input[aria-label="Username to share with"]`, chromedp.ByQuery)), "Sam opens People")
	typeInto(sam, `input[aria-label="Username to share with"]`, "kim")
	check(waitJS(sam, `document.querySelector('select[aria-label="Access for Kim"]')?.value === 'editor'`, 8*time.Second), "Kim is on the list as an editor")
	click(sam, `document.querySelector('.sheet-close')`)
	check(waitJS(sam, `!document.querySelector('.sheet')`, 3*time.Second), "the People sheet closes")
	check(waitJS(kim, `[...document.querySelectorAll('ul.lists a.list-card')].some(a => a.innerText.includes('Meds'))`, 20*time.Second), "the list reaches Kim")
	click(kim, `[...document.querySelectorAll('ul.lists a.list-card')].find(a => a.innerText.includes('Meds'))`)
	check(waitJS(kim, `document.querySelectorAll('ul.tasks > li.task').length === 1`, 10*time.Second), "Kim sees the task")

	// Sam gives the task to Kim, and makes a reminder: the popup asks whom it is for, and says Kim.
	openTask(sam, `document.querySelector('li.task .task-main')`)
	must(chromedp.Run(sam, chromedp.WaitVisible(`.sheet-title`, chromedp.ByQuery)), "Sam opens the details")
	check(waitJS(sam, `!!document.querySelector('.add-reminder')`, 3*time.Second), "with a way to add a reminder")
	setSelectByText(sam, `select[aria-label="Assigned to"]`, "Kim")
	click(sam, `document.querySelector('.add-reminder')`)
	check(waitJS(sam, `[...document.querySelectorAll('.rem-for .seg button')].map(b => b.textContent.trim()).join('|') === 'Me|Kim'`, 3*time.Second), "the reminder popup offers Me or Kim")
	check(waitJS(sam, `document.querySelector('.rem-for .seg button[aria-pressed="true"]')?.textContent.trim() === 'Kim'`, 2*time.Second), "Kim is chosen to begin with")
	click(sam, `[...document.querySelectorAll('.rem-popup .when-item')].find(b => b.innerText.includes('Tomorrow morning'))`)
	check(waitJS(sam, `document.querySelector('.toast')?.innerText.includes('Reminder set for Kim')`, 3*time.Second), "it says it was set for Kim")
	check(waitJS(sam, `document.querySelector('.rem-row .tag.who')?.innerText.includes('→ Kim')`, 3*time.Second), "and the details say it goes to Kim")
	check(waitJS(sam, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 10*time.Second), "it has gone to the server")

	// Kim has it: from Sam, on the task and among her reminders, with no way to change it but to remove it.
	openTask(kim, `document.querySelector('li.task .task-main')`)
	check(waitJS(kim, `document.querySelector('.rem-row .rem-from')?.innerText.includes('from Sam')`, 20*time.Second), "Kim's details list it as from Sam")
	check(waitJS(kim, `!!document.querySelector('.rem-row .rem-change') && !!document.querySelector('.rem-row [aria-label^="Remove the reminder"]')`, 3*time.Second), "she can move it or remove it")
	eval(kim, `history.back()`, nil)
	check(waitJS(kim, `!document.querySelector('.sheet')`, 3*time.Second), "Back closes the details")
	eval(kim, `location.hash = '#/reminders'`, nil)
	check(waitJS(kim, `document.body.innerText.includes('Amoxicillin')`, 5*time.Second), "it is on Kim's Reminders screen")
	eval(sam, `location.hash = '#/reminders'`, nil)
	check(waitJS(sam, `document.body.innerText.includes('No reminders') || !document.body.innerText.includes('Amoxicillin')`, 5*time.Second), "and not on Sam's, since it is not his to be told")
	eval(sam, `history.back()`, nil)
	check(waitJS(sam, `!!document.querySelector('li.task .task-main')`, 5*time.Second), "Sam is back on the list")
	if waitJS(sam, `!!document.querySelector('.sheet')`, time.Second) {
		eval(sam, `history.back()`, nil)
	}

	// Sam takes the task himself: the reminder is his, and Kim no longer has it.
	openTask(sam, `document.querySelector('li.task .task-main')`)
	must(chromedp.Run(sam, chromedp.WaitVisible(`select[aria-label="Assigned to"]`, chromedp.ByQuery)), "Sam opens the details again")
	setSelectByText(sam, `select[aria-label="Assigned to"]`, "Sam (you)")
	check(waitJS(sam, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 10*time.Second), "the change reached the server")
	check(waitJS(sam, `!document.querySelector('.rem-row .tag.who')?.innerText.includes('→')`, 20*time.Second), "Sam's details no longer say it goes to Kim")
	check(waitJS(kim, `!document.body.innerText.includes('Amoxicillin')`, 20*time.Second), "it leaves Kim's Reminders screen")

	// And back to Kim: it goes to her again.
	setSelectByText(sam, `select[aria-label="Assigned to"]`, "Kim")
	check(waitJS(sam, `document.querySelector('.rem-row .tag.who')?.innerText.includes('→ Kim')`, 20*time.Second), "given to Kim again, the details say it goes to Kim")
	check(waitJS(kim, `document.body.innerText.includes('Amoxicillin')`, 20*time.Second), "and it is on Kim's Reminders screen again")

	remindFoot(sam, kim)
}

// remindFoot goes through the combinations of who has the task and whom each reminder is for, with both people's
// screens open on the task: Sam's details and Kim's details are read after every step.
func remindFoot(sam, kim context.Context) {
	rowsAre := func(c context.Context, n string) bool {
		return waitJS(c, `String(document.querySelectorAll('.rem-row').length) === '`+n+`'`, 20*time.Second)
	}
	synced := func(c context.Context) bool {
		return waitJS(c, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 10*time.Second)
	}
	tags := func(c context.Context) string {
		var t string
		eval(c, `[...document.querySelectorAll('.rem-row')].map(r => (r.querySelector('.tag.who')?.innerText ?? '-').trim()).sort().join(',')`, &t)
		return t
	}
	tagsAre := func(c context.Context, want string) bool {
		return waitJS(c, `[...document.querySelectorAll('.rem-row')].map(r => (r.querySelector('.tag.who')?.innerText ?? '-').trim()).sort().join(',') === `+fmt.Sprintf("%q", want), 20*time.Second)
	}
	assign := func(to string) {
		setSelectByText(sam, `select[aria-label="Assigned to"]`, to)
		check(synced(sam), "assigned to "+to+" and sent")
	}
	addFor := func(who string, nth int) {
		click(sam, `document.querySelector('.add-reminder')`)
		if who != "" {
			check(waitJS(sam, `!!document.querySelector('.rem-for')`, 3*time.Second), "the popup asks whom it is for")
			click(sam, `[...document.querySelectorAll('.rem-for .seg button')].find(b => b.textContent.trim() === '`+who+`')`)
		} else {
			check(waitJS(sam, `!document.querySelector('.rem-for')`, 2*time.Second), "nobody is asked when the task is not given to someone else")
		}
		click(sam, `[...document.querySelectorAll('.rem-popup .when-item')].filter(b => !b.disabled && !b.innerText.includes('Tomorrow morning'))[`+fmt.Sprint(nth)+`]`)
		check(waitJS(sam, `!document.querySelector('.rem-popup')`, 3*time.Second), "the popup closes")
		check(synced(sam), "the reminder is sent")
	}

	fmt.Println("  combinations of who has the task and whom each reminder is for")
	eval(kim, `history.back()`, nil)
	check(waitJS(kim, `!!document.querySelector('li.task .task-main')`, 5*time.Second), "Kim is back on the list")
	openTask(kim, `document.querySelector('li.task .task-main')`)
	check(rowsAre(kim, "1"), "Kim has the one reminder Sam made for her")

	// The task is Sam's: the reminder made for Kim comes to Sam, tagged as his now; Kim's copy goes.
	assign("Sam (you)")
	check(rowsAre(sam, "1") && tagsAre(sam, "-"), "task is Sam's: nothing needs saying on it ("+tags(sam)+")")
	check(rowsAre(kim, "0"), "Kim no longer has it")

	// Nobody has it: it is still Sam's (the setter), and Kim still has none.
	assign("Nobody")
	check(rowsAre(sam, "1") && rowsAre(kim, "0"), "with nobody on the task it stays Sam's, Kim has none")

	// Back to Kim: it returns to her.
	assign("Kim")
	check(rowsAre(kim, "1") && tagsAre(sam, "→ Kim"), "given to Kim, it is hers again and says so on Sam's side")

	// A reminder Sam makes for himself (Me) while the task is Kim's: Sam's alone, tagged You, never Kim's.
	addFor("Me", 0)
	check(rowsAre(sam, "2") && tagsAre(sam, "Only you,→ Kim"), "Sam has one for Kim and one for himself ("+tags(sam)+")")
	check(rowsAre(kim, "1"), "Kim still has only hers")

	// Moving the task around never moves his own.
	assign("Sam (you)")
	check(rowsAre(sam, "2") && rowsAre(kim, "0"), "task is Sam's: both are his, Kim has none")
	assign("Kim")
	check(rowsAre(sam, "2") && tagsAre(sam, "Only you,→ Kim") && rowsAre(kim, "1"), "back with Kim: his own is still his and only Kim's is hers ("+tags(sam)+")")

	// Kim removes the one made for her: Sam's side drops it and keeps his own.
	click(kim, `document.querySelector('.rem-row [aria-label^="Remove the reminder"]')`)
	check(rowsAre(kim, "0"), "Kim removed hers")
	check(synced(kim), "and it reached the server")
	check(rowsAre(sam, "1") && tagsAre(sam, "Only you"), "Sam's side drops it and keeps his own ("+tags(sam)+")")

	// A reminder made while nobody has the task (so nobody is asked whom it is for) goes with the task when it is given
	// to Kim, while the one he pinned to himself stays his.
	assign("Nobody")
	addFor("", 1)
	check(rowsAre(sam, "2") && rowsAre(kim, "0"), "two reminders on the task nobody has, neither Kim's yet")
	assign("Kim")
	check(rowsAre(kim, "1"), "given to Kim, the one made while nobody had it is hers")
	check(rowsAre(sam, "2") && tagsAre(sam, "Only you,→ Kim"), "Sam's pinned one is still his and the other says it goes to Kim ("+tags(sam)+")")
	assign("Sam (you)")
	check(rowsAre(kim, "0") && rowsAre(sam, "2") && tagsAre(sam, "-,-"), "taken back by Sam, both are his and nothing needs saying ("+tags(sam)+")")
	assign("Kim")
	check(rowsAre(kim, "1"), "and the same one goes to Kim again")

	// And one made for Kim while she has it, then the task goes to nobody: it comes back to Sam, Kim's copy goes.
	addFor("Kim", 2)
	check(rowsAre(kim, "2") && rowsAre(sam, "3"), "one more, for Kim: she has two, Sam has all three")
	assign("Nobody")
	check(rowsAre(kim, "0") && rowsAre(sam, "3"), "task has nobody: it falls back to Sam, Kim's copy goes")
}
