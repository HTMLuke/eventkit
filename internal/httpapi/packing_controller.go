package httpapi

import (
	"log/slog"
	"net/http"

	"eventkit/internal/domain"
	"eventkit/internal/service"
)

type PackingController struct {
	service service.PackingService
	logger  *slog.Logger
}

func NewPackingController(app service.PackingService, logger *slog.Logger) *PackingController {
	return &PackingController{service: app, logger: logger}
}

func (c *PackingController) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/events/{eventID}/availability", c.availability)
	mux.HandleFunc("GET /api/events/{eventID}/packing-list", c.list)
	mux.HandleFunc("POST /api/events/{eventID}/packing-list", c.add)
	mux.HandleFunc("DELETE /api/events/{eventID}/packing-list/{lineID}", c.remove)
	mux.HandleFunc("GET /api/events/{eventID}/sets", c.listSets)
	mux.HandleFunc("POST /api/events/{eventID}/sets", c.addSet)
	mux.HandleFunc("DELETE /api/events/{eventID}/sets/{lineID}", c.removeSet)
	mux.HandleFunc("GET /api/events/{eventID}/cases", c.listCases)
	mux.HandleFunc("POST /api/events/{eventID}/cases", c.addCase)
	mux.HandleFunc("DELETE /api/events/{eventID}/cases/{lineID}", c.removeCase)
}

func (c *PackingController) availability(w http.ResponseWriter, r *http.Request) {
	result, err := c.service.Availability(r.Context(), r.PathValue("eventID"))
	respond(c.logger, w, result, err, http.StatusOK)
}

func (c *PackingController) list(w http.ResponseWriter, r *http.Request) {
	result, err := c.service.PackingLines(r.Context(), r.PathValue("eventID"))
	respond(c.logger, w, result, err, http.StatusOK)
}

func (c *PackingController) add(w http.ResponseWriter, r *http.Request) {
	var input struct {
		MaterialID string `json:"material_id"`
		Quantity   int    `json:"quantity"`
		domain.ConflictResolution
	}
	if !decodeBody(w, r, &input) {
		return
	}
	result, err := c.service.AddPackingLine(r.Context(), r.PathValue("eventID"), input.MaterialID, input.Quantity, input.ConflictResolution)
	respond(c.logger, w, result, err, http.StatusCreated)
}

func (c *PackingController) remove(w http.ResponseWriter, r *http.Request) {
	err := c.service.RemovePackingLine(r.Context(), r.PathValue("eventID"), r.PathValue("lineID"))
	if err != nil {
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (c *PackingController) listSets(w http.ResponseWriter, r *http.Request) {
	result, err := c.service.EventSets(r.Context(), r.PathValue("eventID"))
	respond(c.logger, w, result, err, http.StatusOK)
}

func (c *PackingController) addSet(w http.ResponseWriter, r *http.Request) {
	var input struct {
		SetID    string `json:"set_id"`
		Quantity int    `json:"quantity"`
		domain.ConflictResolution
	}
	if !decodeBody(w, r, &input) {
		return
	}
	result, err := c.service.AddEventSet(r.Context(), r.PathValue("eventID"), input.SetID, input.Quantity, input.ConflictResolution)
	respond(c.logger, w, result, err, http.StatusCreated)
}

func (c *PackingController) removeSet(w http.ResponseWriter, r *http.Request) {
	if err := c.service.RemoveEventSet(r.Context(), r.PathValue("eventID"), r.PathValue("lineID")); err != nil {
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (c *PackingController) listCases(w http.ResponseWriter, r *http.Request) {
	result, err := c.service.EventCases(r.Context(), r.PathValue("eventID"))
	respond(c.logger, w, result, err, http.StatusOK)
}

func (c *PackingController) addCase(w http.ResponseWriter, r *http.Request) {
	var input struct {
		CaseID   string `json:"case_id"`
		Quantity int    `json:"quantity"`
		domain.ConflictResolution
	}
	if !decodeBody(w, r, &input) {
		return
	}
	result, err := c.service.AddEventCase(r.Context(), r.PathValue("eventID"), input.CaseID, input.Quantity, input.ConflictResolution)
	respond(c.logger, w, result, err, http.StatusCreated)
}

func (c *PackingController) removeCase(w http.ResponseWriter, r *http.Request) {
	if err := c.service.RemoveEventCase(r.Context(), r.PathValue("eventID"), r.PathValue("lineID")); err != nil {
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
