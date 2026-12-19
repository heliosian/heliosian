package capture

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/remote"
)

const (
	Port      = "9222"
	DevTools  = "http://localhost:" + Port
	startWait = 10 * time.Second
)

type Options struct {
	URL           string
	Wait          string
	Remote        bool
	Cookie        string
	Click         string
	Settle        time.Duration
	Width, Height int
}

func Start() (string, error) {
	profile, err := filepath.Abs("local/capture-profile")
	if err != nil {
		return "", err
	}
	if running() {
		return profile, nil
	}
	if err := os.MkdirAll(profile, 0o700); err != nil {
		return "", err
	}
	cmd := exec.Command("open", "-na", "Google Chrome", "--args",
		"--user-data-dir="+profile,
		"--remote-debugging-port="+Port,
		"--no-first-run",
		"--no-default-browser-check")
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("launch chrome: %w", err)
	}
	deadline := time.Now().Add(startWait)
	for !running() {
		if time.Now().After(deadline) {
			return "", fmt.Errorf("capture browser did not come up on %s", DevTools)
		}
		time.Sleep(100 * time.Millisecond)
	}
	return profile, nil
}

func running() bool {
	resp, err := http.Get(DevTools + "/json/version")
	if err != nil {
		return false
	}
	resp.Body.Close()
	return true
}

func Launch() (context.Context, context.CancelFunc) {
	return chromedp.NewExecAllocator(context.Background(), append(chromedp.DefaultExecAllocatorOptions[:], chromedp.Flag("ignore-certificate-errors", true))...)
}

func Attach(id string) (context.Context, context.CancelFunc) {
	ctx, cancelAllocator := remote.NewAllocator(context.Background(), DevTools)
	ctx, cancelTab := chromedp.NewContext(ctx, chromedp.WithTargetID(target.ID(id)))
	return ctx, func() {
		cancelTab()
		cancelAllocator()
	}
}

func NewTab() (string, error) {
	req, err := http.NewRequest(http.MethodPut, DevTools+"/json/new?url=about:blank", nil)
	if err != nil {
		return "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("capture browser not reachable on %s, run tools/capturebrowser first: %w", DevTools, err)
	}
	defer resp.Body.Close()
	t := struct {
		ID string `json:"id"`
	}{}
	if err := json.NewDecoder(resp.Body).Decode(&t); err != nil {
		return "", err
	}
	if t.ID == "" {
		return "", fmt.Errorf("capture browser did not create a tab")
	}
	return t.ID, nil
}

func Cookies(address, header string) ([]chromedp.Action[chromedp.Void], error) {
	u, err := url.Parse(address)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", address, err)
	}
	actions := []chromedp.Action[chromedp.Void]{}
	for _, pair := range strings.Split(header, ";") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		name, value, ok := strings.Cut(pair, "=")
		if !ok {
			return nil, fmt.Errorf("cookie must be name=value, got %q", pair)
		}
		params := network.SetCookieParams{Name: name, Value: value, Domain: u.Hostname(), Path: "/"}
		actions = append(actions, chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
			_, err := cdp.Call(ctx, t, network.SetCookie, params)
			return err
		}))
	}
	return actions, nil
}

func Clicks(selectors string) []chromedp.Action[chromedp.Void] {
	actions := []chromedp.Action[chromedp.Void]{}
	if selectors == "" {
		return actions
	}
	for _, sel := range strings.Split(selectors, "|") {
		sel = strings.TrimSpace(sel)
		actions = append(actions,
			chromedp.WaitVisible(chromedp.CSS(sel)),
			chromedp.Click(chromedp.CSS(sel)),
			chromedp.Sleep(500*time.Millisecond),
		)
	}
	return actions
}

func PNG(opts Options) ([]byte, error) {
	var ctx context.Context
	var cancel context.CancelFunc
	if opts.Remote {
		id, err := NewTab()
		if err != nil {
			return nil, err
		}
		ctx, cancel = Attach(id)
	} else {
		var cancelAllocator context.CancelFunc
		ctx, cancelAllocator = Launch()
		defer cancelAllocator()
		ctx, cancel = chromedp.NewContext(ctx)
	}
	defer cancel()
	ctx, cancelTimeout := context.WithTimeout(ctx, 30*time.Second)
	defer cancelTimeout()
	cookies, err := Cookies(opts.URL, opts.Cookie)
	if err != nil {
		return nil, err
	}
	actions := append([]chromedp.Action[chromedp.Void]{chromedp.EmulateViewport(int64(opts.Width), int64(opts.Height))}, cookies...)
	actions = append(actions,
		chromedp.Navigate(opts.URL),
		chromedp.WaitVisible(chromedp.CSS(opts.Wait)),
	)
	actions = append(actions, Clicks(opts.Click)...)
	if opts.Settle > 0 {
		actions = append(actions, chromedp.Sleep(opts.Settle))
	}
	if err := chromedp.Do(ctx, actions...); err != nil {
		return nil, fmt.Errorf("capture %s: %w", opts.URL, err)
	}
	png, err := chromedp.Run(ctx, chromedp.FullScreenshot(100))
	if err != nil {
		return nil, fmt.Errorf("capture %s: %w", opts.URL, err)
	}
	return png, nil
}

func Into[T any](a chromedp.Action[T], dst *T) chromedp.Action[chromedp.Void] {
	return func(ctx context.Context, t *chromedp.Target) (chromedp.Void, error) {
		v, err := a(ctx, t)
		*dst = v
		return chromedp.Void{}, err
	}
}
