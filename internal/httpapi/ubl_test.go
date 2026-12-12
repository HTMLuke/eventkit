package httpapi

import (
	"encoding/xml"
	"strings"
	"testing"

	"eventkit/internal/domain"
)

func TestBuildUBLInvoiceIncludesTotalsAndEscapesText(t *testing.T) {
	doc := domain.Document{
		Number: "INV-2026-000001", Kind: "invoice", IssueDate: "2026-12-12",
		Currency: "EUR", CustomerName: "A & B <Events>", NetCents: 10000,
		TaxCents: 1900, GrossCents: 11900,
		Lines: []domain.DocumentLine{{
			Description: "Light <bar>", Quantity: 2, UnitCents: 5000,
			TaxRateBPS: 1900, NetCents: 10000, TaxCents: 1900,
		}},
	}
	output := buildUBL(doc, SellerConfig{Name: "Eventkit", CountryCode: "DE"})
	var parsed any
	if err := xml.Unmarshal([]byte(output), &parsed); err != nil {
		t.Fatalf("generated XML is not well-formed: %v", err)
	}
	for _, expected := range []string{
		"<Invoice ", "INV-2026-000001", "A &amp; B &lt;Events&gt;", "Light &lt;bar&gt;",
		`currencyID="EUR">119.00`, "<cbc:InvoiceTypeCode>380</cbc:InvoiceTypeCode>",
	} {
		if !strings.Contains(output, expected) {
			t.Errorf("UBL output missing %q", expected)
		}
	}
}

func TestBuildUBLQuoteUsesQuotationRoot(t *testing.T) {
	doc := domain.Document{Number: "QUO-2026-000001", Kind: "quote", Currency: "EUR"}
	output := buildUBL(doc, SellerConfig{})
	if !strings.Contains(output, "<Quotation ") || strings.Contains(output, "<Invoice ") {
		t.Fatalf("quote exported with wrong UBL document root: %s", output)
	}
	if err := xml.Unmarshal([]byte(output), new(any)); err != nil {
		t.Fatalf("generated quotation XML is not well-formed: %v", err)
	}
}
