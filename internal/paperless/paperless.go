package paperless

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"feed-my-accounting/internal/naming"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/email"
	"feed-my-accounting/internal/ledger"
)

// The receipts mailed go to Paperless-ngx too, if switched on: by its API, with the sender as the
// correspondent, the receipt's date as created, and the tags set — Firma, say, for a workflow
// there to file it by. Paperless may be on a NAS that is off most of the time: each receipt waits
// in a folder beside the configuration until Paperless takes it, tried after each sending and
// every ten minutes. Paperless refuses a file it has, so one taken twice is still one.

// paperlessLog is the upload's log, "[paperless] " first, as the modules' are.
var PaperlessLog = log.New(os.Stderr, "[paperless] ", log.LstdFlags)

// paperlessQueue is the folder beside the configuration where the receipts wait for Paperless.
const PaperlessQueue = "feed-my-accounting-paperless"

// paperlessMu keeps one upload of the waiting receipts at a time: a run's and the schedule's.
var PaperlessMu sync.Mutex

// paperlessWaiting is a receipt waiting, beside its PDF: what Paperless is told of it. Title and
// Created, where set, are taken as they are — a customer's invoice's — else made from the name.
// An invoice gets the tags set for invoices, a receipt those for receipts.
type PaperlessWaiting struct {
	Name    string `json:"name"`
	Source  string `json:"source"`
	Title   string `json:"title,omitempty"`
	Created string `json:"created,omitempty"` // 2026-11-30
	Invoice bool   `json:"invoice,omitempty"`
}

// paperlessUploaded is the record of the files Paperless took, beside the queue: each one's
// SHA-256 a line. One in it is not queued again — Paperless would refuse it, a failed task there.
const paperlessUploaded = "uploaded"

// queueForPaperless puts receipts in the queue, each under its file's SHA-256: the same twice is
// one.
func QueueForPaperless(dir, source string, files []email.Attachment) error {
	for _, f := range files {
		if err := queueOneForPaperless(dir, PaperlessWaiting{Name: filepath.Base(f.Filename), Source: source}, f.Data); err != nil {
			return err
		}
	}
	return nil
}

// queueOneForPaperless puts one file in the queue, as w says; not one Paperless took before.
func queueOneForPaperless(dir string, w PaperlessWaiting, data []byte) error {
	sum := sha256.Sum256(data)
	return QueueKeyedForPaperless(dir, w, data, hex.EncodeToString(sum[:]))
}

// queueKeyedForPaperless is queueOneForPaperless with what tells the file from others given:
// for a part of a PDF, made anew on each run and so never twice the same bytes, the whole's
// SHA-256 with the part's name.
func QueueKeyedForPaperless(dir string, w PaperlessWaiting, data []byte, id string) error {
	if len(data) == 0 {
		return nil
	}
	queue := filepath.Join(dir, PaperlessQueue)
	if err := os.MkdirAll(queue, 0o700); err != nil {
		return err
	}
	if uploadedBefore(queue, id) {
		return nil
	}
	meta, err := json.Marshal(w)
	if err != nil {
		return err
	}
	// The PDF first: a meta file is only ever beside a whole one.
	if err := os.WriteFile(filepath.Join(queue, id+".pdf"), data, 0o600); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(queue, id+".json"), meta, 0o600)
}

// dropFromPaperless takes a receipt out of the queue by its SHA-256, if it still waits there;
// whether it did. One Paperless took already is its to delete.
func DropFromPaperless(dir, hash string) bool {
	if dir == "" || hash == "" {
		return false
	}
	queue := filepath.Join(dir, PaperlessQueue)
	pdf := filepath.Join(queue, hash+".pdf")
	if _, err := os.Stat(pdf); err != nil {
		return false
	}
	// The meta file first: a PDF without one is never uploaded.
	_ = os.Remove(filepath.Join(queue, hash+".json"))
	return os.Remove(pdf) == nil
}

// paperlessDelete is the list of receipts to take out of Paperless, beside the queue: their file
// names, a line each — marked private, kept there until Paperless answers.
const paperlessDelete = "delete"

