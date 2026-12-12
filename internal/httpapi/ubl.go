package httpapi

import (
	"encoding/xml"
	"fmt"
	"sort"
	"strings"

	"eventkit/internal/domain"
)

func buildUBL(doc domain.Document, company SellerConfig) string {
	var b strings.Builder
	root := "Invoice"
	lineType := "InvoiceLine"
	quantityTag := "InvoicedQuantity"
	if doc.Kind == "quote" {
		root, lineType, quantityTag = "Quotation", "QuotationLine", "Quantity"
	}
	fmt.Fprintf(&b, `<?xml version="1.0" encoding="UTF-8"?>`+"\n")
	fmt.Fprintf(&b, `<%s xmlns="urn:oasis:names:specification:ubl:schema:xsd:%s-2" xmlns:cac="urn:oasis:names:specification:ubl:schema:xsd:CommonAggregateComponents-2" xmlns:cbc="urn:oasis:names:specification:ubl:schema:xsd:CommonBasicComponents-2">`, root, root)
	tag(&b, "cbc:CustomizationID", "urn:cen.eu:en16931:2017")
	tag(&b, "cbc:ID", doc.Number)
	tag(&b, "cbc:IssueDate", doc.IssueDate)
	if doc.Kind == "invoice" {
		if doc.DueDate != "" {
			tag(&b, "cbc:DueDate", doc.DueDate)
		}
		tag(&b, "cbc:InvoiceTypeCode", "380")
	} else {
		tag(&b, "cbc:DocumentCurrencyCode", doc.Currency)
	}
	if doc.Kind == "invoice" {
		tag(&b, "cbc:DocumentCurrencyCode", doc.Currency)
	}
	writeParty(&b, "cac:AccountingSupplierParty", company.Name, company.Street, company.PostalCode, company.City, company.CountryCode, company.VATID)
	writeParty(&b, "cac:AccountingCustomerParty", doc.CustomerName, doc.Street, doc.PostalCode, doc.City, doc.CountryCode, "")

	if doc.Kind == "invoice" {
		writeTaxTotal(&b, doc)
		writeLegalMonetaryTotal(&b, doc)
	}
	for i, line := range doc.Lines {
		fmt.Fprintf(&b, "<cac:%s>", lineType)
		tag(&b, "cbc:ID", fmt.Sprint(i+1))
		fmt.Fprintf(&b, `<cbc:%s unitCode="C62">%d</cbc:%s>`, quantityTag, line.Quantity, quantityTag)
		amount(&b, "cbc:LineExtensionAmount", line.NetCents, doc.Currency)
		fmt.Fprintf(&b, "<cac:Item>")
		tag(&b, "cbc:Name", line.Description)
		fmt.Fprintf(&b, `<cac:ClassifiedTaxCategory>`)
		tag(&b, "cbc:ID", taxCategory(line.TaxRateBPS))
		fmt.Fprintf(&b, "<cbc:Percent>%s</cbc:Percent>", percent(line.TaxRateBPS))
		fmt.Fprintf(&b, "<cac:TaxScheme>")
		tag(&b, "cbc:ID", "VAT")
		fmt.Fprintf(&b, "</cac:TaxScheme></cac:ClassifiedTaxCategory></cac:Item><cac:Price>")
		amount(&b, "cbc:PriceAmount", line.UnitCents, doc.Currency)
		fmt.Fprintf(&b, "</cac:Price></cac:%s>", lineType)
	}
	fmt.Fprintf(&b, "</%s>", root)
	return b.String()
}

func writeParty(b *strings.Builder, container, name, street, postalCode, city, countryCode, vatID string) {
	fmt.Fprintf(b, "<%s><cac:Party><cac:PartyName>", container)
	tag(b, "cbc:Name", name)
	fmt.Fprintf(b, "</cac:PartyName><cac:PostalAddress>")
	tag(b, "cbc:StreetName", street)
	tag(b, "cbc:CityName", city)
	tag(b, "cbc:PostalZone", postalCode)
	fmt.Fprintf(b, "<cac:Country>")
	tag(b, "cbc:IdentificationCode", countryCode)
	fmt.Fprintf(b, "</cac:Country></cac:PostalAddress>")
	if vatID != "" {
		fmt.Fprintf(b, "<cac:PartyTaxScheme>")
		tag(b, "cbc:CompanyID", vatID)
		fmt.Fprintf(b, "<cac:TaxScheme>")
		tag(b, "cbc:ID", "VAT")
		fmt.Fprintf(b, "</cac:TaxScheme></cac:PartyTaxScheme>")
	}
	fmt.Fprintf(b, "<cac:PartyLegalEntity>")
	tag(b, "cbc:RegistrationName", name)
	fmt.Fprintf(b, "</cac:PartyLegalEntity></cac:Party></%s>", container)
}

func writeTaxTotal(b *strings.Builder, doc domain.Document) {
	type taxGroup struct {
		net int64
		tax int64
	}
	groups := make(map[int]taxGroup)
	for _, line := range doc.Lines {
		group := groups[line.TaxRateBPS]
		group.net += line.NetCents
		group.tax += line.TaxCents
		groups[line.TaxRateBPS] = group
	}
	rates := make([]int, 0, len(groups))
	for rate := range groups {
		rates = append(rates, rate)
	}
	sort.Ints(rates)
	fmt.Fprintf(b, "<cac:TaxTotal>")
	amount(b, "cbc:TaxAmount", doc.TaxCents, doc.Currency)
	for _, rate := range rates {
		group := groups[rate]
		fmt.Fprintf(b, "<cac:TaxSubtotal>")
		amount(b, "cbc:TaxableAmount", group.net, doc.Currency)
		amount(b, "cbc:TaxAmount", group.tax, doc.Currency)
		fmt.Fprintf(b, "<cac:TaxCategory>")
		tag(b, "cbc:ID", taxCategory(rate))
		fmt.Fprintf(b, "<cbc:Percent>%s</cbc:Percent>", percent(rate))
		fmt.Fprintf(b, "<cac:TaxScheme>")
		tag(b, "cbc:ID", "VAT")
		fmt.Fprintf(b, "</cac:TaxScheme></cac:TaxCategory></cac:TaxSubtotal>")
	}
	fmt.Fprintf(b, "</cac:TaxTotal>")
}

func writeLegalMonetaryTotal(b *strings.Builder, doc domain.Document) {
	fmt.Fprintf(b, "<cac:LegalMonetaryTotal>")
	amount(b, "cbc:LineExtensionAmount", doc.NetCents, doc.Currency)
	amount(b, "cbc:TaxExclusiveAmount", doc.NetCents, doc.Currency)
	amount(b, "cbc:TaxInclusiveAmount", doc.GrossCents, doc.Currency)
	amount(b, "cbc:PayableAmount", doc.GrossCents, doc.Currency)
	fmt.Fprintf(b, "</cac:LegalMonetaryTotal>")
}

func amount(b *strings.Builder, name string, cents int64, currency string) {
	fmt.Fprintf(b, `<%s currencyID="%s">%d.%02d</%s>`, name, escape(currency), cents/100, cents%100, name)
}

func tag(b *strings.Builder, name, value string) {
	b.WriteString("<")
	b.WriteString(name)
	b.WriteString(">")
	_ = xml.EscapeText(b, []byte(value))
	b.WriteString("</")
	b.WriteString(name)
	b.WriteString(">")
}

func percent(bps int) string {
	return fmt.Sprintf("%d.%02d", bps/100, bps%100)
}

func taxCategory(bps int) string {
	if bps == 0 {
		return "Z"
	}
	return "S"
}

func escape(value string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(value))
	return b.String()
}
