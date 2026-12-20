package httpapi

import (
	"log/slog"
	"net/http"

	"eventkit/internal/domain"
	"eventkit/internal/service"
)

type CaseController struct {
	service service.CaseService
	logger  *slog.Logger
}

func NewCaseController(app service.CaseService, logger *slog.Logger) *CaseController {
	return &CaseController{service: app, logger: logger}
}

func (c *CaseController) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/cases", c.list)
	mux.HandleFunc("POST /api/cases", c.create)
	mux.HandleFunc("PUT /api/cases/{id}", c.update)
	mux.HandleFunc("DELETE /api/cases/{id}", c.remove)
	mux.HandleFunc("GET /api/cases/{id}/materials", c.listMaterials)
	mux.HandleFunc("POST /api/cases/{id}/materials", c.addMaterial)
	mux.HandleFunc("DELETE /api/cases/{id}/materials/{lineID}", c.removeMaterial)
}

func (c *CaseController) list(w http.ResponseWriter, r *http.Request) {
	result, err := c.service.Cases(r.Context())
	respond(c.logger, w, result, err, http.StatusOK)
}

func (c *CaseController) create(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name  string `json:"name"`
		TagID string `json:"tag_id"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	result, err := c.service.CreateCase(r.Context(), input.Name, input.TagID)
	respond(c.logger, w, result, err, http.StatusCreated)
}

func (c *CaseController) update(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name  string `json:"name"`
		TagID string `json:"tag_id"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	result, err := c.service.UpdateCase(r.Context(), r.PathValue("id"), input.Name, input.TagID)
	respond(c.logger, w, result, err, http.StatusOK)
}

func (c *CaseController) remove(w http.ResponseWriter, r *http.Request) {
	if err := c.service.DeleteCase(r.Context(), r.PathValue("id")); err != nil {
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (c *CaseController) listMaterials(w http.ResponseWriter, r *http.Request) {
	result, err := c.service.CaseMaterials(r.Context(), r.PathValue("id"))
	respond(c.logger, w, result, err, http.StatusOK)
}

func (c *CaseController) addMaterial(w http.ResponseWriter, r *http.Request) {
	var input struct {
		MaterialID string                      `json:"material_id"`
		Quantity   int                         `json:"quantity"`
		Transfers  []domain.CaseTransferSource `json:"transfers"`
		domain.ConflictResolution
	}
	if !decodeBody(w, r, &input) {
		return
	}
	result, err := c.service.AddCaseMaterial(r.Context(), r.PathValue("id"), input.MaterialID, input.Quantity, input.Transfers, input.ConflictResolution)
	respond(c.logger, w, result, err, http.StatusCreated)
}

func (c *CaseController) removeMaterial(w http.ResponseWriter, r *http.Request) {
	if err := c.service.RemoveCaseMaterial(r.Context(), r.PathValue("id"), r.PathValue("lineID")); err != nil {
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
