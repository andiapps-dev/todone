package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

// bearer calls the API the way the browser extension does.
func bearer(token, method, path string, body any) (int, map[string]any) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = strings.NewReader(string(b))
	}
	req, _ := http.NewRequest(method, base+path, rd)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Origin", "chrome-extension://abcdefghijklmnopabcdefghijklmnop")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	must(err, path)
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	var out map[string]any
	_ = json.Unmarshal(data, &out)
	return res.StatusCode, out
}

func shareURL(params map[string]string) string {
	q := url.Values{}
	for k, v := range params {
		q.Set(k, v)
	}
	return base + "/share?" + q.Encode()
}

func taskTitles(ctx context.Context) []string { return titles(ctx, `li.task .title`) }

func linkScenarios() {
	sam, closeSam := session(token)
	defer func() { closeSam() }()

	// ------------------------------------------------------------ share sheet
	fmt.Println("saving links from the share sheet (Android)")
	typeInto(sam, `input[aria-label="New list name"]`, "Reading")
	must(chromedp.Run(sam, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "enter Reading")
	typeInto(sam, `input[aria-label="New task"]`, "Something older")
	check(waitJS(sam, `document.querySelectorAll('li.task').length === 1`, 3*time.Second), "a list with one task")
	check(waitJS(sam, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 8*time.Second), "and it has reached the server (a person cannot open another page within a few milliseconds of typing)")

	must(chromedp.Run(sam, chromedp.Navigate(shareURL(map[string]string{"title": "A great video", "text": "https://example.com/v?id=1#t=30"})), chromedp.WaitVisible(`.share-card`, chromedp.ByQuery)), "open the share screen")
	check(waitJS(sam, `document.querySelector('#share-title').value === 'A great video'`, 3*time.Second), "the shared title is pre-filled (the link came in `text`, as Chrome does)")
	check(strings.Contains(pageText(sam), "example.com/v?id=1"), "and the link is shown")
	check(waitJS(sam, `[...document.querySelectorAll('.share-pick')].some(b => b.innerText.includes('Reading'))`, 3*time.Second), "my lists are offered")
	typeInto(sam, `#share-summary`, "Worth watching for the intro.")
	click(sam, `[...document.querySelectorAll('.share-pick')].find(b => b.innerText.includes('Reading'))`)
	check(waitJS(sam, `location.hash.startsWith('#/l/') && location.pathname === '/'`, 4*time.Second), "saving lands in the list, and the address is back to normal (a reload will not save it again)")
	check(waitJS(sam, `document.querySelector('li.task .title')?.textContent.trim() === 'A great video'`, 4*time.Second), "the new link is at the top, above what was there")
	check(waitJS(sam, `document.querySelector('li.task .chips')?.innerText.includes('example.com')`, 3*time.Second), "it shows the site it came from")
	var href, rel, tgt string
	eval(sam, `(() => { const a = document.querySelector('li.task a.open-link'); return a ? a.getAttribute('href') : '' })()`, &href)
	eval(sam, `document.querySelector('li.task a.open-link')?.getAttribute('rel') ?? ''`, &rel)
	eval(sam, `document.querySelector('li.task a.open-link')?.getAttribute('target') ?? ''`, &tgt)
	check(href == "https://example.com/v?id=1", "its link drops the #fragment (%s)", href)
	check(tgt == "_blank" && strings.Contains(rel, "noopener") && strings.Contains(rel, "noreferrer"), "and opens in a new tab without handing the page this one (%s/%s)", tgt, rel)

	// Reopening the app puts me back in the list I was in (the remembered place).
	must(chromedp.Run(sam, chromedp.Navigate(base+"/"), chromedp.WaitVisible(`li.task`, chromedp.ByQuery)), "reload")
	waitJS(sam, `document.querySelectorAll("li.task").length >= 2`, 4*time.Second) // let the list finish loading first
	check(len(taskTitles(sam)) == 2, "reloading did not save it a second time (%v)", taskTitles(sam))
	openTask(sam, `[...document.querySelectorAll('li.task .task-main')].find(b => b.innerText.includes('A great video'))`)
	check(waitJS(sam, `document.querySelector('.sheet .link-open .link-host')?.textContent === 'example.com' && document.querySelector('.sheet textarea.notes')?.value === 'Worth watching for the intro.'`, 3*time.Second), "the task shows its link and the summary in the notes")
	click(sam, `document.querySelector('.sheet-close')`)

	// The same page again does not make a duplicate.
	must(chromedp.Run(sam, chromedp.Navigate(shareURL(map[string]string{"title": "A great video", "url": "https://example.com/v?id=1#other"})), chromedp.WaitVisible(`.share-card`, chromedp.ByQuery)), "share it again")
	click(sam, `[...document.querySelectorAll('.share-pick')].find(b => b.innerText.includes('Reading'))`)
	check(waitJS(sam, `document.body.innerText.includes('Already in Reading') && location.hash.includes('/t/')`, 4*time.Second), "sharing the same page again says it is already saved, and opens it")

	// A new list from the share screen, and a Reddit-style share (all in `text`).
	must(chromedp.Run(sam, chromedp.Navigate(shareURL(map[string]string{"text": "TIL octopuses have three hearts\nhttps://www.reddit.com/r/todayilearned/comments/abc/til/"})), chromedp.WaitVisible(`.share-card`, chromedp.ByQuery)), "share a Reddit post")
	check(waitJS(sam, `document.querySelector('#share-title').value === 'TIL octopuses have three hearts'`, 3*time.Second), "a title is worked out from the shared text")
	typeInto(sam, `input[aria-label="New list name"]`, "Watch later")
	check(waitJS(sam, `location.hash.startsWith('#/l/') && document.querySelector('li.task .title')?.textContent.trim() === 'TIL octopuses have three hearts'`, 5*time.Second), "a new list was made and the link saved to it")
	check(waitJS(sam, `document.querySelector('li.task .chips')?.innerText.includes('reddit.com')`, 3*time.Second), "www. is left off the site name")

	// ------------------------------------------------- connect + extension code
	fmt.Println("connecting the browser extension")
	closeSam() // a fresh browser: one session has a time budget
	sam, closeSam = session(token)
	eval(sam, `location.hash = '#/connect'`, nil)
	must(chromedp.Run(sam, chromedp.WaitVisible(`.connect`, chromedp.ByQuery)), "connect screen")
	var dl string
	eval(sam, `document.querySelector('.connect a[download]')?.getAttribute('href') ?? ''`, &dl)
	check(dl == "/extension.zip", "the screen links to the extension download (%s)", dl)
	res, err := http.Get(base + "/extension.zip")
	must(err, "download the extension")
	zipBytes, _ := io.ReadAll(res.Body)
	res.Body.Close()
	check(res.StatusCode == 200 && len(zipBytes) > 4 && string(zipBytes[:2]) == "PK", "the extension downloads as a zip (%d, %d bytes)", res.StatusCode, len(zipBytes))
	manifest, err := http.Get(base + "/extension/manifest.json")
	must(err, "extension manifest")
	mb, _ := io.ReadAll(manifest.Body)
	manifest.Body.Close()
	check(strings.Contains(string(mb), `"manifest_version": 3`), "and its manifest is served for the update check")

	click(sam, `document.querySelector('.connect form button[type=submit]')`)
	check(waitJS(sam, `document.querySelector('.token')?.textContent.trim().startsWith('tdn_')`, 4*time.Second), "creating a connection code shows it")
	var code string
	eval(sam, `document.querySelector('.token').textContent.trim()`, &code)
	check(waitJS(sam, `[...document.querySelectorAll('.token-list li')].some(li => li.innerText.includes('Browser extension'))`, 3*time.Second), "it is listed by name")

	// The API reference (Swagger UI) renders under its strict content-security policy, and a key typed into Authorize
	// makes a real call from the page.
	fmt.Println("the API reference")
	docs, closeDocs := session(token) // its own browser: the app keeps its page
	must(chromedp.Run(docs, chromedp.Navigate(base+"/api/docs"), chromedp.WaitVisible(`.swagger-ui .opblock`, chromedp.ByQuery)), "open the API reference")
	var ops int
	eval(docs, `document.querySelectorAll('.swagger-ui .opblock').length`, &ops)
	check(ops >= 20, "it lists the operations (%d)", ops)
	click(docs, `document.querySelector('.swagger-ui .btn.authorize')`)
	must(chromedp.Run(docs, chromedp.WaitVisible(`.auth-container input[type=text]`, chromedp.ByQuery)), "Authorize asks for a key")
	typeInto(docs, `.auth-container input[type=text]`, code)
	check(waitJS(docs, `[...document.querySelectorAll('.auth-container button')].some(b => b.innerText.includes('Logout'))`, 3*time.Second), "the key is accepted")
	click(docs, `document.querySelector('.auth-btn-wrapper .btn-done, .modal-btn.btn-done')`)
	click(docs, `document.querySelector('.opblock-summary-path[data-path="/api/v1/me"]').closest('.opblock-summary-control, .opblock-summary')`)
	check(waitJS(docs, `!!document.querySelector('.opblock.is-open .try-out__btn')`, 3*time.Second), "the operation opens")
	click(docs, `document.querySelector('.opblock.is-open .try-out__btn')`)
	click(docs, `document.querySelector('.opblock.is-open .execute')`)
	check(waitJS(docs, `document.querySelector('.opblock.is-open .live-responses-table tbody .response-col_status')?.innerText.trim().startsWith('200')`, 5*time.Second), "Try it out with the key answers 200")
	var csp int
	eval(docs, `performance.getEntriesByType('resource').filter(r => !r.name.startsWith(location.origin)).length`, &csp)
	check(csp == 0, "nothing was loaded from outside this site (%d)", csp)
	closeDocs()

	// What the extension does: list lists, then save a page; it appears live in the open list.
	st, targets := bearer(code, "GET", "/api/capture/targets", nil)
	check(st == 200 && strings.Contains(fmt.Sprint(targets), "Reading"), "the code lists my lists (%d)", st)
	var readingID string
	for _, l := range targets["lists"].([]any) {
		m := l.(map[string]any)
		if m["name"] == "Reading" {
			readingID = fmt.Sprint(m["id"])
		}
	}
	eval(sam, `location.hash = '#/l/`+readingID+`'`, nil)
	must(chromedp.Run(sam, chromedp.WaitVisible(`li.task`, chromedp.ByQuery)), "open Reading")
	st, saved := bearer(code, "POST", "/api/capture", map[string]any{"url": "https://example.com/from-extension", "title": "From the extension", "summary": "Saved from Chrome", "listId": readingID})
	check(st == 201 && saved["duplicate"] == false, "saving a page with the code works (%d)", st)
	check(waitJS(sam, `document.querySelector('li.task .title')?.textContent.trim() === 'From the extension'`, 6*time.Second), "and it appears at the top of the open list without a refresh")
	st, _ = bearer(code, "GET", "/api/me", nil)
	check(st == 401 || st == 403, "the code opens nothing else (%d)", st)

	eval(sam, `location.hash = '#/connect'`, nil)
	must(chromedp.Run(sam, chromedp.WaitVisible(`.token-list li`, chromedp.ByQuery)), "connect screen again")
	check(waitJS(sam, `[...document.querySelectorAll('.event-list li')].some(li => li.textContent.includes('First used') && li.textContent.includes('Browser extension'))`, 4*time.Second), "the key's history says it was first used")
	check(waitJS(sam, `[...document.querySelectorAll('.event-list li')].some(li => li.textContent.includes('Created'))`, 2*time.Second), "and when it was created")
	click(sam, `document.querySelector('.token-list li .link-btn.danger')`)
	check(waitJS(sam, `!document.querySelector('.token-list li')`, 4*time.Second), "deleting a code removes it")
	st, _ = bearer(code, "GET", "/api/capture/targets", nil)
	check(st == 401, "and it stops working at once (%d)", st)

	popupScenarios()
}

// ---------------------------------------------------------------- the popup

// popupShim stands in for the browser's extension APIs, so the real popup.html and
// popup.js run in a plain page (served by the app at /extension/) against the real server.
const popupShim = `(() => {
  const cfg = %s;
  const area = Object.assign({}, cfg.storage);
  const pick = (keys) => (keys == null ? { ...area } : Object.fromEntries([].concat(keys).filter((k) => k in area).map((k) => [k, area[k]])));
  window.chrome = {
    storage: { local: {
      get: async (k) => pick(k),
      set: async (o) => { Object.assign(area, o); },
      remove: async (k) => { for (const x of [].concat(k)) delete area[x]; },
    } },
    tabs: { query: async () => [{ id: 1, url: cfg.tabUrl, title: cfg.tabTitle }] },
    scripting: { executeScript: async () => { if (cfg.page === null) throw new Error('no access'); return [{ result: cfg.page }]; } },
    runtime: { getURL: (p) => location.origin + '/extension/' + p, getManifest: () => ({ version: cfg.version }) },
    permissions: { request: async () => true },
  };
  window.__area = area;
})();`

func popupPage(storage map[string]any, tabURL, tabTitle string, pageInfo any) (context.Context, func()) {
	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath("/usr/bin/google-chrome"), chromedp.Flag("no-sandbox", true), chromedp.Flag("headless", true),
		chromedp.WindowSize(420, 700))
	actx, c1 := chromedp.NewExecAllocator(context.Background(), opts...)
	ctx, c2 := chromedp.NewContext(actx)
	ctx, c3 := context.WithTimeout(ctx, 90*time.Second)
	cfg, _ := json.Marshal(map[string]any{"storage": storage, "tabUrl": tabURL, "tabTitle": tabTitle, "page": pageInfo, "version": "0.0.1"})
	src := fmt.Sprintf(popupShim, cfg)
	must(chromedp.Run(ctx, network.Enable(),
		chromedp.ActionFunc(func(c context.Context) error { _, err := page.AddScriptToEvaluateOnNewDocument(src).Do(c); return err }),
		chromedp.Navigate(base+"/extension/popup.html")), "open the popup")
	return ctx, func() { c3(); c2(); c1() }
}

