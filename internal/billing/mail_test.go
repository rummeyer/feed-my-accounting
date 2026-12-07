package billing

import (
	"bufio"
	"net"
	"strings"
	"sync"
	"testing"

	"feed-my-accounting/internal/config"
)

// fakeSMTP takes mails as a server without TLS or login would, each one's recipients and data
// kept.
type fakeSMTP struct {
	mu    sync.Mutex
	mails []sent
}

type sent struct {
	to   []string
	data string
}

func startSMTP(t *testing.T) (*fakeSMTP, string, int) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	f := &fakeSMTP{}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go f.serve(c)
		}
	}()
	addr := l.Addr().(*net.TCPAddr)
	return f, "127.0.0.1", addr.Port
}

func (f *fakeSMTP) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	say := func(s string) { c.Write([]byte(s + "\r\n")) }
	say("220 fake")
	var m sent
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		cmd := strings.ToUpper(strings.TrimSpace(line))
		switch {
		case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
			say("250 fake")
		case strings.HasPrefix(cmd, "RCPT TO:"):
			m.to = append(m.to, strings.Trim(strings.TrimSpace(line)[8:], "<> "))
			say("250 ok")
		case cmd == "DATA":
			say("354 go on")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil || l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			m.data = b.String()
			f.mu.Lock()
			f.mails = append(f.mails, m)
			f.mu.Unlock()
			m = sent{}
			say("250 taken")
		case cmd == "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

// Issued with DATEV by mail: the customer gets the invoice and its Zeitnachweis with the mail's
// text; DATEV's address for invoices sent the invoice alone.
func TestIssueMailsCustomerAndDatev(t *testing.T) {
	f, host, port := startSMTP(t)
	cfg := testConfig(t)
	cfg.Accounting.Provider = config.ProviderDatevMail
	cfg.Accounting.DatevMail.Outgoing = "ausgang@example.com"
	cfg.Mail.SMTPHost, cfg.Mail.SMTPPort, cfg.Mail.From = host, port, "max@example.com"
	draft(t, cfg)
	is, err := Issue(cfg, "")
	if !is.Mailed || !is.Datev {
		t.Fatalf("issued: %+v %v", is, err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.mails) != 2 {
		t.Fatalf("%d mails", len(f.mails))
	}
	customer, datev := f.mails[0], f.mails[1]
	if customer.to[0] != "rechnung@acme.example" || datev.to[0] != "ausgang@example.com" {
		t.Errorf("to %v and %v", customer.to, datev.to)
	}
	for _, want := range []string{"11_2026_Rechnung_0001.pdf", "11_2026_Rechnung_0001_Zeitnachweis.pdf"} {
		if !strings.Contains(customer.data, want) {
			t.Errorf("the customer's mail without %q", want)
		}
	}
	if !strings.Contains(customer.data, "Subject: =?UTF-8?q?Rechnung_0001_=E2=80=93_Muster_Consulting_GmbH?=") || !strings.Contains(customer.data, "Zeitnachweis") || !strings.Contains(customer.data, "November 2026") {
		t.Error("the customer's mail: its text")
	}
	if !strings.Contains(datev.data, "11_2026_Rechnung_0001.pdf") || strings.Contains(datev.data, "Zeitnachweis.pdf") {
		t.Error("DATEV's mail: the invoice alone")
	}
}
