package pdfdoc

import (
	"bytes"
	"context"
	"fmt"
	"strings"

	"github.com/ledongthuc/pdf"
	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

// Text is the plain text of a PDF's first pages, up to pages of them: what a report or an
// invoice says, to read figures from. A PDF locked against changes only — Strato's — is
// unlocked first: it opens without a password, but the reader cannot decrypt it itself.
func Text(data []byte, pages int) (string, error) {
	reader, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		var plain bytes.Buffer
		if derr := api.Decrypt(context.Background(), bytes.NewReader(data), &plain, model.NewDefaultConfiguration()); derr != nil {
			return "", fmt.Errorf("opening PDF: %w", err)
		}
		if reader, err = pdf.NewReader(bytes.NewReader(plain.Bytes()), int64(plain.Len())); err != nil {
			return "", fmt.Errorf("opening PDF: %w", err)
		}
	}
	var text strings.Builder
	for i := 1; i <= min(reader.NumPage(), pages); i++ {
		page := reader.Page(i)
		if page.V.IsNull() {
			continue
		}
		if content, err := page.GetPlainText(nil); err == nil {
			text.WriteString(content)
		}
	}
	return text.String(), nil
}
