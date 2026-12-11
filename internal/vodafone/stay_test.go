package vodafone

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"feed-my-accounting/internal/browser"
)

// loginForm is MeinVodafone's login form as it was on 30.11.2026: "Eingeloggt bleiben" and the
// overlay its ticking opens over the page, with the markup and classes the page has.
const loginForm = `<!doctype html><html><body>
<form>
<input id="username-text"><input id="passwordField-input" type="password">
<fieldset class="ws10-form-selection-control" automation-id="keep-me-logged-in-checkbox_chk">
 <div class="ws10-form-selection-control__item ws10-form-selection-control__item--checkbox">
  <input type="checkbox" class="ws10-form-selection-control__input" id="keep-me-logged-in-item" value="keep-logged-in" aria-label="Eingeloggt bleiben" %CHECKED%>
  <label class="ws10-form-selection-control__label" for="keep-me-logged-in-item"><span class="ws10-form-selection-control__text"><p>Eingeloggt bleiben</p></span></label>
 </div>
</fieldset>
<button id="submit" type="button">Anmelden</button>
</form>
<dialog class="ws10-overlay ws10-fade-in ws10-overlay--spacing ws10-overlay--left">
 <div class="ws10-overlay__close"><button class="ws10-button-icon-only" aria-label="schließen">x</button></div>
 <h2>Eingeloggt bleiben - bis zu 180 Tage</h2>
</dialog>
<script>
 const d = document.querySelector('dialog');
 document.querySelector('#keep-me-logged-in-item').addEventListener('change', (e) => { if (e.target.checked) d.showModal(); });
 d.querySelector('button').addEventListener('click', () => d.close());
</script>
</body></html>`

func replace(s, old, new string) string { return strings.ReplaceAll(s, old, new) }

func needChromium(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("chromium"); err != nil {
		if _, err := exec.LookPath("google-chrome"); err != nil {
			t.Skip("no Chromium to test with")
		}
	}
}

// stayOn opens a page and ticks "Eingeloggt bleiben" on it; it says how it went, whether the
// box is ticked after, and whether the overlay is still open.
func stayOn(t *testing.T, html string) (string, string, bool) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(html))
	}))
	defer srv.Close()
	ctx, done := browser.NewContext(browser.WithTimeout(time.Minute))
	defer done()
	if err := chromedp.Run(ctx, chromedp.Navigate(srv.URL)); err != nil {
		t.Fatal(err)
	}
	how := stayLoggedIn(ctx)
	var box string
	var open bool
	chromedp.Run(ctx, chromedp.Evaluate(stayBoxJS, &box), chromedp.Evaluate(overlayOpen, &open))
	return how, box, open
}

func TestStayLoggedInTicksAndClosesTheOverlay(t *testing.T) {
	needChromium(t)
	how, box, open := stayOn(t, replace(loginForm, "%CHECKED%", ""))
	if how != "ticked" || box != "on" || open {
		t.Errorf("got %q, box %s, overlay open %v; want ticked, on, closed", how, box, open)
	}
}

func TestStayLoggedInAlreadyTicked(t *testing.T) {
	needChromium(t)
	if how, box, _ := stayOn(t, replace(loginForm, "%CHECKED%", "checked")); how != "already" || box != "on" {
		t.Errorf("got %q, box %s", how, box)
	}
}

func TestStayLoggedInWithoutTheBox(t *testing.T) {
	needChromium(t)
	if how, _, _ := stayOn(t, `<!doctype html><form><input id="username-text"></form>`); how != "missing" {
		t.Errorf("got %q, want missing", how)
	}
}

// On the real page — no login: the page opened, the box ticked, the overlay closed, nothing
// typed or sent. Only with VODAFONE_PAGE=1: it asks vodafone.de.
func TestStayLoggedInOnVodafonesPage(t *testing.T) {
	if os.Getenv("VODAFONE_PAGE") != "1" {
		t.Skip("asks vodafone.de: VODAFONE_PAGE=1 to run")
	}
	needChromium(t)
	ctx, done := browser.NewContext(browser.WithGermanLocale(), browser.WithWindowSize(1000, 760), browser.WithTimeout(2*time.Minute))
	defer done()
	if err := chromedp.Run(ctx, chromedp.Navigate("https://www.vodafone.de/meinvodafone/account/login")); err != nil {
		t.Fatal(err)
	}
	if page := loginPage(ctx, 30*time.Second); page != "form" {
		t.Fatalf("login page shows %q", page)
	}
	browser.Pause(ctx, 2*time.Second, 3*time.Second)
	chromedp.Run(ctx, chromedp.Evaluate(`document.querySelector('#dip-consent-summary-reject-all')?.click()`, nil))
	browser.Pause(ctx, 1500*time.Millisecond, 2*time.Second)
	how := stayLoggedIn(ctx)
	var open bool
	var submit string
	chromedp.Run(ctx, chromedp.Evaluate(overlayOpen, &open),
		chromedp.Evaluate(`(() => { const b = document.querySelector('#submit'); if (!b) return 'no button'; b.scrollIntoView({ block: 'center' }); const r = b.getBoundingClientRect(); const e = document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2); return !e ? 'nothing there' : (e === b || b.contains(e)) ? 'yes' : 'covered by ' + e.tagName + '.' + e.className; })()`, &submit))
	t.Logf("Eingeloggt bleiben: %s; overlay open: %v; Anmelden clickable: %s", how, open, submit)
	if how != "ticked" || open || submit != "yes" {
		t.Errorf("got %q, overlay open %v, Anmelden clickable: %s", how, open, submit)
	}
}
