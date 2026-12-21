// Command docshots makes the screenshots in the README: it seeds a small, made-up household through the real API and
// photographs the app on a phone and on a wide screen, in light and dark. Nothing in it is anyone's real data.
//
//	./docshots.sh <output-dir>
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
	base     = os.Getenv("E2E_BASE")
	tokenSam = os.Getenv("E2E_TOKEN")
	tokenKim = os.Getenv("E2E_TOKEN_KIM")
	counter  int
	wall     = time.Now().UnixMilli()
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
	today := time.Now()
	day := func(n int) string { return today.AddDate(0, 0, n).Format("2006-01-02") }
	pos := func(i int) string { return string(rune('A'+i)) + "V" }

	type task struct {
		title string
		kv    []any
		subs  []task
		note  string
	}
	t := func(title string, kv ...any) task { return task{title: title, kv: kv} }

	// colour and icon are the list owner's choice
	mkList := func(tok, name, color, icon string, cats [][2]string, tasks ...task) (lid string, ids map[string]string) {
		lid = id()
		ids = map[string]string{}
		cs := []map[string]any{change("list", lid, "name", name, "color", color, "icon", icon)}
		catID := map[string]string{}
		for i, c := range cats {
			cid := id()
			catID[c[0]] = cid
			cs = append(cs, change("category", cid, "list_id", lid, "name", c[0], "color", c[1], "position", pos(i)))
		}
		var add func(parent any, i int, tk task)
		add = func(parent any, i int, tk task) {
			tid := id()
			ids[tk.title] = tid
			kv := []any{"list_id", lid, "parent_id", parent, "title", tk.title, "position", pos(i)}
			for j := 0; j+1 < len(tk.kv); j += 2 {
				if tk.kv[j] == "category" {
					kv = append(kv, "category_id", catID[tk.kv[j+1].(string)])
					continue
				}
				kv = append(kv, tk.kv[j], tk.kv[j+1])
			}
			cs = append(cs, change("task", tid, kv...))
			for k, s := range tk.subs {
				add(tid, k, s)
			}
		}
		for i, tk := range tasks {
			add(nil, i, tk)
		}
		push(tok, cs...)
		return lid, ids
	}

	sam, kim := me(tokenSam), me(tokenKim)

	// Groceries, laid out by aisle with colour-coded categories.
	_, g := mkList(tokenSam, "Groceries", "green", "🛒", [][2]string{{"Produce", "green"}, {"Dairy", "blue"}, {"Bakery", "amber"}, {"Pantry", "orange"}},
		t("Bananas", "category", "Produce"), t("Baby spinach", "category", "Produce"), t("Avocados", "category", "Produce", "important", true),
		t("Lemons", "category", "Produce", "completed", true),
		t("Greek yogurt", "category", "Dairy"), t("Butter", "category", "Dairy"), t("Oat milk", "category", "Dairy", "completed", true),
		t("Sourdough loaf", "category", "Bakery"), t("Bagels", "category", "Bakery"),
		t("Olive oil", "category", "Pantry"), t("Pasta", "category", "Pantry"), t("Coffee beans", "category", "Pantry", "due_date", day(0)))
	_ = g

	// A list shared with Kim, with jobs given out and a repeating one.
	hl, h := mkList(tokenSam, "Home", "blue", "🏠", [][2]string{{"Repairs", "red"}, {"Chores", "teal"}},
		t("Fix the dripping tap", "category", "Repairs", "due_date", day(1), "description", "Turn the water off under the sink first. The new washer is in the toolbox, top tray."),
		t("Call the electrician", "category", "Repairs", "due_date", day(-2), "important", true),
		t("Replace smoke detector batteries", "category", "Repairs", "due_date", day(0), "repeat", "monthly", "repeat_every", 6),
		t("Put the bins out", "category", "Chores", "due_date", day(2), "repeat", "weekly", "repeat_every", 1),
		t("Water the plants", "category", "Chores", "due_date", day(0), "repeat", "weekly", "repeat_every", 1),
		t("Paint the hallway", "category", "Repairs", "completed", true))
	call(tokenSam, "PUT", "/api/lists/"+hl+"/members/kim", map[string]string{"role": "editor"})
	push(tokenSam, change("task", h["Fix the dripping tap"], "assignee", sam), change("task", h["Replace smoke detector batteries"], "assignee", kim),
		change("task", h["Water the plants"], "assignee", sam))

	// A trip, with a packing task that has subtasks of its own.
	_, tr := mkList(tokenSam, "Trip to Lisbon", "purple", "✈️", nil,
		t("Book flights", "completed", true), t("Reserve the hotel", "completed", true),
		task{title: "Pack", kv: []any{"due_date", day(9)}, subs: []task{
			t("Passports", "completed", true), t("Chargers and adapter", "completed", true), t("Sunscreen"), t("Rain jacket"), t("Walking shoes")}},
		t("Download offline maps", "due_date", day(8)), t("Exchange some euros", "due_date", day(6)), t("Check in online", "due_date", day(10)))

	// Work, with a plan three levels deep.
	mkList(tokenSam, "Work", "gray", "💼", nil,
		t("Send the quarterly report", "due_date", day(0), "important", true),
		t("Review open pull requests", "due_date", day(0)),
		task{title: "Plan the team offsite", kv: []any{"due_date", day(5)}, subs: []task{
			task{title: "Venue", subs: []task{t("Shortlist three places", "completed", true), t("Get quotes"), t("Visit the favourite")}},
			t("Agenda"), t("Catering", "completed", true)}},
		t("Update the project roadmap", "due_date", day(3)), t("Book travel for the conference"))

	// Things said to the Inbox or saved as links would be Inbox tasks; a small reading list shows links.
	mkList(tokenSam, "Reading list", "pink", "📚", [][2]string{{"Articles", "purple"}, {"Books", "rose"}},
		t("How sync merges edits without conflicts", "category", "Articles", "url", "https://example.com/sync-without-conflicts"),
		t("A short history of the to-do list", "category", "Articles", "url", "https://example.com/history-of-lists"),
		t("The Pragmatic Programmer", "category", "Books"), t("Four Thousand Weeks", "category", "Books", "completed", true))

	// Reminders: one that is due now (so the bell has something to show), and others to come.
	remind := func(who, tok, tid string, at time.Time) {
		push(tok, change("reminder", reminderID(who, tid), "task_id", tid, "remind_at", at.UTC().Format(time.RFC3339)))
	}
	remind(sam, tokenSam, h["Call the electrician"], today.Add(-90*time.Minute))
	remind(sam, tokenSam, h["Fix the dripping tap"], time.Date(today.Year(), today.Month(), today.Day()+1, 9, 0, 0, 0, today.Location()))
	remind(sam, tokenSam, tr["Exchange some euros"], time.Date(today.Year(), today.Month(), today.Day()+5, 18, 0, 0, 0, today.Location()))
}

