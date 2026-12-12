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
	for _, character := range []byte{0xb7, 0xd7, 0xfc} {
		if !bytes.Contains(content, []byte{character}) {
			t.Errorf("generated PDF is missing Windows-1252 character 0x%02x", character)
		}
	}
	for _, mojibake := range []string{"Â·", "Ã—", "MÃ¼ller"} {
		if bytes.Contains(content, []byte(mojibake)) {
			t.Errorf("generated PDF contains mojibake %q", mojibake)
		}
	}
}
