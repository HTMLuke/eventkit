package service

import (
	"context"
	"strings"

	"eventkit/internal/domain"
	"eventkit/internal/repository"
)

type SettingsService interface {
	Get(context.Context) (domain.WorkspaceSettings, error)
	Save(context.Context, domain.WorkspaceSettings) (domain.WorkspaceSettings, error)
}

type settingsService struct {
	repository repository.SettingsRepository
}

func NewSettingsService(repository repository.SettingsRepository) SettingsService {
	return &settingsService{repository: repository}
}

func (s *settingsService) Get(ctx context.Context) (domain.WorkspaceSettings, error) {
	return s.repository.GetWorkspaceSettings(ctx)
}

func (s *settingsService) Save(ctx context.Context, input domain.WorkspaceSettings) (domain.WorkspaceSettings, error) {
	org := domain.OrganizationSettings{
		Name:        strings.TrimSpace(input.Organization.Name),
		Street:      strings.TrimSpace(input.Organization.Street),
		PostalCode:  strings.TrimSpace(input.Organization.PostalCode),
		City:        strings.TrimSpace(input.Organization.City),
		CountryCode: strings.ToUpper(strings.TrimSpace(input.Organization.CountryCode)),
		VATID:       strings.TrimSpace(input.Organization.VATID),
		Email:       strings.TrimSpace(input.Organization.Email),
		Phone:       strings.TrimSpace(input.Organization.Phone),
	}
	if org.CountryCode == "" {
		org.CountryCode = "DE"
	}
	if org.Name == "" || org.Street == "" || org.PostalCode == "" || org.City == "" {
		return domain.WorkspaceSettings{}, domain.ErrInvalidInput
	}
	if len(org.CountryCode) != 2 {
		return domain.WorkspaceSettings{}, domain.ErrInvalidInput
	}

	billing := domain.BillingSettings{
		Profile:                     strings.TrimSpace(input.Billing.Profile),
		DefaultCurrency:             strings.ToUpper(strings.TrimSpace(input.Billing.DefaultCurrency)),
		Language:                    strings.ToLower(strings.TrimSpace(input.Billing.Language)),
		DateFormat:                  strings.ToLower(strings.TrimSpace(input.Billing.DateFormat)),
		DefaultStaffHourlyRateCents: input.Billing.DefaultStaffHourlyRateCents,
		IBAN:                        strings.TrimSpace(input.Billing.IBAN),
		BIC:                strings.ToUpper(strings.TrimSpace(input.Billing.BIC)),
		EndpointID:         strings.TrimSpace(input.Billing.EndpointID),
		EndpointScheme:     strings.ToUpper(strings.TrimSpace(input.Billing.EndpointScheme)),
		ZeroTaxCategory:    strings.ToUpper(strings.TrimSpace(input.Billing.ZeroTaxCategory)),
		TaxExemptionReason: strings.TrimSpace(input.Billing.TaxExemptionReason),
		QuoteIntroDE:       strings.TrimSpace(input.Billing.QuoteIntroDE),
		QuoteOutroDE:       strings.TrimSpace(input.Billing.QuoteOutroDE),
		QuoteIntroEN:       strings.TrimSpace(input.Billing.QuoteIntroEN),
		QuoteOutroEN:       strings.TrimSpace(input.Billing.QuoteOutroEN),
		InvoiceIntroDE:     strings.TrimSpace(input.Billing.InvoiceIntroDE),
		InvoiceOutroDE:     strings.TrimSpace(input.Billing.InvoiceOutroDE),
		InvoiceIntroEN:     strings.TrimSpace(input.Billing.InvoiceIntroEN),
		InvoiceOutroEN:     strings.TrimSpace(input.Billing.InvoiceOutroEN),
	}
	if billing.Profile == "" {
		billing.Profile = "en16931-ubl"
	}
	if billing.DefaultCurrency == "" {
		billing.DefaultCurrency = "EUR"
	}
	if len(billing.DefaultCurrency) != 3 {
		return domain.WorkspaceSettings{}, domain.ErrInvalidInput
	}
	if billing.Language == "" {
		billing.Language = "de"
	}
	switch billing.Language {
	case "de", "en":
	default:
		return domain.WorkspaceSettings{}, domain.ErrInvalidInput
	}
	if billing.DefaultStaffHourlyRateCents < 0 {
		return domain.WorkspaceSettings{}, domain.ErrInvalidInput
	}
	if billing.DateFormat == "" {
		billing.DateFormat = "dd/mm/yyyy"
	}
	switch billing.DateFormat {
	case "dd/mm/yyyy", "dd.mm.yyyy", "mm/dd/yyyy", "yyyy-mm-dd":
	default:
		return domain.WorkspaceSettings{}, domain.ErrInvalidInput
	}
	if billing.EndpointScheme == "" {
		billing.EndpointScheme = "EM"
	}
	if billing.ZeroTaxCategory == "" {
		billing.ZeroTaxCategory = "Z"
	}
	switch billing.ZeroTaxCategory {
	case "NONE", "Z", "E", "AE", "K":
	default:
		return domain.WorkspaceSettings{}, domain.ErrInvalidInput
	}

	return s.repository.SaveWorkspaceSettings(ctx, domain.WorkspaceSettings{
		Organization: org,
		Billing:      billing,
	})
}
