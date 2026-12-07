package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadConfig_ValidFull(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	os.WriteFile(path, []byte(`
mail:
  smtpHost: smtp.example.com
  smtpPort: 587
  imapHost: imap.example.com
  imapPort: 993
  username: user@example.com
  password: secret
  from: user@example.com
  to: boss@example.com
  cc: cc@example.com

travel-expense:
  employee: Max Mustermann
  clients:
    - id: "1"
      name: Acme GmbH
      from: Stuttgart
      to: München
      reason: Projektarbeit
      distance: 42
      province: BW

apple-invoice:
  filter:
    count: 50
    subject: "Deine Rechnung von Apple"
    from: "apple.com"

vodafone-invoice:
  username: vodafone@example.com
  password: vodapass
`), 0644)

	cfg, err := LoadConfig("config.yaml", path)
	if err != nil {
		t.Fatalf("loadConfig() error = %v", err)
	}
	if cfg.Mail.SMTPHost != "smtp.example.com" {
		t.Errorf("Mail.SMTPHost = %q, want smtp.example.com", cfg.Mail.SMTPHost)
	}
	if cfg.Mail.SMTPPort != 587 {
		t.Errorf("Mail.SMTPPort = %d, want 587", cfg.Mail.SMTPPort)
	}
	if cfg.Mail.IMAPHost != "imap.example.com" {
		t.Errorf("Mail.IMAPHost = %q, want imap.example.com", cfg.Mail.IMAPHost)
	}
	if cfg.Mail.IMAPPort != 993 {
		t.Errorf("Mail.IMAPPort = %d, want 993", cfg.Mail.IMAPPort)
	}
	if cfg.Mail.From != "user@example.com" {
		t.Errorf("Mail.From = %q, want user@example.com", cfg.Mail.From)
	}
	if cfg.Mail.CC != "" { // the receipts' copy of before 2.0: a tick now, or nothing
		t.Errorf("Mail.CC = %q, want none", cfg.Mail.CC)
	}
	// The travel expenses' employee of before 1.10 is the first employee now, and the selected one.
	if cfg.Staff.Current != "Max Mustermann" || len(cfg.Staff.Names) != 1 || cfg.TravelExpense.Employee != "" {
		t.Errorf("Staff = %+v, TravelExpense.Employee = %q; want Max Mustermann moved over", cfg.Staff, cfg.TravelExpense.Employee)
	}
	if len(cfg.TravelExpense.Clients) != 1 {
		t.Fatalf("TravelExpense.Clients len = %d, want 1", len(cfg.TravelExpense.Clients))
	}
	if cfg.TravelExpense.Clients[0].Distance != 42 {
		t.Errorf("Client.Distance = %d, want 42", cfg.TravelExpense.Clients[0].Distance)
	}
	if cfg.AppleInvoice.Filter.Count != 50 {
		t.Errorf("AppleInvoice.Filter.Count = %d, want 50", cfg.AppleInvoice.Filter.Count)
	}
	if cfg.VodafoneInvoice.Username != "vodafone@example.com" {
		t.Errorf("VodafoneInvoice.Username = %q, want vodafone@example.com", cfg.VodafoneInvoice.Username)
	}
}

func TestLoadConfig_MissingFile(t *testing.T) {
	_, err := LoadConfig("config.yaml", "/nonexistent/config.yaml")
	if err == nil {
		t.Error("loadConfig() expected error for missing file")
	}
}

func TestLoadConfig_InvalidYAML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	os.WriteFile(path, []byte("{{invalid yaml"), 0644)
	_, err := LoadConfig("config.yaml", path)
	if err == nil {
		t.Error("loadConfig() expected error for invalid YAML")
	}
}

func TestLoadConfig_DefaultEmailFrom(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	os.WriteFile(path, []byte(`
mail:
  username: smtp@example.com
  to: recipient@example.com
`), 0644)
	cfg, err := LoadConfig("config.yaml", path)
	if err != nil {
		t.Fatalf("loadConfig() error = %v", err)
	}
	if cfg.Mail.From != "smtp@example.com" {
		t.Errorf("Mail.From default = %q, want smtp@example.com", cfg.Mail.From)
	}
}

