package service

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"eventkit/internal/domain"
	"eventkit/internal/repository"
)

type DocumentService interface {
	Documents(context.Context) ([]domain.Document, error)
	Document(context.Context, string) (domain.Document, error)
	CreateDocument(context.Context, domain.DocumentInput) (domain.Document, error)
	DeleteDocument(context.Context, string) error
}

type documentService struct {
	repository repository.DocumentRepository
}

func NewDocumentService(repository repository.DocumentRepository) DocumentService {
	return &documentService{repository: repository}
}

func (s *documentService) Documents(ctx context.Context) ([]domain.Document, error) {
	return s.repository.ListDocuments(ctx)
}

func (s *documentService) Document(ctx context.Context, id string) (domain.Document, error) {
	return s.repository.GetDocument(ctx, id)
}

func (s *documentService) DeleteDocument(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return domain.ErrInvalidInput
	}
	return s.repository.DeleteDocument(ctx, id)
}

func (s *documentService) CreateDocument(ctx context.Context, input domain.DocumentInput) (domain.Document, error) {
	input.Kind = strings.ToLower(strings.TrimSpace(input.Kind))
	input.EventID = strings.TrimSpace(input.EventID)
	input.CustomerName = strings.TrimSpace(input.CustomerName)
	input.Currency = strings.ToUpper(strings.TrimSpace(input.Currency))
	input.CountryCode = strings.ToUpper(strings.TrimSpace(input.CountryCode))
	if input.Kind != "quote" && input.Kind != "invoice" {
		return domain.Document{}, fmt.Errorf("%w: kind must be quote or invoice", domain.ErrInvalidInput)
	}
	if input.CustomerName == "" || len(input.CountryCode) != 2 || len(input.Currency) != 3 || len(input.Lines) == 0 {
		return domain.Document{}, domain.ErrInvalidInput
	}
	if input.DueDate != "" {
		if _, err := time.Parse("2006-01-02", input.DueDate); err != nil {
			return domain.Document{}, domain.ErrInvalidInput
		}
	}
	var netTotal, taxTotal int64
	for i, line := range input.Lines {
		input.Lines[i].Tag = strings.TrimSpace(line.Tag)
		if strings.TrimSpace(line.Description) == "" || line.Quantity <= 0 || line.UnitCents < 0 || line.TaxRateBPS < 0 || line.TaxRateBPS > 10000 {
			return domain.Document{}, domain.ErrInvalidInput
		}
		if line.UnitCents > 0 && int64(line.Quantity) > math.MaxInt64/line.UnitCents {
			return domain.Document{}, domain.ErrInvalidInput
		}
		net := int64(line.Quantity) * line.UnitCents
		tax := domain.CalculateTaxCents(net, line.TaxRateBPS)
		if net > math.MaxInt64-netTotal || tax > math.MaxInt64-taxTotal {
			return domain.Document{}, domain.ErrInvalidInput
		}
		netTotal += net
		taxTotal += tax
	}
	if taxTotal > math.MaxInt64-netTotal {
		return domain.Document{}, domain.ErrInvalidInput
	}
	return s.repository.CreateDocument(ctx, input)
}
