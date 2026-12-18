package service

import (
	"context"
	"strings"

	"eventkit/internal/domain"
	"eventkit/internal/repository"
)

type SetService interface {
	Sets(context.Context) ([]domain.Set, error)
	CreateSet(context.Context, string) (domain.Set, error)
	UpdateSet(context.Context, string, string) (domain.Set, error)
	DeleteSet(context.Context, string) error
	SetItems(context.Context, string) ([]domain.SetItem, error)
	AddSetItem(context.Context, string, string, string, int, domain.ConflictResolution) (domain.SetItem, error)
	RemoveSetItem(context.Context, string, string) error
}

type setService struct {
	repository repository.SetRepository
}

func NewSetService(repository repository.SetRepository) SetService {
	return &setService{repository: repository}
}

func (s *setService) Sets(ctx context.Context) ([]domain.Set, error) {
	return s.repository.ListSets(ctx)
}

func (s *setService) CreateSet(ctx context.Context, name string) (domain.Set, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 120 {
		return domain.Set{}, domain.ErrInvalidInput
	}
	return s.repository.CreateSet(ctx, name)
}

func (s *setService) UpdateSet(ctx context.Context, id, name string) (domain.Set, error) {
	id = strings.TrimSpace(id)
	name = strings.TrimSpace(name)
	if id == "" || name == "" || len(name) > 120 {
		return domain.Set{}, domain.ErrInvalidInput
	}
	return s.repository.UpdateSet(ctx, id, name)
}

func (s *setService) DeleteSet(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return domain.ErrInvalidInput
	}
	return s.repository.DeleteSet(ctx, id)
}

func (s *setService) SetItems(ctx context.Context, setID string) ([]domain.SetItem, error) {
	setID = strings.TrimSpace(setID)
	if setID == "" {
		return nil, domain.ErrInvalidInput
	}
	return s.repository.ListSetItems(ctx, setID)
}

func (s *setService) AddSetItem(ctx context.Context, setID, itemType, refID string, quantity int, resolution domain.ConflictResolution) (domain.SetItem, error) {
	setID = strings.TrimSpace(setID)
	itemType = strings.TrimSpace(itemType)
	refID = strings.TrimSpace(refID)
	if setID == "" || refID == "" || quantity <= 0 {
		return domain.SetItem{}, domain.ErrInvalidInput
	}
	if itemType != "case" && itemType != "material" {
		return domain.SetItem{}, domain.ErrInvalidInput
	}
	return s.repository.AddSetItem(ctx, setID, itemType, refID, quantity, resolution)
}

func (s *setService) RemoveSetItem(ctx context.Context, setID, lineID string) error {
	setID = strings.TrimSpace(setID)
	lineID = strings.TrimSpace(lineID)
	if setID == "" || lineID == "" {
		return domain.ErrInvalidInput
	}
	return s.repository.RemoveSetItem(ctx, setID, lineID)
}
