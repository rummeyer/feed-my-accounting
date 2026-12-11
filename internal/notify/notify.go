package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"feed-my-accounting/internal/config"
)

// Notifications go by Pushover, to the phone: a scheduled run that failed, and on the closing day
// a month whose receipts are not all there. What runs by hand is seen on the page.

// PushoverURL is where messages go; tests stand in for it.
var PushoverURL = "https://api.pushover.net/1/messages.json"

// NotifyOn says whether notifications are set up.
func NotifyOn(cfg *config.Config) bool {
	p := cfg.Notify.Pushover
	return p.Enabled && p.Token != "" && p.User != ""
}

// Push sends a notification, if they are set up; a link with it, if one is given.
func Push(cfg *config.Config, title, text string) error {
	if !NotifyOn(cfg) {
		return nil
	}
	p := cfg.Notify.Pushover
	form := url.Values{"token": {p.Token}, "user": {p.User}, "title": {title}, "message": {text}}
	if p.Device != "" {
		form.Set("device", p.Device)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, PushoverURL, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("pushover: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		var answer struct {
			Errors []string `json:"errors"`
		}
		_ = json.NewDecoder(res.Body).Decode(&answer)
		if len(answer.Errors) > 0 {
			return errors.New("pushover: " + strings.Join(answer.Errors, "; "))
		}
		return fmt.Errorf("pushover: HTTP %d", res.StatusCode)
	}
	return nil
}

// PushLogged is push, its failure only logged: what it tells of happened all the same.
func PushLogged(cfg *config.Config, title, text string) {
	if err := Push(cfg, title, text); err != nil {
		log.Printf("notification not sent: %v", err)
	}
}

// MonthNames are the months in German, as the notifications are.
var MonthNames = []string{"Januar", "Februar", "März", "April", "Mai", "Juni", "Juli", "August", "September", "Oktober", "November", "Dezember"}
