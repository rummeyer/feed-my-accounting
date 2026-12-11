package pdfdoc

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/ledongthuc/pdf"
	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

// Text is the plain text of a PDF's first pages, up to pages of them: what a report or an
// invoice says, to read figures from. A PDF locked against changes only — Strato's — is
// unlocked first: it opens without a password, but the reader cannot decrypt it itself. A PDF
// whose text the reader finds none of — sevDesk's own invoice keeps it in form objects — is
// given to pdftotext, by its layout, if that is installed.
func Text(data []byte, pages int) (string, error) {
	text, err := readText(data, pages)
	if err == nil && strings.TrimSpace(text) == "" {
		if t := LayoutText(data, pages); t != "" {
			return t, nil
		}
	}
	return text, err
}

// LayoutText is a PDF's text by poppler's pdftotext, its layout kept — the columns of a table in
// one line, as the page shows them: "" if pdftotext is not installed or fails.
func LayoutText(data []byte, pages int) string {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "pdftotext", "-layout", "-l", strconv.Itoa(pages), "-", "-")
	cmd.Stdin = bytes.NewReader(data)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return string(out)
}

func readText(data []byte, pages int) (string, error) {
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
