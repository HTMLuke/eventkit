package httpapi

import (
	"log/slog"
	"net/http"

	"eventkit/internal/domain"
	"eventkit/internal/service"
)

type MaterialController struct {
	service service.MaterialService
	logger  *slog.Logger
}

func NewMaterialController(app service.MaterialService, logger *slog.Logger) *MaterialController {
	return &MaterialController{service: app, logger: logger}
}

func (c *MaterialController) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/materials", c.list)
	mux.HandleFunc("POST /api/materials", c.create)
	mux.HandleFunc("PUT /api/materials/{id}", c.update)
	mux.HandleFunc("DELETE /api/materials/{id}", c.remove)
}

func (c *MaterialController) list(w http.ResponseWriter, r *http.Request) {
	result, err := c.service.Materials(r.Context())
	respond(c.logger, w, result, err, http.StatusOK)
}

func (c *MaterialController) create(w http.ResponseWriter, r *http.Request) {
	var input domain.Material
	if !decodeBody(w, r, &input) {
		return
	}
	result, err := c.service.CreateMaterial(r.Context(), input)
	respond(c.logger, w, result, err, http.StatusCreated)
}

func (c *MaterialController) update(w http.ResponseWriter, r *http.Request) {
	var input domain.Material
	if !decodeBody(w, r, &input) {
		return
	}
	result, err := c.service.UpdateMaterial(r.Context(), r.PathValue("id"), input)
	respond(c.logger, w, result, err, http.StatusOK)
}

func (c *MaterialController) remove(w http.ResponseWriter, r *http.Request) {
	if err := c.service.DeleteMaterial(r.Context(), r.PathValue("id")); err != nil {
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