func TestLoadConfig_DefaultAppleFilter(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	os.WriteFile(path, []byte(`mail:
  smtpHost: smtp.example.com
`), 0644)
	cfg, err := LoadConfig("config.yaml", path)
	if err != nil {
		t.Fatalf("loadConfig() error = %v", err)
	}
	if cfg.AppleInvoice.Filter.Subject != "Deine Rechnung von Apple" {
		t.Errorf("AppleInvoice.Filter.Subject default = %q", cfg.AppleInvoice.Filter.Subject)
	}
	if cfg.AppleInvoice.Filter.From != "apple.com" {
		t.Errorf("AppleInvoice.Filter.From default = %q", cfg.AppleInvoice.Filter.From)
	}
}

func TestLoadConfig_ExplicitPathTakesPrecedence(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "myconfig.yaml")
	os.WriteFile(path, []byte(`
mail:
  smtpHost: explicit.example.com
  smtpPort: 465
`), 0644)
	cfg, err := LoadConfig("config.yaml", path)
	if err != nil {
		t.Fatalf("loadConfig() error = %v", err)
	}
	if cfg.Mail.SMTPHost != "explicit.example.com" {
		t.Errorf("Mail.SMTPHost = %q, want explicit.example.com", cfg.Mail.SMTPHost)
	}
}

func TestLoadConfig_ChristmasWeekOffDefault(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	os.WriteFile(path, []byte(`
travel-expense:
  employee: Test
`), 0644)
	cfg, err := LoadConfig("config.yaml", path)
	if err != nil {
		t.Fatalf("loadConfig() error = %v", err)
	}
	if cfg.TravelExpense.ChristmasWeekOff != nil {
		t.Errorf("ChristmasWeekOff should be nil (omitted) by default, got %v", *cfg.TravelExpense.ChristmasWeekOff)
	}
}

func TestStaffCurrent(t *testing.T) {
	for _, c := range []struct {
		name  string
		staff StaffConfig
		old   string
		want  string
		names int
	}{
		{"selected stays", StaffConfig{Names: []string{"A", "B"}, Current: "B"}, "", "B", 2},
		{"removed one: the first", StaffConfig{Names: []string{"A", "B"}, Current: "C"}, "", "A", 2},
		{"none", StaffConfig{}, "", "", 0},
		{"old name added in front", StaffConfig{Names: []string{"B"}, Current: "B"}, "A", "B", 2},
		{"old name already there", StaffConfig{Names: []string{"A"}}, "A", "A", 1},
		{"empty rows and twins dropped", StaffConfig{Names: []string{"A", " ", "B ", "B"}, Current: "B"}, "", "B", 2},
	} {
		cfg := &Config{Staff: c.staff}
		cfg.TravelExpense.Employee = c.old
		normalizeStaff(cfg)
		if cfg.Staff.Current != c.want || len(cfg.Staff.Names) != c.names {
			t.Errorf("%s: %+v, want current %q and %d names", c.name, cfg.Staff, c.want, c.names)
		}
	}
}

func TestOldICloudBlockRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("icloud:\n  enabled: true\n  remote: icloud\n  folder: A/B\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := ReadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Archive.Enabled || cfg.Archive.Remote != "icloud" || cfg.Archive.Folder != "A/B" || cfg.ICloud != nil {
		t.Errorf("got %+v, old %+v", cfg.Archive, cfg.ICloud)
	}
}

