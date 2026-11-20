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
	sub := func(tok, lid, parent, title string, done bool, i int) {
		kv := []any{"list_id", lid, "parent_id", parent, "title", title, "position", pos(i)}
		if done {
			kv = append(kv, "completed", true)
		}
		push(tok, change("task", id(), kv...))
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

	kl, _ := list(tokenKim, "Family chores", []any{"Take out recycling"}, []any{"Walk the dog", true}, []any{"Fold laundry"})
	call(tokenKim, "PUT", "/api/lists/"+kl+"/members/sam", map[string]string{"role": "editor"})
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
	ctx, c3 := context.WithTimeout(ctx, 90*time.Second)
	defer c3()

	must := func(err error, what string) {
		if err != nil {
			fmt.Printf("FATAL %s: %v\n", what, err)
			os.Exit(1)
		}
	}
	must(chromedp.Run(ctx, network.Enable(),
		emulation.SetDeviceMetricsOverride(390, 844, 2, true),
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

	eval(`[...document.querySelectorAll('.task-main')].find(b => b.innerText.includes('Shoprite'))?.click()`)
	wait(`!!document.querySelector('.sheet')`)
	shot("3-task-sheet")

	eval(`history.back()`)
	wait(`!document.querySelector('.sheet')`)
	eval(`document.querySelector('button[aria-label="List options"]')?.click()`)
	shot("4-list-menu")

	eval(`location.hash = '#/reminders'`)
	wait(`document.body.innerText.includes('Reminders')`)
	shot("5-reminders")
}
