package travelexpense

import (
	"bufio"
	"net"
	"strings"
	"testing"

	"feed-my-accounting/internal/email"
)

// smtpSink takes mails and drops them: enough for a sending to succeed.
func smtpSink(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				r := bufio.NewReader(c)
				c.Write([]byte("220 sink\r\n"))
				data := false
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					cmd := strings.ToUpper(strings.TrimSpace(line))
					switch {
					case data:
						if cmd == "." {
							data = false
							c.Write([]byte("250 ok\r\n"))
						}
					case cmd == "DATA":
						data = true
						c.Write([]byte("354 go on\r\n"))
					case cmd == "QUIT":
						c.Write([]byte("221 bye\r\n"))
						return
					default:
						c.Write([]byte("250 ok\r\n"))
					}
				}
			}()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port
}

// The travel expenses mailed go to the storage and Paperless too, as the other receipts.
func TestSendKeepsInStorage(t *testing.T) {
	r := &Result{Meals: &Document{Filename: "12_2026_Reisekosten_Verpflegungsmehraufwand.pdf", Data: []byte("%PDF")}}
	var kept []string
	cfg := Config{Mail: email.MailConfig{SMTPHost: "127.0.0.1", SMTPPort: smtpSink(t), From: "max@example.com", To: "autobox@example.com",
		Archive: func(vendor string, files []email.Attachment) error {
			for _, f := range files {
				kept = append(kept, vendor+"/"+f.Filename)
			}
			return nil
		}}}
	if err := Send(cfg, 2026, 12, r, false); err != nil {
		t.Fatal(err)
	}
	if len(kept) != 1 || kept[0] != "Reisekosten/12_2026_Reisekosten_Verpflegungsmehraufwand.pdf" {
		t.Errorf("kept: %v", kept)
	}
}
