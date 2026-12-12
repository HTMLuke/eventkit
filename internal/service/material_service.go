package service

import (
	"context"
	"strings"

	"eventkit/internal/domain"
	"eventkit/internal/repository"
)

type MaterialService interface {
	Materials(context.Context) ([]domain.Material, error)
	CreateMaterial(context.Context, domain.Material) (domain.Material, error)
	DeleteMaterial(context.Context, string) error
}

type materialService struct {
	repository repository.MaterialRepository
}

func NewMaterialService(repository repository.MaterialRepository) MaterialService {
	return &materialService{repository: repository}
}

func (s *materialService) Materials(ctx context.Context) ([]domain.Material, error) {
	return s.repository.ListMaterials(ctx)
}

func (s *materialService) CreateMaterial(ctx context.Context, material domain.Material) (domain.Material, error) {
	material.SKU = strings.TrimSpace(material.SKU)
	material.Name = strings.TrimSpace(material.Name)
	material.Category = strings.TrimSpace(material.Category)
	material.TagID = strings.TrimSpace(material.TagID)
	if material.SKU == "" || material.Name == "" || material.TotalQuantity < 0 || material.DailyRateCents < 0 {
		return domain.Material{}, domain.ErrInvalidInput
	}
	return s.repository.CreateMaterial(ctx, material)
}

func (s *materialService) DeleteMaterial(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return domain.ErrInvalidInput
	}
	return s.repository.DeleteMaterial(ctx, id)
}
