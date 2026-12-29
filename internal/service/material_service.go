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
	CreateMaterialsBulk(context.Context, []domain.Material) ([]domain.Material, error)
	UpdateMaterial(context.Context, string, domain.Material) (domain.Material, error)
	DeleteMaterial(context.Context, string) error
	MaterialPicture(context.Context, string) ([]byte, string, error)
	SetMaterialPicture(context.Context, string, []byte, string) error
	DeleteMaterialPicture(context.Context, string) error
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
	material, err := normalizeMaterial(material)
	if err != nil {
		return domain.Material{}, err
	}
	return s.repository.CreateMaterial(ctx, material)
}

func (s *materialService) CreateMaterialsBulk(ctx context.Context, items []domain.Material) ([]domain.Material, error) {
	if len(items) == 0 {
		return nil, domain.ErrInvalidInput
	}
	normalized := make([]domain.Material, len(items))
	for i, item := range items {
		m, err := normalizeMaterial(item)
		if err != nil {
			return nil, err
		}
		normalized[i] = m
	}
	return s.repository.CreateMaterialsBulk(ctx, normalized)
}

func (s *materialService) UpdateMaterial(ctx context.Context, id string, material domain.Material) (domain.Material, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return domain.Material{}, domain.ErrInvalidInput
	}
	material, err := normalizeMaterial(material)
	if err != nil {
		return domain.Material{}, err
	}
	return s.repository.UpdateMaterial(ctx, id, material)
}

func normalizeMaterial(material domain.Material) (domain.Material, error) {
	material.SKU = strings.TrimSpace(material.SKU)
	material.Name = strings.TrimSpace(material.Name)
	material.Category = strings.TrimSpace(material.Category)
	material.TagID = strings.TrimSpace(material.TagID)
	if material.Name == "" || material.TotalQuantity < 0 || material.DailyRateCents < 0 || material.WeightGrams < 0 {
		return domain.Material{}, domain.ErrInvalidInput
	}
	return material, nil
}

func (s *materialService) DeleteMaterial(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return domain.ErrInvalidInput
	}
	return s.repository.DeleteMaterial(ctx, id)
}

func (s *materialService) MaterialPicture(ctx context.Context, id string) ([]byte, string, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, "", domain.ErrInvalidInput
	}
	return s.repository.GetMaterialPicture(ctx, id)
}

func (s *materialService) SetMaterialPicture(ctx context.Context, id string, data []byte, mime string) error {
	id = strings.TrimSpace(id)
	mime = strings.TrimSpace(strings.ToLower(mime))
	if id == "" || len(data) == 0 || len(data) > 10<<20 {
		return domain.ErrInvalidInput
	}
	switch mime {
	case "image/jpeg", "image/png", "image/webp", "image/gif":
	default:
		return domain.ErrInvalidInput
	}
	return s.repository.SetMaterialPicture(ctx, id, data, mime)
}

func (s *materialService) DeleteMaterialPicture(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return domain.ErrInvalidInput
	}
	return s.repository.DeleteMaterialPicture(ctx, id)
}