// paperlessDeletions are the receipts waiting to be deleted from Paperless.
func paperlessDeletions(queue string) []string {
	raw, err := os.ReadFile(filepath.Join(queue, paperlessDelete))
	if err != nil {
		return nil
	}
	var names []string
	for _, line := range strings.Split(string(raw), "\n") {
		if line = strings.TrimSpace(line); line != "" && !slices.Contains(names, line) {
			names = append(names, line)
		}
	}
	return names
}

// writeDeletions saves the list of receipts to delete from Paperless; none, no file.
func writeDeletions(queue string, names []string) error {
	path := filepath.Join(queue, paperlessDelete)
	if len(names) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(queue, 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(strings.Join(names, "\n")+"\n"), 0o600)
}

// queuePaperlessDelete notes a receipt to delete from Paperless by its file name.
func QueuePaperlessDelete(dir, name string) error {
	PaperlessMu.Lock()
	defer PaperlessMu.Unlock()
	queue := filepath.Join(dir, PaperlessQueue)
	names := paperlessDeletions(queue)
	if slices.Contains(names, name) {
		return nil
	}
	return writeDeletions(queue, append(names, name))
}

// unqueuePaperlessDelete takes a receipt off the list: deleted, or no longer marked private.
func UnqueuePaperlessDelete(queue, name string) {
	names := slices.DeleteFunc(paperlessDeletions(queue), func(n string) bool { return n == name })
	if err := writeDeletions(queue, names); err != nil {
		PaperlessLog.Printf("deletions: %v", err)
	}
}

// deleteByName moves the documents uploaded under a file name to Paperless's trash; how many.
func (p *paperless) deleteByName(name string) (int, error) {
	var found struct {
		Results []struct {
			ID int `json:"id"`
		} `json:"results"`
	}
	if err := p.call(http.MethodGet, "/api/documents/?fields=id&original_filename__iexact="+url.QueryEscape(name), "", nil, &found); err != nil {
		return 0, err
	}
	for _, d := range found.Results {
		if err := p.call(http.MethodDelete, fmt.Sprintf("/api/documents/%d/", d.ID), "", nil, nil); err != nil {
			return 0, err
		}
	}
	return len(found.Results), nil
}

// paperlessUnreachable is Paperless not answering: the NAS off, as a rule. The receipts wait.
var paperlessUnreachable = errors.New("Paperless not reachable")

// flushPaperless uploads the receipts waiting, oldest first, each taken out of the queue once
// Paperless has it. Paperless not answering stops it quietly: they wait for the next try.
func FlushPaperless(cfg *config.Config) {
	pc := cfg.Paperless
	if !pc.Enabled || cfg.Dir == "" {
		return
	}
	PaperlessMu.Lock()
	defer PaperlessMu.Unlock()
	queue := filepath.Join(cfg.Dir, PaperlessQueue)
	metas, _ := filepath.Glob(filepath.Join(queue, "*.json"))
	deletions := paperlessDeletions(queue)
	if len(metas) == 0 && len(deletions) == 0 {
		return
	}
	if pc.URL == "" || pc.Token == "" {
		PaperlessLog.Printf("%d receipt(s) waiting, but no Paperless address or API token set", len(metas))
		return
	}
	sort.Slice(metas, func(i, j int) bool { return modTime(metas[i]).Before(modTime(metas[j])) })
	p := &paperless{cfg: pc, client: paperlessClient(), ids: map[string]int{}}
	// Receipts marked private first: out of Paperless, into its trash.
	for _, name := range deletions {
		n, err := p.deleteByName(name)
		if errors.Is(err, paperlessUnreachable) {
			PaperlessLog.Printf("%s: %d deletion(s) wait for it", err, len(paperlessDeletions(queue)))
			return
		}
		if err != nil {
			PaperlessLog.Printf("deleting %s: %v", name, err)
			continue
		}
		PaperlessLog.Printf("%s: marked private, %d document(s) moved to Paperless's trash", name, n)
		UnqueuePaperlessDelete(queue, name)
	}
	if len(metas) == 0 {
		return
	}
	done := 0
	for _, meta := range metas {
		err := p.uploadWaiting(meta)
		if errors.Is(err, paperlessUnreachable) {
			if done > 0 {
				PaperlessLog.Printf("%d receipt(s) uploaded", done)
			}
			PaperlessLog.Printf("%s: %d receipt(s) wait for it", err, len(metas)-done)
			return
		}
		if err != nil {
			PaperlessLog.Printf("%s: %v", filepath.Base(meta), err)
			continue
		}
		done++
	}
	PaperlessLog.Printf("%d receipt(s) uploaded", done)
}

