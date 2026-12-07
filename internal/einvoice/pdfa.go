package einvoice

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// The invoice as a hybrid: a PDF/A-3 people read, with the XRechnung inside for the machines —
// ZUGFeRD / Factur-X, profile XRECHNUNG, as sevDesk's were. What PDF/A-3 asks beyond the page:
// the fonts embedded (Render does that), an output intent with its colour profile, XMP metadata
// saying PDF/A-3 and Factur-X and matching the document info, and the XML as an associated file.

// Producer is what the PDF says made it.
const Producer = "feed-my-accounting"

// srgb is the colour profile the output intent names: colord's sRGB, CC0.
//
//go:embed sRGB.icc
var srgb []byte

// PDF is the invoice as a hybrid PDF/A-3 with its XRechnung inside — or, a draft, without one:
// a draft is no invoice, its PDF only shows how it will look.
func PDF(inv Invoice, logo *Logo, at time.Time) ([]byte, error) {
	page, err := Render(inv, logo, at)
	if err != nil {
		return nil, err
	}
	if inv.Number == "" {
		return page, nil
	}
	return Hybrid(page, CII(inv), inv.Title, inv.Seller.Name, at)
}

// PDFWith is the invoice as PDF with more pages behind it — its work log — in one hybrid
// PDF/A-3, the XRechnung inside, as sevDesk's invoices came: what the customer gets. The pages
// behind must have their fonts embedded, as PDF/A asks.
func PDFWith(inv Invoice, logo *Logo, at time.Time, behind []byte) ([]byte, error) {
	page, err := Render(inv, logo, at)
	if err != nil {
		return nil, err
	}
	if len(behind) > 0 {
		var out bytes.Buffer
		conf := model.NewDefaultConfiguration()
		conf.ValidationMode = model.ValidationRelaxed
		if err := api.MergeRaw(context.Background(), []io.ReadSeeker{bytes.NewReader(page), bytes.NewReader(behind)}, &out, false, conf); err != nil {
			return nil, fmt.Errorf("PDF: the work log behind: %w", err)
		}
		page = out.Bytes()
	}
	if inv.Number == "" {
		return page, nil
	}
	return Hybrid(page, CII(inv), inv.Title, inv.Seller.Name, at)
}

// Hybrid makes a PDF rendered here a PDF/A-3 with the XRechnung inside.
func Hybrid(pdf, xml []byte, title, author string, at time.Time) ([]byte, error) {
	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	conf.PreserveInfoDict = true
	ctx, err := api.ReadContext(context.Background(), bytes.NewReader(pdf), conf)
	if err != nil {
		return nil, fmt.Errorf("PDF/A: read: %w", err)
	}
	xt := ctx.XRefTable
	root, err := xt.Catalog()
	if err != nil {
		return nil, err
	}

	// The document info, its dates with the zone — as the XMP says them.
	if xt.Info != nil {
		if d, err := xt.DereferenceDict(*xt.Info); err == nil && d != nil {
			d.Update("CreationDate", types.StringLiteral(pdfDate(at)))
			d.Update("ModDate", types.StringLiteral(pdfDate(at)))
		}
	}

	// The XRechnung: embedded, text/xml, associated with the document as its alternative.
	sd, err := xt.NewStreamDictForBuf(xml)
	if err != nil {
		return nil, err
	}
	sd.InsertName("Subtype", "text/xml")
	ef, err := embedded(xt, sd, len(xml), at)
	if err != nil {
		return nil, err
	}
	fs, err := xt.NewFileSpecDict(XMLName, XMLName, "Factur-X/XRechnung", *ef)
	if err != nil {
		return nil, err
	}
	fs.Delete("CI") // no collection: a plain attachment
	fs.InsertName("AFRelationship", "Alternative")
	fsRef, err := xt.IndRefForNewObject(fs)
	if err != nil {
		return nil, err
	}
	names := types.NewDict()
	names.Insert("EmbeddedFiles", types.Dict(map[string]types.Object{"Names": types.Array{types.StringLiteral(XMLName), *fsRef}}))
	root.Update("Names", names)
	root.Update("AF", types.Array{*fsRef})

	// The output intent, sRGB.
	icc, err := xt.NewStreamDictForBuf(srgb)
	if err != nil {
		return nil, err
	}
	icc.InsertInt("N", 3)
	if err := icc.Encode(); err != nil {
		return nil, err
	}
	iccRef, err := xt.IndRefForNewObject(*icc)
	if err != nil {
		return nil, err
	}
	intent := types.NewDict()
	intent.InsertName("Type", "OutputIntent")
	intent.InsertName("S", "GTS_PDFA1")
	intent.InsertString("OutputConditionIdentifier", "sRGB IEC61966-2.1")
	intent.InsertString("Info", "sRGB IEC61966-2.1")
	intent.Insert("DestOutputProfile", *iccRef)
	root.Update("OutputIntents", types.Array{intent})

	// The XMP: PDF/A-3, Factur-X, and what the document info says — uncompressed, as PDF/A wants.
	meta := types.StreamDict{Dict: types.NewDict(), Content: xmp(title, author, at)}
	meta.InsertName("Type", "Metadata")
	meta.InsertName("Subtype", "XML")
	if err := meta.Encode(); err != nil {
		return nil, err
	}
	metaRef, err := xt.IndRefForNewObject(meta)
	if err != nil {
		return nil, err
	}
	root.Update("Metadata", *metaRef)
	root.Update("MarkInfo", types.Dict(map[string]types.Object{"Marked": types.Boolean(true)}))

	var out bytes.Buffer
	if err := api.WriteContext(context.Background(), ctx, &out); err != nil {
		return nil, fmt.Errorf("PDF/A: write: %w", err)
	}
	return out.Bytes(), nil
}

