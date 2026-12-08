package upload

import (
	"bufio"
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/ledger"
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

// A photo becomes a PDF of one page; a PDF stays as it is; anything else is refused.
func TestToPDF(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 300, 500))
	img.Set(10, 10, color.Black)
	var buf bytes.Buffer
	png.Encode(&buf, img)
	pdf, err := ToPDF(buf.Bytes())
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF")) {
		t.Fatalf("photo: %v", err)
	}
	if same, _ := ToPDF(pdf); !bytes.Equal(same, pdf) {
		t.Error("a PDF changed")
	}
	// The same photo again, later: the same PDF, so that it is known as sent.
	time.Sleep(1100 * time.Millisecond)
	if again, _ := ToPDF(buf.Bytes()); !bytes.Equal(again, pdf) {
		t.Error("the same photo, another PDF")
	}
	if _, err := ToPDF([]byte("hello")); err != ErrKind {
		t.Errorf("text: %v", err)
	}
}

// Sent the receipts' way: to the books, named by who and when, noted — and not a second time.
func TestSend(t *testing.T) {
	f, host, port := startSMTP(t)
	cfg := &config.Config{Dir: t.TempDir()}
	cfg.Mail.SMTPHost, cfg.Mail.SMTPPort, cfg.Mail.From = host, port, "max@example.com"
	cfg.Accounting.Autobox = "autobox@example.com"
	pdf := []byte("%PDF-1.4 a hotel's invoice")
	day := time.Date(2026, 12, 14, 0, 0, 0, 0, time.Local)
	name, err := Send(cfg, "Hotel Adler", day, pdf)
	if err != nil || name != "12_2026_Rechnung_Hotel-Adler_14122026.pdf" {
		t.Fatalf("%q %v", name, err)
	}
	if len(f.mails) != 1 || f.mails[0].to[0] != "autobox@example.com" || !strings.Contains(f.mails[0].data, "Hotel-Adler_14122026.pdf") {
		t.Fatalf("mails: %+v", f.mails)
	}
	d, _ := ledger.LedgerOf(cfg).Data()
	if len(d.Docs) != 1 || d.Docs[0].Source != "Hotel Adler" || d.Docs[0].Month != "2026-12" {
		t.Errorf("ledger: %+v", d.Docs)
	}
	if _, err := Send(cfg, "Hotel Adler", day, pdf); err == nil || len(f.mails) != 1 {
		t.Errorf("twice: %v, %d mails", err, len(f.mails))
	}
	// Another receipt of the same issuer and day: its own name.
	if name, err := Send(cfg, "Hotel Adler", day, []byte("%PDF-1.4 the second night")); err != nil || name != "12_2026_Rechnung_Hotel-Adler_14122026_2.pdf" {
		t.Errorf("second: %q %v", name, err)
	}
	if _, err := Send(cfg, " ", day, pdf); err == nil {
		t.Error("no issuer: sent")
	}
}
