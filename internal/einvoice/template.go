package einvoice

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

// Template is what an invoice sent before says that the next takes over: who sells and who
// buys, the references, the position but its quantity, the tax, the bank and the days to pay.
type Template struct {
	Number      string `json:"number"`
	Seller      Party  `json:"seller"`
	Buyer       Party  `json:"buyer"`
	BuyerRef    string `json:"buyerRef"`
	OrderRef    string `json:"orderRef"`
	ArticleNo   string `json:"articleNo"`
	ItemName    string `json:"itemName"`
	Description string `json:"description"`
	Unit        string `json:"unit"`
	Price       int64  `json:"price"` // cents per unit
	VATPercent  int64  `json:"vatPercent"`
	Bank        Bank   `json:"bank"`
	PaymentDays int    `json:"paymentDays"`
}

// XMLFromPDF is the XRechnung inside a hybrid PDF — ZUGFeRD or Factur-X, as sevDesk's.
func XMLFromPDF(pdf []byte) ([]byte, error) {
	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	atts, err := api.ExtractAttachmentsRaw(context.Background(), bytes.NewReader(pdf), "", nil, conf)
	if err != nil {
		return nil, err
	}
	// By its name as the standards give it — xrechnung.xml, factur-x.xml, zugferd-invoice.xml —
	// else the one XML file there is.
	var xmls []model.Attachment
	for _, a := range atts {
		name := strings.ToLower(a.FileName)
		if !strings.HasSuffix(name, ".xml") {
			continue
		}
		if strings.Contains(name, "rechnung") || strings.Contains(name, "factur") || strings.Contains(name, "zugferd") {
			return io.ReadAll(a)
		}
		xmls = append(xmls, a)
	}
	if len(xmls) == 1 {
		return io.ReadAll(xmls[0])
	}
	return nil, errors.New("keine XRechnung im PDF")
}

// node is an XML element as read, by its local name: the namespaces left aside.
type node struct {
	XMLName  xml.Name
	Attrs    []xml.Attr `xml:",any,attr"`
	Text     string     `xml:",chardata"`
	Children []node     `xml:",any"`
}

// at is the first element down the path of local names; nil if there is none.
func (n *node) at(path ...string) *node {
	cur := n
	for _, p := range path {
		var next *node
		for i := range cur.Children {
			if cur.Children[i].XMLName.Local == p {
				next = &cur.Children[i]
				break
			}
		}
		if next == nil {
			return nil
		}
		cur = next
	}
	return cur
}

func (n *node) all(name string) []*node {
	var out []*node
	for i := range n.Children {
		if n.Children[i].XMLName.Local == name {
			out = append(out, &n.Children[i])
		}
	}
	return out
}

func (n *node) str(path ...string) string {
	if e := n.at(path...); e != nil {
		return strings.TrimSpace(e.Text)
	}
	return ""
}

