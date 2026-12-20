package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"

	"heliosian/internal/capture"
	"heliosian/internal/logging"
)

func main() {
	url := flag.String("url", "https://who.heliosiandev.com:8080/people", "page to load")
	wait := flag.Duration("wait", 4*time.Second, "how long to listen after the page loads")
	click := flag.String("click", "", "css selector(s) to click once the page is up, several separated by |, so an error behind a button shows too")
	out := flag.String("out", "", "also save a viewport screenshot here after the clicks, as the page then stands")
	dialog := flag.String("dialog", "dismiss", "how to answer an alert/confirm/prompt a click opens - accept or dismiss - printing what it asked either way")
	answer := flag.String("answer", "", "what to type into a prompt() before accepting it, with --dialog accept")
	hover := flag.String("hover", "", "css selector to rest the mouse on before the screenshot, for a tooltip")
	scroll := flag.String("scroll", "", "scroll the page before the screenshot: bottom, or a number of pixels")
	height := flag.Int("height", 800, "viewport height")
	typed := flag.String("type", "", "text to type into whatever has focus once the clicks are done, for a search box a click opened")
	keys := flag.String("keys", "", "text to type at the page itself, with nothing focused, for a shortcut the page listens for")
	after := flag.String("after", "", "css selector(s) to click after typing, | separated, for the result the typing brought up")
	flag.Parse()
	ctx, cancel := capture.Launch()
	defer cancel()
	ctx, cancelBrowser := chromedp.NewContext(ctx)
	defer cancelBrowser()
	ctx, cancelTimeout := context.WithTimeout(ctx, 40*time.Second)
	defer cancelTimeout()
	n := 0
	err := chromedp.Listen(ctx, func(ev any) {
		switch e := ev.(type) {
		case *runtime.EventConsoleAPICalled:
			n++
			fmt.Printf("console.%s:", e.Type)
			for _, arg := range e.Args {
				if arg.Value != nil {
					fmt.Printf(" %s", arg.Value)
				} else {
					fmt.Printf(" %s", arg.Description)
				}
			}
			fmt.Println()
		case *page.EventJavascriptDialogOpening:
			n++
			fmt.Printf("%s: %s\n", e.Type, e.Message)
			params := page.HandleJavaScriptDialogParams{Accept: *dialog == "accept", PromptText: *answer}
			go chromedp.Call(ctx, page.HandleJavaScriptDialog, params)
		case *runtime.EventExceptionThrown:
			n++
			d := e.ExceptionDetails
			where := ""
			if d.URL != "" {
				where = fmt.Sprintf(" at %s:%d:%d", d.URL, d.LineNumber, d.ColumnNumber)
			}
			text := d.Text
			if d.Exception != nil && d.Exception.Description != "" {
				text = d.Exception.Description
			}
			fmt.Printf("exception%s: %s\n", where, text)
		}
	})
	if err != nil {
		logging.Fatal("listen", "error", err)
	}
	actions := []chromedp.Action[chromedp.Void]{chromedp.EmulateViewport(1280, int64(*height)), chromedp.Navigate(*url), chromedp.Sleep(*wait / 2)}
	actions = append(actions, capture.Clicks(*click)...)
	if *typed != "" {
		actions = append(actions, chromedp.SendKeys(chromedp.CSS(":focus"), *typed), chromedp.Sleep(500*time.Millisecond))
	}
	if *keys != "" {
		actions = append(actions, chromedp.KeyEvent(*keys), chromedp.Sleep(500*time.Millisecond))
	}
	actions = append(actions, capture.Clicks(*after)...)
	if *scroll != "" {
		to := "document.documentElement.scrollHeight"
		if *scroll != "bottom" {
			to = *scroll
		}
		actions = append(actions, chromedp.Evaluate[chromedp.Void]("window.scrollTo(0, "+to+"), true"), chromedp.Sleep(300*time.Millisecond))
	}
	if *hover != "" {
		script := fmt.Sprintf(`(() => { const e = document.querySelector(%q); for (const t of ['mouseover', 'mouseenter', 'pointerover', 'pointerenter']) { e.dispatchEvent(new (t.startsWith('pointer') ? PointerEvent : MouseEvent)(t, {bubbles: t.endsWith('over'), pointerType: 'mouse'})); } return true; })()`, *hover)
		actions = append(actions, chromedp.WaitVisible(chromedp.CSS(*hover)), chromedp.Evaluate[chromedp.Void](script), chromedp.Sleep(300*time.Millisecond))
	}
	actions = append(actions, chromedp.Sleep(*wait/2))
	var png []byte
	if *out != "" {
		actions = append(actions, capture.Into(chromedp.CaptureScreenshot(), &png))
	}
	if err := chromedp.Do(ctx, actions...); err != nil {
		logging.Fatal("load", "url", *url, "error", err)
	}
	if *out != "" {
		if err := os.WriteFile(*out, png, 0o644); err != nil {
			logging.Fatal("write screenshot", "path", *out, "error", err)
		}
	}
	if n == 0 {
		fmt.Println("(nothing logged)")
	}
}
