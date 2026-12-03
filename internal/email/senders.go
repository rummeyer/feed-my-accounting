package email

import (
	"crypto/tls"
	"fmt"
	"strings"
	"time"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/client"
)

// SenderMail is a mail with a PDF attached, as a scan for new senders sees it: by its envelope and
// its structure only, nothing of it read.
type SenderMail struct {
	Addr    string // the sender's address, lower case
	Name    string // the sender's name, as the mail says it
	Host    string // the sender's domain, lower case
	Subject string
	Date    time.Time
	PDF     string // the first PDF's name
}

// ScanPDFSenders are the mails with a PDF attached since since, in the folders of every mailbox —
// for proposing rules for senders not known yet. A further mailbox failing is said and skipped.
func ScanPDFSenders(cfg MailConfig, folders []string, since time.Time) ([]SenderMail, error) {
	if len(folders) == 0 {
		folders = []string{"INBOX"}
	}
	var all []SenderMail
	for i, account := range cfg.accounts() {
		got, err := scanAccount(account, folders, since)
		if err != nil {
			if i == 0 {
				return nil, err
			}
			logger.Printf("WARNING: mailbox %s: %v", account.Username, err)
			continue
		}
		all = append(all, got...)
	}
	return all, nil
}

func scanAccount(cfg MailConfig, folders []string, since time.Time) ([]SenderMail, error) {
	c, err := client.DialTLS(fmt.Sprintf("%s:%d", cfg.IMAPHost, cfg.IMAPPort), &tls.Config{ServerName: cfg.IMAPHost})
	if err != nil {
		return nil, fmt.Errorf("connecting to IMAP server: %w", err)
	}
	defer c.Logout()
	if err := c.Login(cfg.Username, cfg.Password); err != nil {
		return nil, fmt.Errorf("IMAP login: %w", err)
	}
	var all []SenderMail
	for _, folder := range folders {
		mbox, err := c.Select(folder, true)
		if err != nil || mbox.Messages == 0 {
			continue // a folder not there in this mailbox
		}
		criteria := imap.NewSearchCriteria()
		criteria.SentSince = since
		seqs, err := c.Search(criteria)
		if err != nil {
			return nil, fmt.Errorf("searching %s: %w", folder, err)
		}
		if len(seqs) == 0 {
			continue
		}
		set := new(imap.SeqSet)
		set.AddNum(seqs...)
		ch := make(chan *imap.Message, 50)
		done := make(chan error, 1)
		go func() { done <- c.Fetch(set, []imap.FetchItem{imap.FetchEnvelope, imap.FetchBodyStructure}, ch) }()
		for msg := range ch {
			if msg.Envelope == nil || msg.BodyStructure == nil || len(msg.Envelope.From) == 0 {
				continue
			}
			pdf := firstPDF(msg.BodyStructure)
			if pdf == "" {
				continue
			}
			from := msg.Envelope.From[0]
			all = append(all, SenderMail{
				Addr: strings.ToLower(from.Address()), Name: from.PersonalName, Host: strings.ToLower(from.HostName),
				Subject: msg.Envelope.Subject, Date: msg.Envelope.Date, PDF: pdf,
			})
		}
		if err := <-done; err != nil {
			return nil, fmt.Errorf("reading %s: %w", folder, err)
		}
	}
	return all, nil
}

// firstPDF is the name of a mail's first PDF attached, by its structure; "" without one.
func firstPDF(bs *imap.BodyStructure) string {
	name := ""
	bs.Walk(func(path []int, part *imap.BodyStructure) bool {
		if name != "" {
			return false
		}
		file := part.DispositionParams["filename"]
		if file == "" {
			file = part.Params["name"]
		}
		if strings.EqualFold(part.MIMEType+"/"+part.MIMESubType, "application/pdf") || strings.HasSuffix(strings.ToLower(file), ".pdf") {
			if file == "" {
				file = "document.pdf"
			}
			name = file
			return false
		}
		return true
	})
	return name
}
