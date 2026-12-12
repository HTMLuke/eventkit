package service

import (
	"context"

	"eventkit/internal/domain"
	"eventkit/internal/repository"
)

type DashboardService interface {
	Dashboard(context.Context) (domain.Dashboard, error)
}

type dashboardService struct {
	repository repository.DashboardRepository
}

func NewDashboardService(repository repository.DashboardRepository) DashboardService {
	return &dashboardService{repository: repository}
}

func (s *dashboardService) Dashboard(ctx context.Context) (domain.Dashboard, error) {
	return s.repository.Dashboard(ctx)
}
