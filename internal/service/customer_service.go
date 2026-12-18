package service

import (
	"context"
	"strings"

	"eventkit/internal/domain"
	"eventkit/internal/repository"
)

type CustomerService interface {
	List(ctx context.Context, query string) ([]domain.Customer, error)
	Get(ctx context.Context, id string) (domain.Customer, error)
	Create(ctx context.Context, input domain.CustomerInput) (domain.Customer, error)
	Update(ctx context.Context, id string, input domain.CustomerInput) (domain.Customer, error)
	Delete(ctx context.Context, id string) error
}

type customerService struct {
	repository repository.CustomerRepository
}

func NewCustomerService(repo repository.CustomerRepository) CustomerService {
	return &customerService{repository: repo}
}

func (s *customerService) List(ctx context.Context, query string) ([]domain.Customer, error) {
	return s.repository.ListCustomers(ctx, strings.TrimSpace(query))
}

func (s *customerService) Get(ctx context.Context, id string) (domain.Customer, error) {
	if strings.TrimSpace(id) == "" {
		return domain.Customer{}, domain.ErrInvalidInput
	}
	return s.repository.GetCustomer(ctx, strings.TrimSpace(id))
}

func (s *customerService) Create(ctx context.Context, input domain.CustomerInput) (domain.Customer, error) {
	cleaned, err := normalizeCustomerInput(input)
	if err != nil {
		return domain.Customer{}, err
	}
	return s.repository.CreateCustomer(ctx, cleaned)
}

func (s *customerService) Update(ctx context.Context, id string, input domain.CustomerInput) (domain.Customer, error) {
	if strings.TrimSpace(id) == "" {
		return domain.Customer{}, domain.ErrInvalidInput
	}
	cleaned, err := normalizeCustomerInput(input)
	if err != nil {
		return domain.Customer{}, err
	}
	return s.repository.UpdateCustomer(ctx, strings.TrimSpace(id), cleaned)
}

func (s *customerService) Delete(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return domain.ErrInvalidInput
	}
	return s.repository.DeleteCustomer(ctx, strings.TrimSpace(id))
}

func normalizeCustomerInput(input domain.CustomerInput) (domain.CustomerInput, error) {
	out := domain.CustomerInput{
		Name:        strings.TrimSpace(input.Name),
		ContactName: strings.TrimSpace(input.ContactName),
		Email:       strings.TrimSpace(input.Email),
		Phone:       strings.TrimSpace(input.Phone),
		Street:      strings.TrimSpace(input.Street),
		PostalCode:  strings.TrimSpace(input.PostalCode),
		City:        strings.TrimSpace(input.City),
		Country:     strings.TrimSpace(input.Country),
		VatID:       strings.TrimSpace(input.VatID),
		Notes:       strings.TrimSpace(input.Notes),
	}
	if out.Name == "" || len(out.Name) > 160 {
		return domain.CustomerInput{}, domain.ErrInvalidInput
	}
	if len(out.Email) > 180 || len(out.Phone) > 60 || len(out.VatID) > 60 || len(out.Notes) > 2000 {
		return domain.CustomerInput{}, domain.ErrInvalidInput
	}
	return out, nil
}
