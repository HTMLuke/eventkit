package pdfinvoice

import (
	"bytes"
	"testing"

	"eventkit/internal/domain"
)

func TestGenerateReturnsPDFWithTagSections(t *testing.T) {
	content, err := Generate(domain.Document{
		Number: "INV-2026-000001", Kind: "invoice", CustomerName: "Müller Events",
		Currency: "EUR", NetCents: 10000, TaxCents: 1900, GrossCents: 11900,
		Lines: []domain.DocumentLine{
			{Description: "Moving head", Tag: "Lighting", Quantity: 2, UnitCents: 5000, NetCents: 10000},
			{Description: "Mischpult 1 · 1 unit × 1 day", Tag: "Sound", Quantity: 1, UnitCents: 0},
		},
	}, Seller{Name: "Event Company", CountryCode: "DE"})
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if !bytes.HasPrefix(content, []byte("%PDF-")) {
		t.Fatalf("generated output does not have a PDF signature")
	}
	for _, section := range []string{"Lighting", "Sound"} {
		if !bytes.Contains(content, []byte(section)) {
			t.Errorf("generated PDF is missing the %q tag section", section)
		}
	}
	for _, expected := range []string{"RECHNUNG", "BESCHREIBUNG", "MENGE", "TAGE", "Mischpult 1"} {
		if !bytes.Contains(content, []byte(expected)) {
			t.Errorf("default German PDF missing %q", expected)
		}
	}
	if !bytes.Contains(content, []byte{0xfc}) {
		t.Errorf("generated PDF is missing Windows-1252 character 0xfc (ü)")
	}
	for _, mojibake := range []string{"Â·", "Ã—", "MÃ¼ller"} {
		if bytes.Contains(content, []byte(mojibake)) {
			t.Errorf("generated PDF contains mojibake %q", mojibake)
		}
	}
}

func TestGenerateSupportsEnglishAndWorkspaceSettings(t *testing.T) {
	content, err := Generate(domain.Document{
		Number: "INV-2026-000002", Kind: "invoice", CustomerName: "Acme Events",
		Currency: "EUR", NetCents: 10000, TaxCents: 0, GrossCents: 10000,
		Lines: []domain.DocumentLine{
			{Description: "Sound package", Quantity: 1, UnitCents: 10000, NetCents: 10000},
		},
	}, Seller{
		Name:               "Eventkit GmbH",
		CountryCode:        "DE",
		VATID:              "DE123456789",
		Email:              "billing@eventkit.example",
		Phone:              "+49 711 000000",
		IBAN:               "DE89 3704 0044 0532 0130 00",
		BIC:                "COBADEFFXXX",
		TaxExemptionReason: "Reverse charge",
		Language:           "en",
	})
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	for _, expected := range []string{
		"INVOICE", "VAT ID: DE123456789", "billing@eventkit.example",
		"Payment details", "DE89 3704 0044 0532 0130 00", "COBADEFFXXX", "Reverse charge",
	} {
		if !bytes.Contains(content, []byte(expected)) {
			t.Errorf("generated English PDF missing %q", expected)
		}
	}
}
