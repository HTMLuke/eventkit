package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"eventkit/internal/domain"
	"eventkit/internal/pdfinvoice"
	"eventkit/internal/service"
)

type SellerConfig struct {
	Name               string
	Street             string
	PostalCode         string
	City               string
	CountryCode        string
	VATID              string
	Email              string
	Phone              string
	IBAN               string
	BIC                string
	EndpointID         string
	EndpointScheme     string
	ZeroTaxCategory    string
	TaxExemptionReason string
	Language           string
	QuoteIntroDE       string
	QuoteOutroDE       string
	QuoteIntroEN       string
	QuoteOutroEN       string
	InvoiceIntroDE     string
	InvoiceOutroDE     string
	InvoiceIntroEN     string
	InvoiceOutroEN     string
}

type DocumentController struct {
	service  service.DocumentService
	settings service.SettingsService
	events   service.EventService
	logger   *slog.Logger
	seller   SellerConfig
}

func NewDocumentController(app service.DocumentService, logger *slog.Logger, seller SellerConfig) *DocumentController {
	return &DocumentController{service: app, logger: logger, seller: seller}
}

func (c *DocumentController) WithSettings(settings service.SettingsService) *DocumentController {
	c.settings = settings
	return c
}

func (c *DocumentController) WithEvents(events service.EventService) *DocumentController {
	c.events = events
	return c
}

func (c *DocumentController) resolveSeller(ctx context.Context) SellerConfig {
	if c.settings == nil {
		return c.seller
	}
	ws, err := c.settings.Get(ctx)
	if err != nil {
		if !errors.Is(err, domain.ErrNotFound) {
			c.logger.Warn("load workspace settings for document export, using fallback", "error", err)
		}
		return c.seller
	}
	return SellerConfig{
		Name:               ws.Organization.Name,
		Street:             ws.Organization.Street,
		PostalCode:         ws.Organization.PostalCode,
		City:               ws.Organization.City,
		CountryCode:        ws.Organization.CountryCode,
		VATID:              ws.Organization.VATID,
		Email:              ws.Organization.Email,
		Phone:              ws.Organization.Phone,
		IBAN:               ws.Billing.IBAN,
		BIC:                ws.Billing.BIC,
		EndpointID:         ws.Billing.EndpointID,
		EndpointScheme:     ws.Billing.EndpointScheme,
		ZeroTaxCategory:    ws.Billing.ZeroTaxCategory,
		TaxExemptionReason: ws.Billing.TaxExemptionReason,
		Language:           ws.Billing.Language,
		QuoteIntroDE:       ws.Billing.QuoteIntroDE,
		QuoteOutroDE:       ws.Billing.QuoteOutroDE,
		QuoteIntroEN:       ws.Billing.QuoteIntroEN,
		QuoteOutroEN:       ws.Billing.QuoteOutroEN,
		InvoiceIntroDE:     ws.Billing.InvoiceIntroDE,
		InvoiceOutroDE:     ws.Billing.InvoiceOutroDE,
		InvoiceIntroEN:     ws.Billing.InvoiceIntroEN,
		InvoiceOutroEN:     ws.Billing.InvoiceOutroEN,
	}
}

func (c *DocumentController) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/documents", c.list)
	mux.HandleFunc("POST /api/documents", c.create)
	mux.HandleFunc("DELETE /api/documents/{id}", c.remove)
	mux.HandleFunc("GET /api/documents/{id}/ubl.xml", c.exportUBL)
	mux.HandleFunc("GET /api/documents/{id}/pdf", c.exportPDF)
}

func (c *DocumentController) list(w http.ResponseWriter, r *http.Request) {
	result, err := c.service.Documents(r.Context())
	respond(c.logger, w, result, err, http.StatusOK)
}

