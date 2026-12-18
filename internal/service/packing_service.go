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
	AddPackingLine(context.Context, string, string, int, domain.ConflictResolution) (domain.PackingLine, error)
	RemovePackingLine(context.Context, string, string) error
	EventSets(context.Context, string) ([]domain.EventSetAssignment, error)
	AddEventSet(context.Context, string, string, int, domain.ConflictResolution) (domain.EventSetAssignment, error)
	RemoveEventSet(context.Context, string, string) error
	EventCases(context.Context, string) ([]domain.EventCaseAssignment, error)
	AddEventCase(context.Context, string, string, int, domain.ConflictResolution) (domain.EventCaseAssignment, error)
	RemoveEventCase(context.Context, string, string) error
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

func (s *packingService) AddPackingLine(ctx context.Context, eventID, materialID string, quantity int, resolution domain.ConflictResolution) (domain.PackingLine, error) {
	if strings.TrimSpace(eventID) == "" || strings.TrimSpace(materialID) == "" || quantity <= 0 {
		return domain.PackingLine{}, domain.ErrInvalidInput
	}
	return s.repository.AddPackingLine(ctx, eventID, materialID, quantity, resolution)
}

func (s *packingService) RemovePackingLine(ctx context.Context, eventID, lineID string) error {
	if eventID == "" || lineID == "" {
		return domain.ErrInvalidInput
	}
	return s.repository.RemovePackingLine(ctx, eventID, lineID)
}

func (s *packingService) EventSets(ctx context.Context, eventID string) ([]domain.EventSetAssignment, error) {
	if strings.TrimSpace(eventID) == "" {
		return nil, domain.ErrInvalidInput
	}
	return s.repository.ListEventSets(ctx, eventID)
}

func (s *packingService) AddEventSet(ctx context.Context, eventID, setID string, quantity int, resolution domain.ConflictResolution) (domain.EventSetAssignment, error) {
	if strings.TrimSpace(eventID) == "" || strings.TrimSpace(setID) == "" || quantity <= 0 {
		return domain.EventSetAssignment{}, domain.ErrInvalidInput
	}
	return s.repository.AddEventSet(ctx, eventID, setID, quantity, resolution)
}

func (s *packingService) RemoveEventSet(ctx context.Context, eventID, lineID string) error {
	if strings.TrimSpace(eventID) == "" || strings.TrimSpace(lineID) == "" {
		return domain.ErrInvalidInput
	}
	return s.repository.RemoveEventSet(ctx, eventID, lineID)
}

func (s *packingService) EventCases(ctx context.Context, eventID string) ([]domain.EventCaseAssignment, error) {
	if strings.TrimSpace(eventID) == "" {
		return nil, domain.ErrInvalidInput
	}
	return s.repository.ListEventCases(ctx, eventID)
}

func (s *packingService) AddEventCase(ctx context.Context, eventID, caseID string, quantity int, resolution domain.ConflictResolution) (domain.EventCaseAssignment, error) {
	if strings.TrimSpace(eventID) == "" || strings.TrimSpace(caseID) == "" || quantity <= 0 {
		return domain.EventCaseAssignment{}, domain.ErrInvalidInput
	}
	return s.repository.AddEventCase(ctx, eventID, caseID, quantity, resolution)
}

func (s *packingService) RemoveEventCase(ctx context.Context, eventID, lineID string) error {
	if strings.TrimSpace(eventID) == "" || strings.TrimSpace(lineID) == "" {
		return domain.ErrInvalidInput
	}
	return s.repository.RemoveEventCase(ctx, eventID, lineID)
}
