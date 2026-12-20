package service

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"eventkit/internal/domain"
	"eventkit/internal/repository"
)

type CaseService interface {
	Cases(context.Context) ([]domain.Case, error)
	CreateCase(context.Context, string, string) (domain.Case, error)
	UpdateCase(context.Context, string, string, string) (domain.Case, error)
	DeleteCase(context.Context, string) error
	CaseMaterials(context.Context, string) ([]domain.CaseMaterial, error)
	AddCaseMaterial(context.Context, string, string, int, []domain.CaseTransferSource, domain.ConflictResolution) (domain.CaseMaterial, error)
	RemoveCaseMaterial(context.Context, string, string) error
}

type caseService struct {
	repository repository.CaseRepository
}

func NewCaseService(repository repository.CaseRepository) CaseService {
	return &caseService{repository: repository}
}

func (s *caseService) Cases(ctx context.Context) ([]domain.Case, error) {
	return s.repository.ListCases(ctx)
}

func (s *caseService) CreateCase(ctx context.Context, name, tagID string) (domain.Case, error) {
	name = strings.TrimSpace(name)
	tagID = strings.TrimSpace(tagID)
	if len(name) > 120 {
		return domain.Case{}, domain.ErrInvalidInput
	}
	for attempt := 0; attempt < 5; attempt++ {
		number, err := randomCaseNumber()
		if err != nil {
			return domain.Case{}, err
		}
		created, err := s.repository.CreateCase(ctx, number, name, tagID)
		if errors.Is(err, domain.ErrAlreadyExists) {
			continue
		}
		return created, err
	}
	return domain.Case{}, fmt.Errorf("generate unique case number: %w", domain.ErrAlreadyExists)
}

func (s *caseService) UpdateCase(ctx context.Context, id, name, tagID string) (domain.Case, error) {
	id = strings.TrimSpace(id)
	name = strings.TrimSpace(name)
	tagID = strings.TrimSpace(tagID)
	if id == "" || len(name) > 120 {
		return domain.Case{}, domain.ErrInvalidInput
	}
	return s.repository.UpdateCase(ctx, id, name, tagID)
}

func (s *caseService) DeleteCase(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return domain.ErrInvalidInput
	}
	return s.repository.DeleteCase(ctx, id)
}

func (s *caseService) CaseMaterials(ctx context.Context, caseID string) ([]domain.CaseMaterial, error) {
	caseID = strings.TrimSpace(caseID)
	if caseID == "" {
		return nil, domain.ErrInvalidInput
	}
	return s.repository.ListCaseMaterials(ctx, caseID)
}

func (s *caseService) AddCaseMaterial(ctx context.Context, caseID, materialID string, quantity int, transfers []domain.CaseTransferSource, resolution domain.ConflictResolution) (domain.CaseMaterial, error) {
	caseID = strings.TrimSpace(caseID)
	materialID = strings.TrimSpace(materialID)
	if caseID == "" || materialID == "" || quantity <= 0 {
		return domain.CaseMaterial{}, domain.ErrInvalidInput
	}
	return s.repository.AddCaseMaterial(ctx, caseID, materialID, quantity, transfers, resolution)
}

func (s *caseService) RemoveCaseMaterial(ctx context.Context, caseID, lineID string) error {
	caseID = strings.TrimSpace(caseID)
	lineID = strings.TrimSpace(lineID)
	if caseID == "" || lineID == "" {
		return domain.ErrInvalidInput
	}
	return s.repository.RemoveCaseMaterial(ctx, caseID, lineID)
}

func randomCaseNumber() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", fmt.Errorf("generate case number: %w", err)
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}