func (c *DocumentController) create(w http.ResponseWriter, r *http.Request) {
	var input domain.DocumentInput
	if !decodeBody(w, r, &input) {
		return
	}
	if c.settings != nil {
		if ws, err := c.settings.Get(r.Context()); err == nil {
			cat := strings.ToUpper(strings.TrimSpace(ws.Billing.ZeroTaxCategory))
			if cat == "Z" || cat == "E" || cat == "AE" || cat == "K" {
				for i := range input.Lines {
					input.Lines[i].TaxRateBPS = 0
				}
			}
		} else if !errors.Is(err, domain.ErrNotFound) {
			c.logger.Warn("load workspace settings for document creation", "error", err)
		}
	}
	result, err := c.service.CreateDocument(r.Context(), input)
	respond(c.logger, w, result, err, http.StatusCreated)
}

func (c *DocumentController) remove(w http.ResponseWriter, r *http.Request) {
	if err := c.service.DeleteDocument(r.Context(), r.PathValue("id")); err != nil {
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func isZeroTaxCategory(category string) bool {
	switch strings.ToUpper(strings.TrimSpace(category)) {
	case "Z", "E", "AE", "K":
		return true
	default:
		return false
	}
}

func applyWorkspaceTaxOverride(doc *domain.Document, seller SellerConfig) {
	if !isZeroTaxCategory(seller.ZeroTaxCategory) {
		return
	}
	doc.TaxCents = 0
	doc.GrossCents = doc.NetCents
	for i := range doc.Lines {
		doc.Lines[i].TaxRateBPS = 0
		doc.Lines[i].TaxCents = 0
	}
}

func (c *DocumentController) exportUBL(w http.ResponseWriter, r *http.Request) {
	doc, err := c.service.Document(r.Context(), r.PathValue("id"))
	if err != nil {
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	seller := c.resolveSeller(r.Context())
	applyWorkspaceTaxOverride(&doc, seller)
	filename := strings.ReplaceAll(doc.Number, "/", "-") + ".xml"
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	if _, err := io.WriteString(w, buildUBL(doc, seller)); err != nil {
		c.logger.Error("write UBL document", "error", err, "document_id", doc.ID)
	}
}

func (c *DocumentController) exportPDF(w http.ResponseWriter, r *http.Request) {
	doc, err := c.service.Document(r.Context(), r.PathValue("id"))
	if err != nil {
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	seller := c.resolveSeller(r.Context())
	applyWorkspaceTaxOverride(&doc, seller)
	eventName := ""
	if c.events != nil && doc.EventID != "" {
		if events, err := c.events.Events(r.Context()); err == nil {
			for _, ev := range events {
				if ev.ID == doc.EventID {
					eventName = ev.Name
					break
				}
			}
		}
	}
	content, err := pdfinvoice.Generate(doc, pdfinvoice.Seller{
		Name:               seller.Name,
		Street:             seller.Street,
		PostalCode:         seller.PostalCode,
		City:               seller.City,
		CountryCode:        seller.CountryCode,
		VATID:              seller.VATID,
		Email:              seller.Email,
		Phone:              seller.Phone,
		IBAN:               seller.IBAN,
		BIC:                seller.BIC,
		ZeroTaxCategory:    seller.ZeroTaxCategory,
		TaxExemptionReason: seller.TaxExemptionReason,
		Language:           seller.Language,
		EventName:          eventName,
		QuoteIntroDE:       seller.QuoteIntroDE,
		QuoteOutroDE:       seller.QuoteOutroDE,
		QuoteIntroEN:       seller.QuoteIntroEN,
		QuoteOutroEN:       seller.QuoteOutroEN,
		InvoiceIntroDE:     seller.InvoiceIntroDE,
		InvoiceOutroDE:     seller.InvoiceOutroDE,
		InvoiceIntroEN:     seller.InvoiceIntroEN,
		InvoiceOutroEN:     seller.InvoiceOutroEN,
	})
	if err != nil {
		c.logger.Error("generate document PDF", "error", err, "document_id", doc.ID)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not generate PDF"})
		return
	}
	filename := strings.ReplaceAll(doc.Number, "/", "-") + ".pdf"
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	if _, err := w.Write(content); err != nil {
		c.logger.Error("write document PDF", "error", err, "document_id", doc.ID)
	}
}
