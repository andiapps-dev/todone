package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"time"

	"github.com/chromedp/chromedp"
)

// attachmentScenarios: attach a picture to a task, see it on the row, open it, zoom and turn it, see in a second (fresh)
// browser that the turn was kept by the server, then remove the file.
func attachmentScenarios() {
	fmt.Println("attachments")
	dir, err := os.MkdirTemp("", "todone-e2e-attach")
	must(err, "make a folder for the picture")
	defer os.RemoveAll(dir)
	pic := filepath.Join(dir, "receipt.png")
	img := image.NewRGBA(image.Rect(0, 0, 800, 400))
	for x := 0; x < 800; x++ {
		for y := 0; y < 400; y++ {
			img.Set(x, y, color.RGBA{uint8(x / 4), uint8(y / 2), 128, 255})
		}
	}
	f, err := os.Create(pic)
	must(err, "create the picture")
	must(png.Encode(f, img), "write the picture")
	must(f.Close(), "close the picture")

	a, closeA := session(token)
	defer closeA()
	typeInto(a, `input[aria-label="New list name"]`, "Files test")
	must(chromedp.Run(a, chromedp.WaitVisible(`input[aria-label="New task"]`, chromedp.ByQuery)), "enter the list")
	typeInto(a, `input[aria-label="New task"]`, "Keep the receipt")
	check(waitJS(a, `document.querySelectorAll('li.task').length === 1`, 3*time.Second), "a task to attach to")
	openTask(a, `document.querySelector('li.task .task-main')`)
	check(waitJS(a, `!!document.querySelector('.attach-section')`, 4*time.Second), "the details have an Attachments section")

	must(chromedp.Run(a, chromedp.SetUploadFiles(`input.attach-file`, []string{pic}, chromedp.ByQuery)), "choose the picture")
	check(waitJS(a, `[...document.querySelectorAll('.attach-row .attach-name')].some(n => n.textContent === 'receipt.png')`, 6*time.Second), "the file is listed under its name")
	check(waitJS(a, `!!document.querySelector('.sync-dot[data-pending="0"]') && !document.querySelector('.attach-row.waiting')`, 10*time.Second), "and it has gone up to the server")
	check(waitJS(a, `!!document.querySelector('.attach-thumb')`, 6*time.Second), "a thumbnail of it is shown")

	// Open it: full screen, at its own size scaled to fit, then zoom in and turn it.
	click(a, `document.querySelector('.attach-open')`)
	check(waitJS(a, `!!document.querySelector('.viewer-stage img') && document.querySelector('.viewer-stage img').naturalWidth === 800`, 6*time.Second), "tapping it opens the picture")
	var fitTf string
	eval(a, `document.querySelector('.viewer-stage img').style.transform`, &fitTf)
	eval(a, `(() => { const s = document.querySelector('.viewer-stage'); s.dispatchEvent(new WheelEvent('wheel', {deltaY: -600, clientX: innerWidth / 2, clientY: innerHeight / 2, bubbles: true, cancelable: true})) })()`, nil)
	check(waitJS(a, `document.querySelector('.viewer-stage img').style.transform !== `+fmt.Sprintf("%q", fitTf), 2*time.Second), "the wheel zooms it")
	click(a, `document.querySelector('.viewer-btn[aria-label="Turn right"]')`)
	check(waitJS(a, `document.querySelector('.viewer-stage img').style.transform.includes('rotate(90deg)')`, 2*time.Second), "turning it right turns it")
	check(waitJS(a, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 10*time.Second), "the turn reached the server")
	click(a, `document.querySelector('.viewer-btn[aria-label="Close the picture"]')`)
	check(waitJS(a, `!document.querySelector('.viewer')`, 2*time.Second), "closing leaves the details as they were")

	// A fresh browser knows only what the server says: the file, and how it was turned.
	b, closeB := session(token)
	defer closeB()
	check(waitJS(b, `[...document.querySelectorAll('a.list-card')].some(c => c.innerText.includes('Files test'))`, 10*time.Second), "a second browser finds the list")
	click(b, `[...document.querySelectorAll('a.list-card')].find(c => c.innerText.includes('Files test'))`)
	check(waitJS(b, `document.querySelectorAll('li.task').length === 1`, 8*time.Second), "a second browser has the task")
	check(waitJS(b, `/📎 1/.test(document.querySelector('li.task .chips')?.innerText ?? '')`, 4*time.Second), "its row shows one file")
	openTask(b, `document.querySelector('li.task .task-main')`)
	click(b, `(() => { const t = document.querySelector('.attach-open'); return t })()`)
	check(waitJS(b, `!!document.querySelector('.viewer-stage img') && document.querySelector('.viewer-stage img').naturalWidth === 800`, 8*time.Second), "it opens there, fetched from the server")
	check(waitJS(b, `document.querySelector('.viewer-stage img').style.transform.includes('rotate(90deg)')`, 2*time.Second), "turned the way it was left")
	click(b, `document.querySelector('.viewer-btn[aria-label="Close the picture"]')`)

	// Remove it.
	click(a, `document.querySelector('button[aria-label="Remove receipt.png"]')`)
	check(waitJS(a, `!document.querySelector('.attach-row')`, 3*time.Second), "removing it takes it off the task")
	check(waitJS(a, `!!document.querySelector('.sync-dot[data-pending="0"]')`, 10*time.Second), "the removal reached the server")
}
