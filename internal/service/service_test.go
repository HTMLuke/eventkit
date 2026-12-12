package service

import (
	"context"
	"errors"
	"math"
	"testing"

	"eventkit/internal/domain"
	"eventkit/internal/repository"
)

type validationStore struct {
	repository.Store
}

func TestCreateMaterialRejectsInvalidStock(t *testing.T) {
	app := NewMaterialService(validationStore{})
	_, err := app.CreateMaterial(context.Background(), domain.Material{SKU: "X", Name: "Light", TotalQuantity: -1})
	if !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected invalid input error, got %v", err)
	}
}

func TestCreateTagRejectsBlankName(t *testing.T) {
	app := NewTagService(validationStore{})
	_, err := app.CreateTag(context.Background(), "  ")
	if !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected invalid input error, got %v", err)
	}
}

func TestCreateEventRejectsEndBeforeStart(t *testing.T) {
	app := NewEventService(validationStore{})
	_, err := app.CreateEvent(context.Background(), domain.Event{
		Name: "Show", CustomerName: "Client", Location: "Venue",
		StartsOn: "2026-12-13", EndsOn: "2026-12-12",
	})
	if !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected invalid input error, got %v", err)
	}
}

func TestCreateDocumentRejectsUnsupportedKind(t *testing.T) {
	app := NewDocumentService(validationStore{})
	_, err := app.CreateDocument(context.Background(), domain.DocumentInput{
		Kind: "receipt", CustomerName: "Client", CountryCode: "DE", Currency: "EUR",
		Lines: []domain.DocumentLineInput{{Description: "Rental", Quantity: 1}},
	})
	if !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected invalid input error, got %v", err)
	}
}

func TestCreateDocumentRejectsAmountOverflow(t *testing.T) {
	app := NewDocumentService(validationStore{})
	_, err := app.CreateDocument(context.Background(), domain.DocumentInput{
		Kind: "invoice", CustomerName: "Client", CountryCode: "DE", Currency: "EUR",
		Lines: []domain.DocumentLineInput{{Description: "Rental", Quantity: 2, UnitCents: math.MaxInt64, TaxRateBPS: 1900}},
	})
	if !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected invalid input error, got %v", err)
	}
}