type shooter struct {
	ctx  context.Context
	out  string
	pref string
}

func (s *shooter) must(err error, what string) {
	if err != nil {
		fmt.Printf("FATAL %s: %v\n", what, err)
		os.Exit(1)
	}
}
func (s *shooter) hint() {
	s.eval(`[...document.querySelectorAll('button')].find(b => b.innerText.trim() === 'Got it')?.click()`)
}
func (s *shooter) eval(js string) { _ = chromedp.Run(s.ctx, chromedp.Evaluate(js, nil)) }
func (s *shooter) wait(js string) {
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var ok bool
		_ = chromedp.Run(s.ctx, chromedp.Evaluate(js, &ok))
		if ok {
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
	fmt.Println("timed out waiting for", js)
}
func (s *shooter) shot(name string) {
	time.Sleep(600 * time.Millisecond)
	var buf []byte
	s.must(chromedp.Run(s.ctx, chromedp.CaptureScreenshot(&buf)), "screenshot "+name)
	p := filepath.Join(s.out, s.pref+name+".png")
	s.must(os.WriteFile(p, buf, 0o644), "write")
	fmt.Println("wrote", p)
}
func (s *shooter) open(list string) {
	s.eval(`location.hash = '#/'`)
	s.wait(`!!document.querySelector('a.list-card, .sidebar a')`)
	s.eval(`[...document.querySelectorAll('a.list-card, .sidebar a')].find(a => a.innerText.includes('` + list + `'))?.click()`)
	s.wait(`document.querySelectorAll('li.task').length > 2`)
	s.hint()
}

// device sets the screen size and colour scheme, then reloads so the app lays itself out for it.
func (s *shooter) device(w, h int64, mobile bool, scheme string) {
	s.must(chromedp.Run(s.ctx,
		emulation.SetDeviceMetricsOverride(w, h, 2, mobile),
		emulation.SetEmulatedMedia().WithFeatures([]*emulation.MediaFeature{{Name: "prefers-color-scheme", Value: scheme}}),
		chromedp.Navigate(base+"/")), "device")
	// the app reopens the list it was last on; go home once it has settled
	time.Sleep(1500 * time.Millisecond)
	s.eval(`location.hash = '#/'`)
	s.wait(`!!document.querySelector('a.list-card, .sidebar a')`)
	s.wait(`!!document.querySelector('.bell')`)
	s.hint()
}

func main() {
	if len(os.Args) < 2 || base == "" || tokenSam == "" || tokenKim == "" {
		fmt.Println("usage: docshots <out-dir>  (E2E_BASE, E2E_TOKEN, E2E_TOKEN_KIM)")
		os.Exit(2)
	}
	out := os.Args[1]
	_ = os.MkdirAll(out, 0o755)
	seed()

	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath("/usr/bin/google-chrome"), chromedp.Flag("no-sandbox", true), chromedp.Flag("headless", true))
	actx, c1 := chromedp.NewExecAllocator(context.Background(), opts...)
	defer c1()
	ctx, c2 := chromedp.NewContext(actx)
	defer c2()
	ctx, c3 := context.WithTimeout(ctx, 240*time.Second)
	defer c3()
	s := &shooter{ctx: ctx, out: out}
	s.must(chromedp.Run(ctx, network.Enable(), chromedp.ActionFunc(func(c context.Context) error {
		return network.SetCookie("todone_session", tokenSam).WithURL(base).WithHTTPOnly(true).Do(c)
	})), "cookie")

	for _, scheme := range []string{"light", "dark"} {
		// A phone.
		s.pref = "m-" + scheme + "-"
		s.device(390, 844, true, scheme)
		s.shot("1-home")
		s.open("Groceries")
		s.shot("2-categories")
		s.eval(`location.hash = '#/today'`)
		s.wait(`document.body.innerText.includes('Today')`)
		s.hint()
		s.shot("3-today")
		s.open("Home")
		s.shot("4-shared")
		s.eval(`[...document.querySelectorAll('.task-main')].find(b => b.innerText.includes('dripping tap'))?.click()`)
		s.wait(`!!document.querySelector('.sheet .sheet-title')`)
		s.eval(`document.querySelector('.sheet')?.scrollTo(0, 0)`)
		s.shot("5-task")
		s.eval(`document.querySelector('.sheet-close')?.click()`)
		s.eval(`location.hash = '#/reminders'`)
		s.wait(`document.body.innerText.includes('Reminders')`)
		s.shot("6-reminders")
		s.open("Work")
		s.eval(`[...document.querySelectorAll('.task-main')].find(b => b.innerText.includes('offsite'))?.click()`)
		s.wait(`!!document.querySelector('.zoom-head')`)
		s.shot("7-nested")

		s.eval(`location.hash = '#/connect'`)
		s.wait(`!!document.querySelector('.connect')`)
		s.eval(`[...document.querySelectorAll('.tabs .tab')].find(b => b.innerText.includes('API'))?.click()`)
		s.wait(`!!document.querySelector('.connect-facts')`)
		s.shot("8-api")

		// A wide screen, with the lists in a sidebar.
		s.pref = "d-" + scheme + "-"
		s.device(1280, 800, false, scheme)
		s.open("Groceries")
		s.shot("1-categories")
		s.open("Home")
		s.shot("2-shared")
	}
}
