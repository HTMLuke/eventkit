package httpapi

import (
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
	Name        string
	Street      string
	PostalCode  string
	City        string
	CountryCode string
	VATID       string
}

type DocumentController struct {
	service service.DocumentService
	logger  *slog.Logger
	seller  SellerConfig
}

func NewDocumentController(app service.DocumentService, logger *slog.Logger, seller SellerConfig) *DocumentController {
	return &DocumentController{service: app, logger: logger, seller: seller}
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

func (c *DocumentController) exportUBL(w http.ResponseWriter, r *http.Request) {
	doc, err := c.service.Document(r.Context(), r.PathValue("id"))
	if err != nil {
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	filename := strings.ReplaceAll(doc.Number, "/", "-") + ".xml"
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	if _, err := io.WriteString(w, buildUBL(doc, c.seller)); err != nil {
		c.logger.Error("write UBL document", "error", err, "document_id", doc.ID)
	}
}

func (c *DocumentController) exportPDF(w http.ResponseWriter, r *http.Request) {
	doc, err := c.service.Document(r.Context(), r.PathValue("id"))
	if err != nil {
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	content, err := pdfinvoice.Generate(doc, pdfinvoice.Seller{
		Name: c.seller.Name, Street: c.seller.Street, PostalCode: c.seller.PostalCode,
		City: c.seller.City, CountryCode: c.seller.CountryCode,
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
