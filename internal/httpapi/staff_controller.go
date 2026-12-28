package httpapi

import (
	"log/slog"
	"net/http"

	"eventkit/internal/domain"
	"eventkit/internal/service"
)

type StaffController struct {
	service service.StaffService
	logger  *slog.Logger
}

func NewStaffController(app service.StaffService, logger *slog.Logger) *StaffController {
	return &StaffController{service: app, logger: logger}
}

func (c *StaffController) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/staff", c.list)
	mux.HandleFunc("POST /api/staff", c.create)
	mux.HandleFunc("PUT /api/staff/{id}", c.update)
	mux.HandleFunc("DELETE /api/staff/{id}", c.remove)
}

func (c *StaffController) list(w http.ResponseWriter, r *http.Request) {
	result, err := c.service.List(r.Context())
	respond(c.logger, w, result, err, http.StatusOK)
}

func (c *StaffController) create(w http.ResponseWriter, r *http.Request) {
	var input domain.StaffMember
	if !decodeBody(w, r, &input) {
		return
	}
	result, err := c.service.Create(r.Context(), input)
	respond(c.logger, w, result, err, http.StatusCreated)
}

func (c *StaffController) update(w http.ResponseWriter, r *http.Request) {
	var input domain.StaffMember
	if !decodeBody(w, r, &input) {
		return
	}
	result, err := c.service.Update(r.Context(), r.PathValue("id"), input)
	respond(c.logger, w, result, err, http.StatusOK)
}

func (c *StaffController) remove(w http.ResponseWriter, r *http.Request) {
	if err := c.service.Delete(r.Context(), r.PathValue("id")); err != nil {
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
