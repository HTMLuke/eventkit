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

func TestBuildUBLInvoiceUsesWorkspaceSettings(t *testing.T) {
	doc := domain.Document{
		Number: "INV-2026-000002", Kind: "invoice", IssueDate: "2026-12-21",
		Currency: "EUR", CustomerName: "Acme Events", CustomerEmail: "ap@acme.example",
		NetCents: 10000, TaxCents: 0, GrossCents: 10000,
		Lines: []domain.DocumentLine{{
			Description: "Consulting", Quantity: 1, UnitCents: 10000,
			TaxRateBPS: 0, NetCents: 10000, TaxCents: 0,
		}},
	}
	output := buildUBL(doc, SellerConfig{
		Name:               "Eventkit GmbH",
		Street:             "Musterstraße 1",
		PostalCode:         "70173",
		City:               "Stuttgart",
		CountryCode:        "DE",
		VATID:              "DE123456789",
		Email:              "billing@eventkit.example",
		Phone:              "+49 711 000000",
		IBAN:               "DE89 3704 0044 0532 0130 00",
		BIC:                "COBADEFFXXX",
		EndpointID:         "billing@eventkit.example",
		EndpointScheme:     "EM",
		ZeroTaxCategory:    "E",
		TaxExemptionReason: "Reverse charge / exempt",
	})
	if err := xml.Unmarshal([]byte(output), new(any)); err != nil {
		t.Fatalf("generated XML is not well-formed: %v", err)
	}
	for _, expected := range []string{
		`<cbc:CustomizationID>urn:cen.eu:en16931:2017#compliant#urn:xeinkauf.de:kosit:xrechnung_3.0</cbc:CustomizationID>`,
		`<cbc:ProfileID>urn:fdc:peppol.eu:2017:poacc:billing:01:1.0</cbc:ProfileID>`,
		`<cbc:BuyerReference>INV-2026-000002</cbc:BuyerReference>`,
		`<cbc:EndpointID schemeID="EM">billing@eventkit.example</cbc:EndpointID>`,
		`<cbc:EndpointID schemeID="EM">ap@acme.example</cbc:EndpointID>`,
		`<cac:Contact><cbc:Name>Eventkit GmbH</cbc:Name>`,
		`<cbc:Telephone>+49 711 000000</cbc:Telephone>`,
		`<cbc:ElectronicMail>billing@eventkit.example</cbc:ElectronicMail>`,
		`<cac:Delivery><cbc:ActualDeliveryDate>2026-12-21</cbc:ActualDeliveryDate></cac:Delivery>`,
		`<cac:PaymentMeans><cbc:PaymentMeansCode>58</cbc:PaymentMeansCode>`,
		`<cbc:ID>DE89370400440532013000</cbc:ID>`,
		`<cbc:Name>Eventkit GmbH</cbc:Name>`,
		`<cbc:ID>COBADEFFXXX</cbc:ID>`,
		`<cbc:ID>E</cbc:ID>`,
		`<cbc:TaxExemptionReason>Reverse charge / exempt</cbc:TaxExemptionReason>`,
	} {
		if !strings.Contains(output, expected) {
			t.Errorf("UBL output missing %q", expected)
		}
	}
}
