package httpapi

import (
	"log/slog"
	"net/http"
	"strings"

	"eventkit/internal/domain"
	"eventkit/internal/service"
)

type SetController struct {
	service service.SetService
	logger  *slog.Logger
}

func NewSetController(app service.SetService, logger *slog.Logger) *SetController {
	return &SetController{service: app, logger: logger}
}

func (c *SetController) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/sets", c.list)
	mux.HandleFunc("POST /api/sets", c.create)
	mux.HandleFunc("PUT /api/sets/{id}", c.update)
	mux.HandleFunc("DELETE /api/sets/{id}", c.remove)
	mux.HandleFunc("GET /api/sets/{id}/items", c.listItems)
	mux.HandleFunc("POST /api/sets/{id}/items", c.addItem)
	mux.HandleFunc("DELETE /api/sets/{id}/items/{lineID}", c.removeItem)
}

func (c *SetController) list(w http.ResponseWriter, r *http.Request) {
	result, err := c.service.Sets(r.Context())
	respond(c.logger, w, result, err, http.StatusOK)
}

func (c *SetController) create(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name string `json:"name"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	result, err := c.service.CreateSet(r.Context(), input.Name)
	respond(c.logger, w, result, err, http.StatusCreated)
}

func (c *SetController) update(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name string `json:"name"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	result, err := c.service.UpdateSet(r.Context(), r.PathValue("id"), input.Name)
	respond(c.logger, w, result, err, http.StatusOK)
}

func (c *SetController) remove(w http.ResponseWriter, r *http.Request) {
	if err := c.service.DeleteSet(r.Context(), r.PathValue("id")); err != nil {
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (c *SetController) listItems(w http.ResponseWriter, r *http.Request) {
	result, err := c.service.SetItems(r.Context(), r.PathValue("id"))
	respond(c.logger, w, result, err, http.StatusOK)
}

func (c *SetController) addItem(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Type       string `json:"type"`
		CaseID     string `json:"case_id"`
		MaterialID string `json:"material_id"`
		ItemID     string `json:"item_id"`
		Quantity   int    `json:"quantity"`
		domain.ConflictResolution
	}
	if !decodeBody(w, r, &input) {
		return
	}

	itemType := strings.TrimSpace(input.Type)
	refID := strings.TrimSpace(input.ItemID)
	if itemType == "case" || input.CaseID != "" {
		if itemType == "" {
			itemType = "case"
		}
		if input.CaseID != "" {
			refID = strings.TrimSpace(input.CaseID)
		}
	} else if itemType == "material" || input.MaterialID != "" {
		if itemType == "" {
			itemType = "material"
		}
		if input.MaterialID != "" {
			refID = strings.TrimSpace(input.MaterialID)
		}
	}

	qty := input.Quantity
	if qty <= 0 {
		qty = 1
	}

	result, err := c.service.AddSetItem(r.Context(), r.PathValue("id"), itemType, refID, qty, input.ConflictResolution)
	respond(c.logger, w, result, err, http.StatusCreated)
}

func (c *SetController) removeItem(w http.ResponseWriter, r *http.Request) {
	if err := c.service.RemoveSetItem(r.Context(), r.PathValue("id"), r.PathValue("lineID")); err != nil {
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
