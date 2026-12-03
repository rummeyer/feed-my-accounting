package email

import (
	"testing"

	"github.com/emersion/go-imap"
)

// A mail's PDF by its structure: attached, inline or only by its type; none in a mail without.
func TestFirstPDF(t *testing.T) {
	text := &imap.BodyStructure{MIMEType: "text", MIMESubType: "plain"}
	multi := func(parts ...*imap.BodyStructure) *imap.BodyStructure {
		return &imap.BodyStructure{MIMEType: "multipart", MIMESubType: "mixed", Parts: parts}
	}
	for want, bs := range map[string]*imap.BodyStructure{
		"Rechnung.pdf": multi(text, &imap.BodyStructure{MIMEType: "application", MIMESubType: "pdf", Disposition: "attachment", DispositionParams: map[string]string{"filename": "Rechnung.pdf"}}),
		"R.PDF":        multi(text, &imap.BodyStructure{MIMEType: "application", MIMESubType: "octet-stream", Params: map[string]string{"name": "R.PDF"}}),
		"document.pdf": multi(text, &imap.BodyStructure{MIMEType: "application", MIMESubType: "pdf"}),
		"":             multi(text, &imap.BodyStructure{MIMEType: "image", MIMESubType: "png", Params: map[string]string{"name": "logo.png"}}),
	} {
		if got := firstPDF(bs); got != want {
			t.Errorf("want %q, got %q", want, got)
		}
	}
}