// modTime is when a file was last written; zero if it cannot be read.
func modTime(path string) time.Time {
	info, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}

// paperlessClient gives up soon on an address not there: the NAS off.
func paperlessClient() *http.Client {
	return &http.Client{
		Timeout:   2 * time.Minute,
		Transport: &http.Transport{DialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext},
	}
}

// paperless is one upload of the waiting receipts: the tags' and correspondents' ids, looked up
// once each.
type paperless struct {
	cfg    config.PaperlessConfig
	client *http.Client
	ids    map[string]int // "tags/Firma", "correspondents/Amazon"
}

// uploadWaiting uploads one receipt of the queue, and takes it out.
func (p *paperless) uploadWaiting(meta string) error {
	raw, err := os.ReadFile(meta)
	if err != nil {
		return err
	}
	var w PaperlessWaiting
	if err := json.Unmarshal(raw, &w); err != nil {
		return err
	}
	pdf := strings.TrimSuffix(meta, ".json") + ".pdf"
	data, err := os.ReadFile(pdf)
	if err != nil {
		os.Remove(meta)
		return err
	}
	if err := p.upload(w, data); err != nil {
		return err
	}
	os.Remove(meta)
	os.Remove(pdf)
	noteUploaded(filepath.Dir(meta), strings.TrimSuffix(filepath.Base(meta), ".json"))
	PaperlessLog.Printf("%s uploaded (%s)", w.Name, w.Source)
	return nil
}

// uploadedBefore tells whether Paperless took the file of this SHA-256 before.
func uploadedBefore(queue, id string) bool {
	raw, err := os.ReadFile(filepath.Join(queue, paperlessUploaded))
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == id {
			return true
		}
	}
	return false
}

// noteUploaded adds a file's SHA-256 to the record of those Paperless took.
func noteUploaded(queue, id string) {
	f, err := os.OpenFile(filepath.Join(queue, paperlessUploaded), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		PaperlessLog.Printf("WARNING: %v", err)
		return
	}
	defer f.Close()
	fmt.Fprintln(f, id)
}

