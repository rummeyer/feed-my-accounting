package pdfdoc

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/ledongthuc/pdf"
)

// Text is the plain text of a PDF's first pages, up to pages of them: what a report or an
// invoice says, to read figures from.
func Text(data []byte, pages int) (string, error) {
	reader, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("opening PDF: %w", err)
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
