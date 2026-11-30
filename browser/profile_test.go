package browser

import (
	"context"
	"os/exec"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

// A cookie set just before the browser is done is in the profile the next time: Chrome writes
// its cookies only every 30 seconds, or when it closes — not when it is killed.
func TestProfileKeepsACookieSetJustBeforeClosing(t *testing.T) {
	if _, err := exec.LookPath("chromium"); err != nil {
		if _, err := exec.LookPath("google-chrome"); err != nil {
			t.Skip("no Chromium to test with")
		}
	}
	profile := t.TempDir()
	expires := cdp.TimeSinceEpoch(time.Now().Add(24 * time.Hour))

	ctx, done := NewContext(WithProfile(profile), WithTimeout(time.Minute))
	err := chromedp.Run(ctx,
		chromedp.Navigate("about:blank"),
		chromedp.ActionFunc(func(ctx2 context.Context) error {
			return network.SetCookie("remembered", "yes").WithDomain("example.com").WithPath("/").
				WithExpires(&expires).Do(ctx2)
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	done() // at once: no 30 seconds for Chrome to write it by itself

	ctx, done = NewContext(WithProfile(profile), WithTimeout(time.Minute))
	defer done()
	var cookies []*network.Cookie
	if err := chromedp.Run(ctx, chromedp.Navigate("about:blank"), chromedp.ActionFunc(func(ctx2 context.Context) error {
		var err error
		cookies, err = network.GetCookies().WithURLs([]string{"https://example.com/"}).Do(ctx2)
		return err
	})); err != nil {
		t.Fatal(err)
	}
	for _, c := range cookies {
		if c.Name == "remembered" && c.Value == "yes" {
			return
		}
	}
	t.Errorf("the cookie was lost: %v", cookies)
}