// upload hands one receipt to Paperless; it takes it in in the background.
func (p *paperless) upload(w PaperlessWaiting, data []byte) error {
	title, created, tags := w.Title, w.Created, p.cfg.Tags
	if w.Invoice {
		tags = p.cfg.InvoiceTags
	}
	if title == "" {
		title = paperlessTitle(w.Name)
	}
	if created == "" {
		created = receiptDate(w.Name)
	}
	fields := map[string][]string{"title": {title}}
	if created != "" {
		fields["created"] = []string{created}
	}
	for _, tag := range tags {
		if tag = strings.TrimSpace(tag); tag == "" {
			continue
		}
		id, err := p.id("tags", tag)
		if err != nil {
			return err
		}
		fields["tags"] = append(fields["tags"], fmt.Sprint(id))
	}
	// Travel expenses are the company's own: no one sent them.
	if w.Source != "" && w.Source != ledger.JobSources["travel-expense"] {
		id, err := p.id("correspondents", w.Source)
		if err != nil {
			return err
		}
		fields["correspondent"] = []string{fmt.Sprint(id)}
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for name, values := range fields {
		for _, v := range values {
			form.WriteField(name, v)
		}
	}
	part, err := form.CreateFormFile("document", w.Name)
	if err != nil {
		return err
	}
	part.Write(data)
	form.Close()
	return p.call(http.MethodPost, "/api/documents/post_document/", form.FormDataContentType(), &body, nil)
}

// id is a tag's or correspondent's id by its name, made if Paperless has none of that name.
func (p *paperless) id(kind, name string) (int, error) {
	key := kind + "/" + strings.ToLower(name)
	if id, ok := p.ids[key]; ok {
		return id, nil
	}
	var found struct {
		Results []struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
		} `json:"results"`
	}
	if err := p.call(http.MethodGet, "/api/"+kind+"/?name__iexact="+url.QueryEscape(name), "", nil, &found); err != nil {
		return 0, err
	}
	for _, r := range found.Results {
		if strings.EqualFold(r.Name, name) {
			p.ids[key] = r.ID
			return r.ID, nil
		}
	}
	var made struct {
		ID int `json:"id"`
	}
	body, _ := json.Marshal(map[string]any{"name": name})
	if err := p.call(http.MethodPost, "/api/"+kind+"/", "application/json", bytes.NewReader(body), &made); err != nil {
		return 0, fmt.Errorf("making %s %q: %w", strings.TrimSuffix(kind, "s"), name, err)
	}
	PaperlessLog.Printf("%s %q made in Paperless", strings.TrimSuffix(kind, "s"), name)
	p.ids[key] = made.ID
	return made.ID, nil
}

// call asks Paperless's API, the answer read into out if given.
func (p *paperless) call(method, path, contentType string, body io.Reader, out any) error {
	req, err := http.NewRequest(method, strings.TrimRight(p.cfg.URL, "/")+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Token "+p.cfg.Token)
	req.Header.Set("Accept", "application/json")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		var netErr net.Error
		if errors.As(err, &netErr) || errors.Is(err, net.ErrClosed) || strings.Contains(err.Error(), "connection refused") || strings.Contains(err.Error(), "no route to host") {
			return paperlessUnreachable
		}
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	switch {
	case resp.StatusCode == http.StatusBadGateway || resp.StatusCode == http.StatusServiceUnavailable || resp.StatusCode == http.StatusGatewayTimeout:
		// Starting up still, or a proxy before a NAS asleep.
		return paperlessUnreachable
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return fmt.Errorf("%s: the API token is not accepted", resp.Status)
	case resp.StatusCode >= 300:
		return fmt.Errorf("%s %s: %s: %s", method, path, resp.Status, strings.TrimSpace(string(raw)))
	}
	if out != nil {
		return json.Unmarshal(raw, out)
	}
	return nil
}

// receiptName is a receipt's name as made here: 11_2026_Rechnung_Amazon_17112026.pdf.
var receiptName = regexp.MustCompile(`^\d{2}_\d{4}_(.+?)(?:_(\d{2})(\d{2})(\d{4}))?(?:_\d+)?\.pdf$`)

// paperlessTitle is a receipt's title in Paperless: "Rechnung Amazon 17.11.2026", or its name
// without .pdf where not made here.
func paperlessTitle(name string) string {
	m := receiptName.FindStringSubmatch(name)
	if m == nil {
		return strings.TrimSuffix(name, filepath.Ext(name))
	}
	title := strings.ReplaceAll(m[1], "_", " ")
	if m[2] != "" {
		title += " " + m[2] + "." + m[3] + "." + m[4]
	}
	return title
}

// receiptDate is the day a receipt's name ends in, 2026-11-17, if it does and it is one.
func receiptDate(name string) string {
	digits := ""
	if m := receiptName.FindStringSubmatch(name); m != nil && m[2] != "" {
		digits = m[2] + m[3] + m[4]
	} else if _, nr, ok := naming.ReceiptParts(name); ok && len(nr) == 8 {
		// Named by a template of one's own: its number a day, as Amazon's and the mail rules' are.
		digits = nr
	}
	if digits == "" {
		return ""
	}
	day, err := time.Parse("02012006", digits)
	if err != nil {
		return ""
	}
	return day.Format("2006-01-02")
}
