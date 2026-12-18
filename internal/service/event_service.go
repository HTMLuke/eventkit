package service

import (
	"context"
	"strings"
	"time"

	"eventkit/internal/domain"
	"eventkit/internal/repository"
)

type EventService interface {
	Events(context.Context) ([]domain.Event, error)
	CreateEvent(context.Context, domain.Event) (domain.Event, error)
	DeleteEvent(context.Context, string) error
}

type eventService struct {
	repository repository.EventRepository
}

func NewEventService(repository repository.EventRepository) EventService {
	return &eventService{repository: repository}
}

func (s *eventService) Events(ctx context.Context) ([]domain.Event, error) {
	return s.repository.ListEvents(ctx)
}

func (s *eventService) CreateEvent(ctx context.Context, event domain.Event) (domain.Event, error) {
	event.Name = strings.TrimSpace(event.Name)
	event.CustomerID = strings.TrimSpace(event.CustomerID)
	event.CustomerName = strings.TrimSpace(event.CustomerName)
	event.Location = strings.TrimSpace(event.Location)
	start, startErr := time.Parse("2006-01-02", event.StartsOn)
	end, endErr := time.Parse("2006-01-02", event.EndsOn)
	if event.Name == "" || event.CustomerName == "" || event.Location == "" ||
		startErr != nil || endErr != nil || end.Before(start) {
		return domain.Event{}, domain.ErrInvalidInput
	}
	event.Status = "confirmed"
	return s.repository.CreateEvent(ctx, event)
}

func (s *eventService) DeleteEvent(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return domain.ErrInvalidInput
	}
	return s.repository.DeleteEvent(ctx, id)
}
