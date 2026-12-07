package billing

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/einvoice"
	"feed-my-accounting/internal/harvest"

	"github.com/pdfcpu/pdfcpu/pkg/api"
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

// readable is a mail's subject and its text, decoded.
func readable(t *testing.T, data string) (subject, text string) {
	t.Helper()
	msg, err := mail.ReadMessage(strings.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	subject, _ = new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	_, params, _ := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	r := multipart.NewReader(msg.Body, params["boundary"])
	for {
		part, err := r.NextPart() // the text is quoted-printable: undone by the reader
		if err != nil {
			break
		}
		if strings.HasPrefix(part.Header.Get("Content-Type"), "text/plain") {
			b, _ := io.ReadAll(part)
			text = string(b)
		}
	}
	return subject, text
}

// attachments are a mail's attached files by name, decoded.
func attachments(t *testing.T, data string) map[string][]byte {
	t.Helper()
	msg, err := mail.ReadMessage(strings.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	_, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]byte{}
	r := multipart.NewReader(msg.Body, params["boundary"])
	for {
		part, err := r.NextPart()
		if err != nil {
			break
		}
		if name := part.FileName(); name != "" {
			raw, _ := io.ReadAll(part)
			data, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(string(raw)), ""))
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			out[name] = data
		}
	}
	return out
}

// Issued with DATEV by mail: the customer gets the mail as sevDesk sent it — one PDF, the
// invoice with the XRechnung inside and its Zeitnachweis behind, and the Zeitnachweis on its own;
// DATEV's address for invoices sent the invoice alone.
func TestIssueMailsCustomerAndDatev(t *testing.T) {
	f, host, port := startSMTP(t)
	cfg := testConfig(t)
	cfg.Accounting.Provider = config.ProviderDatevMail
	cfg.Accounting.DatevMail.Outgoing = "ausgang@example.com"
	cfg.Mail.SMTPHost, cfg.Mail.SMTPPort, cfg.Mail.From = host, port, "max@example.com"
	d := draft(t, cfg)
	from := time.Date(2026, 11, 1, 0, 0, 0, 0, time.Local)
	wl, err := harvest.WorkLog("Muster Consulting GmbH", "", from, from.AddDate(0, 1, -1),
		[]harvest.Entry{{Date: from.AddDate(0, 0, 2), Client: "Acme GmbH", Project: "Beratung", Task: "Architektur", Person: "Max Mustermann", Notes: "Prüfung", Hours: 8, Billable: true}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(d.WorkLog, wl, 0o600)
	is, err := Issue(cfg, "")
	if !is.Mailed || !is.Datev || is.Mail == "" {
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
	subject, text := readable(t, customer.data)
	if subject != "Rechnung Nr. 0001 von Muster Consulting GmbH zur Bestellung Nr. 4500012345" || !strings.Contains(text, "meiner Rechnung sowie des Zeitnachweises") {
		t.Errorf("the customer's mail: %q %q", subject, text)
	}
	// As sevDesk's: the one PDF by its number, the work log once more on its own.
	got := attachments(t, customer.data)
	both, ok := got["0001.pdf"]
	if len(got) != 2 || !ok || len(got["11_2026_Rechnung_0001_Zeitnachweis.pdf"]) == 0 {
		t.Fatalf("the customer's attachments: %d", len(got))
	}
	invoice, _ := os.ReadFile(is.File)
	pages := func(pdf []byte) int {
		n, err := api.PageCount(context.Background(), bytes.NewReader(pdf), nil)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if pages(both) != pages(invoice)+pages(wl) {
		t.Errorf("one PDF: %d pages, the invoice %d, the work log %d", pages(both), pages(invoice), pages(wl))
	}
	x, err := einvoice.XMLFromPDF(both)
	if err != nil || !strings.Contains(string(x), "<ram:ID>0001</ram:ID>") || !strings.Contains(string(x), `filename="0001_Zeitnachweis.pdf"`) {
		t.Errorf("the XRechnung in the customer's PDF, the work log in it: %v", err)
	}
	// For CI: the PDF to veraPDF, its XRechnung — the work log inside — to KoSIT's validator.
	if dir := os.Getenv("EINVOICE_SAMPLE"); dir != "" {
		os.WriteFile(filepath.Join(dir, "sample-with-worklog.pdf"), both, 0o644)
		os.WriteFile(filepath.Join(dir, "xrechnung-with-worklog.xml"), x, 0o644)
	}
	if got := attachments(t, datev.data); len(got) != 1 || pages(got["11_2026_Rechnung_0001.pdf"]) != pages(invoice) {
		t.Error("DATEV's mail: the invoice alone")
	}
}
