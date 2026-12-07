package ledger

import (
	"feed-my-accounting/internal/naming"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/email"
)

// A receipt downloaded and booked by hand — an Amazon invoice fetched while there was time — is
// filed in the storage as the others are. Before a run sends one, it looks there too: the same
// file is booked already. By name as well where the name says which invoice it is and the file
// differs each time it is made: Apple's, made from the mail, with the order's number; Vodafone's,
// a month's per contract; the travel expenses', a month's per kind, made anew each run. Not Amazon's: the orders of a day are numbered as found, _2, _3.

// filedByName are the sources whose receipts' names tell them apart.
var filedByName = map[string]bool{"Apple": true, "Vodafone": true, "Reisekosten": true}

// filedLedger is the ledger, and beyond it the storage's receipts of the months asked about,
// fetched once per run.
type FiledLedger struct {
	*Ledger
	Archive config.ArchiveConfig
	months  map[string][]email.Attachment
}

// Sent says whether a receipt went to the books: in the ledger, or filed by hand in the storage —
// then noted in the ledger, too. A storage that cannot be read is passed by, warned of: the
// ledger still keeps what went from going twice.
func (f *FiledLedger) Sent(source string, a email.Attachment) (string, bool, error) {
	if how, sent, err := f.Ledger.Sent(source, a); sent || err != nil {
		return how, sent, err
	}
	if f.again(source, a) {
		return "", false, nil
	}
	month := time.Now()
	if mm, yyyy, ok := naming.Month(filepath.Base(a.Filename)); ok {
		month, _ = time.ParseInLocation("2006-01", yyyy+"-"+mm, time.Local)
	}
	key := month.Format("2006-01")
	if f.months == nil {
		f.months = map[string][]email.Attachment{}
	}
	files, ok := f.months[key]
	if !ok {
		var err error
		files, err = MonthReceipts(f.Archive, month)
		NoteStorage(filepath.Dir(f.Ledger.path), err)
		if err != nil {
			// Not to be read — a login run out, as a rule: the ledger alone says what went, and
			// what is filed by hand only is not seen. Said once a month a run, and on with it.
			ArchiveLog.Printf("WARNING: the storage not to be read, receipts filed by hand there not looked for: %v", err)
			files = nil
		}
		f.months[key] = files
	}
	hash := HashOf(a.Data)
	for _, filed := range files {
		if HashOf(filed.Data) == hash || filedByName[source] && sameName(filed.Filename, a.Filename) {
			if err := f.RecordFiled(source, a, filed.Filename); err != nil {
				ArchiveLog.Printf("WARNING: ledger: %v", err)
			}
			return "filed by hand as " + filed.Filename, true, nil
		}
	}
	return "", false, nil
}

// Done is the ledger's, with the storage looked in too: a receipt filed by hand is done with.
func (f *FiledLedger) Done(source string, a email.Attachment) (string, bool) {
	how, sent, err := f.Sent(source, a)
	if err != nil {
		// The storage not to be read: done, so that nothing goes twice on its own.
		return "not to be checked (" + err.Error() + ")", true
	}
	if !sent || f.again(source, a) {
		return "", false
	}
	return how, true
}

var copyMark = regexp.MustCompile(`(?:\s\(\d+\)|-(\d+))(\.[A-Za-z]+)$`)

// sameName says whether a name in the storage is the receipt's: the same, or as the Finder or a
// hand made it a second time — " (1)", "-2" for "_2".
func sameName(filed, name string) bool {
	norm := func(s string) string {
		return strings.ToLower(copyMark.ReplaceAllStringFunc(s, func(m string) string {
			p := copyMark.FindStringSubmatch(m)
			if p[1] != "" {
				return "_" + p[1] + p[2]
			}
			return p[2]
		}))
	}
	return norm(filed) == norm(name)
}