func popupScenarios() {
	fmt.Println("the extension popup (real popup.js, real server)")
	// A connection code, made the way the signed-in app does.
	made := api("/api/tokens", map[string]any{"label": "popup test"})
	code := fmt.Sprint(made["token"])
	check(strings.HasPrefix(code, "tdn_"), "a code for the popup")

	pg := map[string]any{"title": "A long read", "url": "https://example.com/article?x=1", "description": "What the page says about itself.", "selection": ""}
	ctx, closeP := popupPage(map[string]any{"server": base, "token": code}, "https://example.com/article?x=1", "tab title", pg)
	defer closeP()
	must(chromedp.Run(ctx, chromedp.WaitVisible(`#list`, chromedp.ByQuery)), "the popup shows its form")
	check(waitJS(ctx, `document.querySelector('#title').value === 'A long read' && document.querySelector('#summary').value === 'What the page says about itself.'`, 3*time.Second), "the page's title and description are pre-filled")
	check(strings.Contains(pageText(ctx), "example.com/article?x=1"), "and its address is shown")
	// The version the server offers is whatever the extension's manifest says now, so it is read, not written down here.
	var served struct {
		Version string `json:"version"`
	}
	mres, merr := http.Get(base + "/extension/manifest.json")
	must(merr, "extension manifest")
	must(json.NewDecoder(mres.Body).Decode(&served), "extension manifest version")
	mres.Body.Close()
	check(waitJS(ctx, `document.body.innerText.includes('A newer version (' + `+fmt.Sprintf("%q", served.Version)+` + ') is available')`, 4*time.Second), "an old extension is told a newer version is on the server")
	check(waitJS(ctx, `[...document.querySelectorAll('#list option')].some(o => o.textContent === 'Reading')`, 3*time.Second), "my lists are offered")

	eval(ctx, `(() => { const s = document.querySelector('#list'); s.value = '__new__'; s.dispatchEvent(new Event('change', {bubbles: true})) })()`, nil)
	check(waitJS(ctx, `!document.querySelector('#newlist').hidden`, 2*time.Second), "choosing a new list asks for its name")
	click(ctx, `[...document.querySelectorAll('button')].find(b => b.textContent === 'Save')`)
	check(waitJS(ctx, `document.querySelector('.msg.err')?.textContent.includes('Name the new list')`, 2*time.Second), "saving without a name is refused kindly")
	typeInto(ctx, `#newlist`, "Read later")
	click(ctx, `[...document.querySelectorAll('button')].find(b => b.textContent === 'Save')`)
	check(waitJS(ctx, `document.querySelector('.msg.ok')?.textContent.includes('Saved to “Read later”')`, 5*time.Second), "saving to a new list confirms it")
	pr := api("/api/sync/pull", map[string]any{"cursors": map[string]int{}})
	var found bool
	for _, e := range pr["entities"].([]any) {
		m := e.(map[string]any)
		if m["type"] != "task" {
			continue
		}
		f := m["fields"].(map[string]any)
		u, _ := f["url"].(map[string]any)
		d, _ := f["description"].(map[string]any)
		if u != nil && u["value"] == "https://example.com/article?x=1" {
			found = d != nil && d["value"] == "What the page says about itself."
		}
	}
	check(found, "the server holds the link with its summary")
	click(ctx, `[...document.querySelectorAll('button')].find(b => b.textContent === 'Save')`)
	check(waitJS(ctx, `document.querySelector('.msg.ok')?.textContent.includes('Already in “Read later”')`, 5*time.Second), "saving the same page again says it is already there")

	// A selection beats the description.
	pg2 := map[string]any{"title": "Another", "url": "https://example.com/b", "description": "generic", "selection": "the sentence I highlighted"}
	ctx2, close2 := popupPage(map[string]any{"server": base, "token": code}, "https://example.com/b", "Another", pg2)
	defer close2()
	must(chromedp.Run(ctx2, chromedp.WaitVisible(`#summary`, chromedp.ByQuery)), "second popup")
	check(waitJS(ctx2, `document.querySelector('#summary').value === 'the sentence I highlighted'`, 3*time.Second), "highlighted text is used as the summary instead of the description")

	// A page that cannot be read still saves, from the tab's own title and address.
	ctx3, close3 := popupPage(map[string]any{"server": base, "token": code}, "https://example.com/doc.pdf", "A PDF", nil)
	defer close3()
	must(chromedp.Run(ctx3, chromedp.WaitVisible(`#title`, chromedp.ByQuery)), "third popup")
	check(waitJS(ctx3, `document.querySelector('#title').value === 'A PDF'`, 3*time.Second), "an unreadable page falls back to the tab's title")

	// Pages that cannot be saved.
	ctx4, close4 := popupPage(map[string]any{"server": base, "token": code}, "chrome://extensions", "Extensions", nil)
	defer close4()
	check(waitJS(ctx4, `document.body.innerText.includes('can’t be saved')`, 4*time.Second), "a chrome:// page is not offered for saving")

	// A bad or revoked code sends the person back to connect, not to a dead end.
	ctx5, close5 := popupPage(map[string]any{"server": base, "token": "tdn_notarealtoken"}, "https://example.com/c", "C", pg)
	defer close5()
	check(waitJS(ctx5, `document.querySelector('#code') !== null && document.body.innerText.includes('no longer works')`, 5*time.Second), "a code that no longer works goes back to the connect screen with an explanation")

	// First run: not connected yet, and the address is remembered from the download.
	ctx6, close6 := popupPage(map[string]any{}, "https://example.com/d", "D", pg)
	defer close6()
	check(waitJS(ctx6, `document.querySelector('#code') !== null && document.querySelector('#server') !== null`, 4*time.Second), "an unconnected popup asks for the address and code")
	typeInto(ctx6, `#server`, base)
	typeInto(ctx6, `#code`, code)
	click(ctx6, `[...document.querySelectorAll('button')].find(b => b.textContent === 'Connect')`)
	check(waitJS(ctx6, `!!document.querySelector('#list') && !!document.querySelector('#list option')`, 6*time.Second), "entering them connects, and the save form follows")
	click(ctx6, `[...document.querySelectorAll('button')].find(b => b.textContent === 'Disconnect')`)
	check(waitJS(ctx6, `document.querySelector('#code') !== null`, 3*time.Second), "Disconnect forgets the code")
}