func TestAnthropicBecomesAMailRule(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	os.WriteFile(path, []byte(`anthropic-invoice:
  filter:
    folders: [INBOX, Belege]
schedule:
  - job: anthropic-invoice
    cron: "0 7 L * *"
    enabled: true
`), 0o600)
	cfg, err := ReadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AnthropicInvoice != nil || len(cfg.MailReceipts.Rules) != 1 {
		t.Fatalf("want the module gone, one rule: %+v", cfg.MailReceipts)
	}
	r := cfg.MailReceipts.Rules[0]
	if r.Name != "Anthropic" || r.From != "mail.anthropic.com, stripe.com" || r.Subject != "Your receipt from Anthropic" || r.Attachment != "receipt" {
		t.Errorf("the rule: %+v", r)
	}
	if got := cfg.MailReceipts.Folders; len(got) != 2 || got[1] != "Belege" {
		t.Errorf("its folders kept: %v", got)
	}
	if len(cfg.Schedule) != 1 || cfg.Schedule[0].Job != "mail-receipts" || cfg.Schedule[0].Cron != "0 7 L * *" {
		t.Errorf("its schedule mail-receipts': %+v", cfg.Schedule)
	}
	// Read again after saving: as it is, nothing twice.
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	again, _ := ReadConfig(path)
	if len(again.MailReceipts.Rules) != 1 || len(again.Schedule) != 1 {
		t.Errorf("saved and read again: %+v %+v", again.MailReceipts.Rules, again.Schedule)
	}
}

// The sevDesk invoice's settings of before become the client's on Kunden: the client named as
// sevDesk's chosen, its empty fields filled; a client's own values kept.
func TestInvoiceClientTakesTheSevDeskSettings(t *testing.T) {
	var cfg Config
	cfg.HarvestInvoice.SevDesk.ClientName = "acme gmbh"
	cfg.HarvestInvoice.SevDesk.ProductName = "Beratung"
	cfg.HarvestInvoice.SevDesk.ProductNum = "0102"
	cfg.HarvestInvoice.SevDesk.ReferenceNum = "4500012345"
	cfg.TravelExpense.Clients = []Client{{ID: "2", Name: "Initech"}, {ID: "1", Name: "Acme GmbH", Item: "Projekt"}}
	invoiceClient(&cfg)
	c, ok := cfg.InvoiceClient()
	if !ok || c.ID != "1" || c.Item != "Projekt" || c.ArticleNo != "0102" || c.BuyerRef != "4500012345" {
		t.Fatalf("client: %+v %v", c, ok)
	}
	cfg.HarvestInvoice.ClientID = "2"
	invoiceClient(&cfg) // chosen already: left as it is
	if c, _ := cfg.InvoiceClient(); c.Name != "Initech" {
		t.Fatalf("chosen: %+v", c)
	}
}

// Before 2.0 the receipts went to mail.to with mail.cc: now the Autobox, and the tick for a copy
// to the company's e-mail; the invoice's copy on by default.
func TestReceiptsAddressesTakenOver(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	os.WriteFile(path, []byte(`
company:
  email: max@example.com
mail:
  to: autobox@sevdesk.email
  cc: max@example.com
`), 0o600)
	cfg, err := ReadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Accounting.Autobox != "autobox@sevdesk.email" || cfg.ReceiptsTo() != "autobox@sevdesk.email" || cfg.Mail.To != "" || cfg.Mail.CC != "" ||
		cfg.ReceiptsCopyTo() != "max@example.com" || cfg.InvoiceCopyTo() != "max@example.com" {
		t.Errorf("taken over: %+v, mail to %q cc %q", cfg.Accounting, cfg.Mail.To, cfg.Mail.CC)
	}
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "autobox: autobox@sevdesk.email") || strings.Contains(string(data), "to: autobox") || strings.Contains(string(data), "cc:") {
		t.Errorf("saved:\n%s", data)
	}
	no := false
	cfg.Accounting.ReceiptsCopy, cfg.Accounting.InvoiceCopy = false, &no
	if cfg.ReceiptsCopyTo() != "" || cfg.InvoiceCopyTo() != "" {
		t.Errorf("unticked: %q %q", cfg.ReceiptsCopyTo(), cfg.InvoiceCopyTo())
	}
}

// The copy kept without a company e-mail: its address becomes the company's.
func TestReceiptsCopyWithoutCompanyEmail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	os.WriteFile(path, []byte("mail:\n  to: autobox@sevdesk.email\n  cc: max@example.com\n"), 0o600)
	cfg, err := ReadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Company.Email != "max@example.com" || cfg.ReceiptsCopyTo() != "max@example.com" {
		t.Errorf("company %q, copy %q", cfg.Company.Email, cfg.ReceiptsCopyTo())
	}
}
