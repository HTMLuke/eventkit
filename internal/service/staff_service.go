package service

import (
	"context"
	"strings"

	"eventkit/internal/domain"
	"eventkit/internal/repository"
)

type StaffService interface {
	List(context.Context) ([]domain.StaffMember, error)
	Create(context.Context, domain.StaffMember) (domain.StaffMember, error)
	Update(context.Context, string, domain.StaffMember) (domain.StaffMember, error)
	Delete(context.Context, string) error
	ListEventStaff(context.Context, string) ([]domain.EventStaffAssignment, error)
	ListStaffAvailability(context.Context, string) ([]domain.StaffAvailability, error)
	AddEventStaff(context.Context, string, string) (domain.EventStaffAssignment, error)
	RemoveEventStaff(context.Context, string, string) error
}

type staffService struct {
	repository repository.StaffRepository
}

func NewStaffService(repository repository.StaffRepository) StaffService {
	return &staffService{repository: repository}
}

func (s *staffService) List(ctx context.Context) ([]domain.StaffMember, error) {
	return s.repository.ListStaff(ctx)
}

func (s *staffService) Create(ctx context.Context, input domain.StaffMember) (domain.StaffMember, error) {
	normalized, err := normalizeStaff(input)
	if err != nil {
		return domain.StaffMember{}, err
	}
	return s.repository.CreateStaff(ctx, normalized)
}

func (s *staffService) Update(ctx context.Context, id string, input domain.StaffMember) (domain.StaffMember, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return domain.StaffMember{}, domain.ErrInvalidInput
	}
	normalized, err := normalizeStaff(input)
	if err != nil {
		return domain.StaffMember{}, err
	}
	return s.repository.UpdateStaff(ctx, id, normalized)
}

func (s *staffService) Delete(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return domain.ErrInvalidInput
	}
	return s.repository.DeleteStaff(ctx, id)
}

func (s *staffService) ListEventStaff(ctx context.Context, eventID string) ([]domain.EventStaffAssignment, error) {
	eventID = strings.TrimSpace(eventID)
	if eventID == "" {
		return nil, domain.ErrInvalidInput
	}
	return s.repository.ListEventStaff(ctx, eventID)
}

func (s *staffService) ListStaffAvailability(ctx context.Context, eventID string) ([]domain.StaffAvailability, error) {
	eventID = strings.TrimSpace(eventID)
	if eventID == "" {
		return nil, domain.ErrInvalidInput
	}
	return s.repository.ListStaffAvailability(ctx, eventID)
}

func (s *staffService) AddEventStaff(ctx context.Context, eventID, staffID string) (domain.EventStaffAssignment, error) {
	eventID = strings.TrimSpace(eventID)
	staffID = strings.TrimSpace(staffID)
	if eventID == "" || staffID == "" {
		return domain.EventStaffAssignment{}, domain.ErrInvalidInput
	}
	return s.repository.AddEventStaff(ctx, eventID, staffID)
}

func (s *staffService) RemoveEventStaff(ctx context.Context, eventID, staffID string) error {
	eventID = strings.TrimSpace(eventID)
	staffID = strings.TrimSpace(staffID)
	if eventID == "" || staffID == "" {
		return domain.ErrInvalidInput
	}
	return s.repository.RemoveEventStaff(ctx, eventID, staffID)
}

func normalizeStaff(input domain.StaffMember) (domain.StaffMember, error) {
	out := domain.StaffMember{
		UserID:          strings.TrimSpace(input.UserID),
		FirstName:       strings.TrimSpace(input.FirstName),
		LastName:        strings.TrimSpace(input.LastName),
		Role:            strings.TrimSpace(input.Role),
		Email:           strings.TrimSpace(input.Email),
		Phone:           strings.TrimSpace(input.Phone),
		Notes:           strings.TrimSpace(input.Notes),
		HourlyRateCents: input.HourlyRateCents,
	}
	if out.FirstName == "" && out.LastName == "" && out.UserID == "" {
		return domain.StaffMember{}, domain.ErrInvalidInput
	}
	if out.HourlyRateCents < 0 {
		return domain.StaffMember{}, domain.ErrInvalidInput
	}
	return out, nil
}
