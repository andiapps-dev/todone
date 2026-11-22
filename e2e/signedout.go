package main

import (
	"context"
	"fmt"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

// signedOutScenarios checks, in a real browser, what no screen test can (jsdom does no layout): on a wide window the
// sign-in page is centred on the whole window. The lists sidebar belongs to signed-in people, so it must not take
// room from, or be there at all on, the page for someone who has not signed in.
func signedOutScenarios() {
	fmt.Println("the sign-in page on a wide window")
	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath("/usr/bin/google-chrome"), chromedp.Flag("no-sandbox", true), chromedp.Flag("headless", true),
		chromedp.WindowSize(1400, 900))
	actx, c1 := chromedp.NewExecAllocator(context.Background(), opts...)
	defer c1()
	ctx, c2 := chromedp.NewContext(actx)
	defer c2()
	ctx, c3 := context.WithTimeout(ctx, 60*time.Second)
	defer c3()

	must(chromedp.Run(ctx, network.Enable(), emulation.SetDeviceMetricsOverride(1400, 900, 1, false), chromedp.Navigate(base+"/"), chromedp.WaitVisible(`.gate a.btn.primary`, chromedp.ByQuery)), "load the sign-in page on a wide window")
	check(waitJS(ctx, `!document.querySelector('.sidebar')`, 3*time.Second), "there is no lists sidebar for someone who has not signed in")
	check(waitJS(ctx, `(() => { const r = document.querySelector('.gate h1').getBoundingClientRect(); return Math.abs((r.left + r.right) / 2 - window.innerWidth / 2) < 12; })()`, 3*time.Second), "the sign-in page is centred on the window")
	check(waitJS(ctx, `(() => { const r = document.querySelector('.gate a.btn.primary').getBoundingClientRect(); return Math.abs((r.left + r.right) / 2 - window.innerWidth / 2) < 12; })()`, 3*time.Second), "and so is its button")
}