// embedded is the embedded file's stream: its type, size and date, compressed.
func embedded(xt *model.XRefTable, sd *types.StreamDict, size int, at time.Time) (*types.IndirectRef, error) {
	sd.InsertName("Type", "EmbeddedFile")
	params := types.NewDict()
	params.InsertInt("Size", size)
	params.Insert("ModDate", types.StringLiteral(pdfDate(at)))
	sd.Insert("Params", params)
	if err := sd.Encode(); err != nil {
		return nil, err
	}
	return xt.IndRefForNewObject(*sd)
}

// pdfDate is a time as PDF writes it, with its zone: D:20261231120000+01'00'.
func pdfDate(t time.Time) string {
	_, off := t.Zone()
	sign := '+'
	if off < 0 {
		sign, off = '-', -off
	}
	return fmt.Sprintf("D:%s%c%02d'%02d'", t.Format("20060102150405"), sign, off/3600, off%3600/60)
}

// xmpDate is the same time as XMP writes it: 2026-12-31T12:00:00+01:00.
func xmpDate(t time.Time) string { return t.Format("2006-01-02T15:04:05-07:00") }

func xmp(title, author string, at time.Time) []byte {
	esc := func(s string) string {
		r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
		return r.Replace(s)
	}
	return []byte(`<?xpacket begin="` + "\ufeff" + `" id="W5M0MpCehiHzreSzNTczkc9d"?>
<x:xmpmeta xmlns:x="adobe:ns:meta/">
 <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
  <rdf:Description rdf:about="" xmlns:pdfaid="http://www.aiim.org/pdfa/ns/id/">
   <pdfaid:part>3</pdfaid:part>
   <pdfaid:conformance>B</pdfaid:conformance>
  </rdf:Description>
  <rdf:Description rdf:about="" xmlns:dc="http://purl.org/dc/elements/1.1/">
   <dc:format>application/pdf</dc:format>
   <dc:title><rdf:Alt><rdf:li xml:lang="x-default">` + esc(title) + `</rdf:li></rdf:Alt></dc:title>
   <dc:creator><rdf:Seq><rdf:li>` + esc(author) + `</rdf:li></rdf:Seq></dc:creator>
  </rdf:Description>
  <rdf:Description rdf:about="" xmlns:xmp="http://ns.adobe.com/xap/1.0/">
   <xmp:CreatorTool>feed-my-accounting</xmp:CreatorTool>
   <xmp:CreateDate>` + xmpDate(at) + `</xmp:CreateDate>
   <xmp:ModifyDate>` + xmpDate(at) + `</xmp:ModifyDate>
  </rdf:Description>
  <rdf:Description rdf:about="" xmlns:pdf="http://ns.adobe.com/pdf/1.3/">
   <pdf:Producer>` + Producer + `</pdf:Producer>
  </rdf:Description>
  <rdf:Description rdf:about="" xmlns:fx="urn:factur-x:pdfa:CrossIndustryDocument:invoice:1p0#">
   <fx:DocumentType>INVOICE</fx:DocumentType>
   <fx:DocumentFileName>` + XMLName + `</fx:DocumentFileName>
   <fx:Version>3.0</fx:Version>
   <fx:ConformanceLevel>XRECHNUNG</fx:ConformanceLevel>
  </rdf:Description>
  <rdf:Description rdf:about="" xmlns:pdfaExtension="http://www.aiim.org/pdfa/ns/extension/" xmlns:pdfaSchema="http://www.aiim.org/pdfa/ns/schema#" xmlns:pdfaProperty="http://www.aiim.org/pdfa/ns/property#">
   <pdfaExtension:schemas>
    <rdf:Bag>
     <rdf:li rdf:parseType="Resource">
      <pdfaSchema:schema>Factur-X PDFA Extension Schema</pdfaSchema:schema>
      <pdfaSchema:namespaceURI>urn:factur-x:pdfa:CrossIndustryDocument:invoice:1p0#</pdfaSchema:namespaceURI>
      <pdfaSchema:prefix>fx</pdfaSchema:prefix>
      <pdfaSchema:property>
       <rdf:Seq>
        <rdf:li rdf:parseType="Resource"><pdfaProperty:name>DocumentFileName</pdfaProperty:name><pdfaProperty:valueType>Text</pdfaProperty:valueType><pdfaProperty:category>external</pdfaProperty:category><pdfaProperty:description>The name of the embedded XML document</pdfaProperty:description></rdf:li>
        <rdf:li rdf:parseType="Resource"><pdfaProperty:name>DocumentType</pdfaProperty:name><pdfaProperty:valueType>Text</pdfaProperty:valueType><pdfaProperty:category>external</pdfaProperty:category><pdfaProperty:description>The type of the hybrid document in capital letters, e.g. INVOICE or ORDER</pdfaProperty:description></rdf:li>
        <rdf:li rdf:parseType="Resource"><pdfaProperty:name>Version</pdfaProperty:name><pdfaProperty:valueType>Text</pdfaProperty:valueType><pdfaProperty:category>external</pdfaProperty:category><pdfaProperty:description>The actual version of the standard applying to the embedded XML document</pdfaProperty:description></rdf:li>
        <rdf:li rdf:parseType="Resource"><pdfaProperty:name>ConformanceLevel</pdfaProperty:name><pdfaProperty:valueType>Text</pdfaProperty:valueType><pdfaProperty:category>external</pdfaProperty:category><pdfaProperty:description>The conformance level of the embedded XML document</pdfaProperty:description></rdf:li>
       </rdf:Seq>
      </pdfaSchema:property>
     </rdf:li>
    </rdf:Bag>
   </pdfaExtension:schemas>
  </rdf:Description>
 </rdf:RDF>
</x:xmpmeta>
<?xpacket end="w"?>`)
}
