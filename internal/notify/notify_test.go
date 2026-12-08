package notify

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"feed-my-accounting/internal/config"
)

func pushCfg(on bool) *config.Config {
	cfg := &config.Config{}
	cfg.Notify.Pushover.Enabled, cfg.Notify.Pushover.Token, cfg.Notify.Pushover.User, cfg.Notify.Pushover.Device = on, "tok", "usr", "phone"
	return cfg
}

// Off, or without token and user: nothing sent, no error.
func TestNotifyOn(t *testing.T) {
	if NotifyOn(pushCfg(false)) || !NotifyOn(pushCfg(true)) {
		t.Error("switch")
	}
	cfg := pushCfg(true)
	cfg.Notify.Pushover.User = ""
	if NotifyOn(cfg) {
		t.Error("without a user: on")
	}
	if err := Push(cfg, "x", "y"); err != nil {
		t.Errorf("off: %v", err)
	}
}

// The message as Pushover's API takes it; its errors said in its own words.
func TestPush(t *testing.T) {
	var got map[string]string
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		got = map[string]string{}
		for k := range r.PostForm {
			got[k] = r.PostForm.Get(k)
		}
		w.WriteHeader(status)
		if status != http.StatusOK {
			w.Write([]byte(`{"status":0,"errors":["application token is invalid"]}`))
		}
	}))
	defer srv.Close()
	old := PushoverURL
	PushoverURL = srv.URL
	defer func() { PushoverURL = old }()

	if err := Push(pushCfg(true), "Kundenrechnung", "Entwurf 12/2026"); err != nil {
		t.Fatal(err)
	}
	if got["token"] != "tok" || got["user"] != "usr" || got["device"] != "phone" || got["title"] != "Kundenrechnung" || got["message"] != "Entwurf 12/2026" {
		t.Errorf("sent %v", got)
	}
	status = http.StatusBadRequest
	if err := Push(pushCfg(true), "a", "b"); err == nil || !strings.Contains(err.Error(), "application token is invalid") {
		t.Errorf("refused: %v", err)
	}
}
