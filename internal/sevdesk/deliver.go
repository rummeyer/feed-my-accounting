package sevdesk

import (
	"fmt"
	"log"
	"os"
	"strings"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/email"
	"feed-my-accounting/internal/pdfdoc"
)

var logger = log.New(os.Stderr, "[sevdesk] ", log.LstdFlags)

// accounts are the booking accounts set: by kind of receipt for Vodafone's, by vendor for the
// others — Apple, Amazon, a further sender's rule by its name.
func accounts(cfg *config.Config) map[string]string {
	api := cfg.Accounting.Sevdesk
	all := map[string]string{
		KindVodafoneMobile: api.VodafoneMobile,
		KindVodafoneCable:  api.VodafoneCable,
		"Apple":            api.Apple,
		"Amazon":           api.Amazon,
	}
	for _, rule := range cfg.MailReceipts.Rules {
		if rule.On() {
			all[rule.Name] = rule.Account
		}
	}
	for key, number := range all {
		if all[key] = strings.TrimSpace(number); all[key] == "" {
			delete(all, key)
		}
	}
	return all
}

// Read is what a receipt from vendor says, if it is one this package reads: Vodafone's so far.
func Read(vendor string, a email.Attachment) (Receipt, bool) {
	if !strings.EqualFold(vendor, "Vodafone") {
		return Receipt{}, false
	}
	text, err := pdfdoc.Text(a.Data, 4)
	if err != nil {
		return Receipt{}, false
	}
	return ReadVodafone(text)
}

// Deliverer files the receipts it can read as draft vouchers, by the API, each on its account;
// the others go on by mail: mailed by send. Nil unless sevDesk is reached by its API, with a
// token and an account set.
func Deliverer(cfg *config.Config, send func(vendor string, a email.Attachment) error) func(vendor string, a email.Attachment) error {
	api := cfg.Accounting.Sevdesk
	if cfg.Accounting.Provider != config.ProviderSevdeskAPI || api.Token == "" || len(accounts(cfg)) == 0 {
		return nil
	}
	client := New(api.Token)
	return func(vendor string, a email.Attachment) error {
		// Only what is read is filed: Vodafone's so far; the others' accounts wait for their readers.
		r, ok := Read(vendor, a)
		number := accounts(cfg)[r.Kind]
		if !ok || number == "" {
			return send(vendor, a)
		}
		return File(client, r, number, a)
	}
}

// File files a receipt read as a draft voucher on the account with that number: not again if
// sevDesk has one with its number already.
func File(client *Client, r Receipt, number string, a email.Attachment) error {
	if filed, err := client.Filed(r.Number); err != nil {
		return err
	} else if filed {
		logger.Printf("%s: in sevDesk already, as %s", a.Filename, r.Number)
		return nil
	}
	account, err := client.Guide(number, r.Rate)
	if err != nil {
		return err
	}
	file, err := client.Upload(a.Filename, a.Data)
	if err != nil {
		return err
	}
	comment := fmt.Sprintf("%s %s", r.Supplier, r.Date.Format("01/2006"))
	if err := client.Draft(r, account, file, comment); err != nil {
		return err
	}
	logger.Printf("%s: filed as a draft, %s %s, %.2f € on %s %s", a.Filename, r.Supplier, r.Number, r.Gross, number, account.Name)
	return nil
}

// FilesVodafone says whether Vodafone's invoices are filed by the API: sevDesk's API with a token,
// and an account for one of them at least.
func FilesVodafone(cfg *config.Config) bool {
	set := accounts(cfg)
	return cfg.Accounting.Provider == config.ProviderSevdeskAPI && cfg.Accounting.Sevdesk.Token != "" &&
		(set[KindVodafoneMobile] != "" || set[KindVodafoneCable] != "")
}
