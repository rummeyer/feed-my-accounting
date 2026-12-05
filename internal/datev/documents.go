package datev

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"path/filepath"
	"strings"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/email"
)

// Document types of Belege online, as DATEV names them for a client: receipts are invoices
// received; the customers' invoices go out.
const (
	InvoiceReceived = "Rechnungseingang"
	InvoiceSent     = "Rechnungsausgang"
)

// maxUpload is the most DATEV takes in one document.
const maxUpload = 20 << 20

// ErrNoClient is no client of DATEV's chosen to upload to: one is picked on the page.
var ErrNoClient = errors.New("DATEV: no client chosen (Settings › Accounting)")

// Upload puts one file into the client's Belege online, as a document of docType with a note —
// what it is, for whoever books it.
func (c *Connection) Upload(cfg config.DatevConfig, client, name string, data []byte, docType, note string) error {
	client = strings.TrimSpace(client)
	if client == "" {
		return ErrNoClient
	}
	if len(data) > maxUpload {
		return fmt.Errorf("DATEV: %s is %d MB, more than the 20 MB DATEV takes", name, len(data)>>20)
	}
	access, err := c.Access(cfg)
	if err != nil {
		return err
	}
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, filepath.Base(name)))
	h.Set("Content-Type", contentType(name))
	part, err := w.CreatePart(h)
	if err != nil {
		return err
	}
	part.Write(data)
	meta := map[string]string{"document_type": docType}
	if note = strings.TrimSpace(note); note != "" {
		meta["note"] = note
	}
	mh := textproto.MIMEHeader{}
	mh.Set("Content-Disposition", `form-data; name="metadata"`)
	mh.Set("Content-Type", "application/json")
	mpart, err := w.CreatePart(mh)
	if err != nil {
		return err
	}
	json.NewEncoder(mpart).Encode(meta)
	w.Close()

	address := c.endpoints(cfg).Documents + "/clients/" + url.PathEscape(client) + "/documents"
	req, err := http.NewRequest(http.MethodPost, address, &body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set("X-DATEV-Client-Id", strings.TrimSpace(cfg.ClientID))
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Accept", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusCreated { // 201, as DATEV answers a document taken
		text := strings.TrimSpace(string(msg))
		if len(text) > 300 {
			text = text[:300]
		}
		return fmt.Errorf("DATEV upload of %s: %s %s", name, resp.Status, text)
	}
	return nil
}

func contentType(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".pdf":
		return "application/pdf"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".xml":
		return "application/xml"
	}
	return "application/octet-stream"
}

// Deliverer is how the receipts reach the books with DATEV chosen: each uploaded to the client's
// Belege online as an invoice received, instead of mailed to sevDesk's Autobox. Nil with sevDesk.
func Deliverer(cfg *config.Config) func(vendor string, a email.Attachment) error {
	if cfg.Accounting.Provider != "datev" {
		return nil
	}
	dc, dir := cfg.Datev, cfg.Dir
	return func(vendor string, a email.Attachment) error {
		return For(dir).Upload(dc, dc.Client, a.Filename, a.Data, InvoiceReceived, vendor+" · feed-my-accounting")
	}
}
