package service

import (
	"context"
	"strings"

	"eventkit/internal/domain"
	"eventkit/internal/repository"
)

type PackingService interface {
	Availability(context.Context, string) ([]domain.Material, error)
	PackingLines(context.Context, string) ([]domain.PackingLine, error)
	AddPackingLine(context.Context, string, string, int) (domain.PackingLine, error)
	RemovePackingLine(context.Context, string, string) error
}

type packingService struct {
	repository repository.PackingRepository
}

func NewPackingService(repository repository.PackingRepository) PackingService {
	return &packingService{repository: repository}
}

func (s *packingService) Availability(ctx context.Context, eventID string) ([]domain.Material, error) {
	if strings.TrimSpace(eventID) == "" {
		return nil, domain.ErrInvalidInput
	}
	return s.repository.ListAvailability(ctx, eventID)
}

func (s *packingService) PackingLines(ctx context.Context, eventID string) ([]domain.PackingLine, error) {
	return s.repository.ListPackingLines(ctx, eventID)
}

func (s *packingService) AddPackingLine(ctx context.Context, eventID, materialID string, quantity int) (domain.PackingLine, error) {
	if strings.TrimSpace(eventID) == "" || strings.TrimSpace(materialID) == "" || quantity <= 0 {
		return domain.PackingLine{}, domain.ErrInvalidInput
	}
	return s.repository.AddPackingLine(ctx, eventID, materialID, quantity)
}

func (s *packingService) RemovePackingLine(ctx context.Context, eventID, lineID string) error {
	if eventID == "" || lineID == "" {
		return domain.ErrInvalidInput
	}
	return s.repository.RemovePackingLine(ctx, eventID, lineID)
}
