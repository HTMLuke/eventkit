package service

import (
	"context"
	"strings"

	"eventkit/internal/domain"
	"eventkit/internal/repository"
)

type TagService interface {
	Tags(context.Context) ([]domain.Tag, error)
	CreateTag(context.Context, string) (domain.Tag, error)
	DeleteTag(context.Context, string) error
}

type tagService struct {
	repository repository.TagRepository
}

func NewTagService(repository repository.TagRepository) TagService {
	return &tagService{repository: repository}
}

func (s *tagService) Tags(ctx context.Context) ([]domain.Tag, error) {
	return s.repository.ListTags(ctx)
}

func (s *tagService) CreateTag(ctx context.Context, name string) (domain.Tag, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 80 {
		return domain.Tag{}, domain.ErrInvalidInput
	}
	return s.repository.CreateTag(ctx, name)
}

func (s *tagService) DeleteTag(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return domain.ErrInvalidInput
	}
	return s.repository.DeleteTag(ctx, id)
}