func (n *node) attr(name string) string {
	for _, a := range n.Attrs {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// ReadTemplate reads an XRechnung in CII syntax — sevDesk's — for what the next invoice takes over.
func ReadTemplate(data []byte) (Template, error) {
	var root node
	if err := xml.Unmarshal(data, &root); err != nil {
		return Template{}, err
	}
	if root.XMLName.Local != "CrossIndustryInvoice" {
		return Template{}, errors.New("keine XRechnung in CII-Syntax")
	}
	t := Template{Number: root.str("ExchangedDocument", "ID")}
	tx := root.at("SupplyChainTradeTransaction")
	if tx == nil {
		return t, errors.New("XRechnung ohne Inhalt")
	}
	agree := tx.at("ApplicableHeaderTradeAgreement")
	if agree != nil {
		t.BuyerRef = agree.str("BuyerReference")
		t.OrderRef = agree.str("BuyerOrderReferencedDocument", "IssuerAssignedID")
		if s := agree.at("SellerTradeParty"); s != nil {
			t.Seller = readParty(s)
			desc := s.str("Description")
			for _, line := range strings.Split(desc, "\n") {
				k, v, ok := strings.Cut(line, ":")
				if !ok {
					continue
				}
				v = strings.TrimSpace(v)
				switch strings.TrimSpace(k) {
				case "Geschäftsführer", "Geschäftsführung":
					t.Seller.Managers = v
				case "Amtsgericht":
					t.Seller.Register = joinNonEmpty(", ", "Amtsgericht "+v, t.Seller.Register)
				case "Handelsregister":
					t.Seller.Register = joinNonEmpty(", ", t.Seller.Register, v)
				}
			}
		}
		if b := agree.at("BuyerTradeParty"); b != nil {
			t.Buyer = readParty(b)
			if t.Buyer.Contact == t.Buyer.Name {
				t.Buyer.Contact = ""
			}
		}
	}
	if items := tx.all("IncludedSupplyChainTradeLineItem"); len(items) > 0 {
		it := items[0]
		t.ArticleNo = it.str("SpecifiedTradeProduct", "SellerAssignedID")
		t.ItemName = it.str("SpecifiedTradeProduct", "Name")
		t.Description = it.str("SpecifiedTradeProduct", "Description")
		if q := it.at("SpecifiedLineTradeDelivery", "BilledQuantity"); q != nil {
			t.Unit = q.attr("unitCode")
		}
		t.Price = cents(it.str("SpecifiedLineTradeAgreement", "NetPriceProductTradePrice", "ChargeAmount"))
		if basis := amount(it.str("SpecifiedLineTradeAgreement", "NetPriceProductTradePrice", "BasisQuantity")); basis > 0 && basis != 1 {
			t.Price = int64(math.Round(float64(t.Price) / basis))
		}
		t.VATPercent = int64(math.Round(amount(it.str("SpecifiedLineTradeSettlement", "ApplicableTradeTax", "RateApplicablePercent"))))
	}
	if set := tx.at("ApplicableHeaderTradeSettlement"); set != nil {
		t.Bank.IBAN = set.str("SpecifiedTradeSettlementPaymentMeans", "PayeePartyCreditorFinancialAccount", "IBANID")
		t.Bank.BIC = set.str("SpecifiedTradeSettlementPaymentMeans", "PayeeSpecifiedCreditorFinancialInstitution", "BICID")
		issued := day(root.str("ExchangedDocument", "IssueDateTime", "DateTimeString"))
		due := day(set.str("SpecifiedTradePaymentTerms", "DueDateDateTime", "DateTimeString"))
		if !issued.IsZero() && !due.IsZero() {
			t.PaymentDays = int(due.Sub(issued).Hours() / 24)
		}
	}
	return t, nil
}

func readParty(n *node) Party {
	p := Party{
		Name:    n.str("Name"),
		Contact: n.str("DefinedTradeContact", "PersonName"),
		Phone:   n.str("DefinedTradeContact", "TelephoneUniversalCommunication", "CompleteNumber"),
		Email:   n.str("DefinedTradeContact", "EmailURIUniversalCommunication", "URIID"),
		Street:  n.str("PostalTradeAddress", "LineOne"),
		Zip:     n.str("PostalTradeAddress", "PostcodeCode"),
		City:    n.str("PostalTradeAddress", "CityName"),
		Country: n.str("PostalTradeAddress", "CountryID"),
	}
	if p.Email == "" {
		p.Email = n.str("URIUniversalCommunication", "URIID")
	}
	for _, reg := range n.all("SpecifiedTaxRegistration") {
		if id := reg.at("ID"); id != nil {
			switch id.attr("schemeID") {
			case "VA":
				p.VATID = strings.TrimSpace(id.Text)
			case "FC":
				p.TaxNo = strings.TrimSpace(id.Text)
			}
		}
	}
	return p
}

func joinNonEmpty(sep string, parts ...string) string {
	var out []string
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			out = append(out, strings.TrimSpace(p))
		}
	}
	return strings.Join(out, sep)
}

func amount(s string) float64 {
	f, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return f
}

func cents(s string) int64 { return int64(math.Round(amount(s) * 100)) }

func day(s string) time.Time {
	t, _ := time.ParseInLocation("20060102", strings.TrimSpace(s), time.Local)
	return t
}
