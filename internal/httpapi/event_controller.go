package httpapi

import (
	"log/slog"
	"net/http"

	"eventkit/internal/domain"
	"eventkit/internal/service"
)

type EventController struct {
	service service.EventService
	logger  *slog.Logger
}

func NewEventController(app service.EventService, logger *slog.Logger) *EventController {
	return &EventController{service: app, logger: logger}
}

func (c *EventController) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/events", c.list)
	mux.HandleFunc("POST /api/events", c.create)
	mux.HandleFunc("DELETE /api/events/{id}", c.remove)
}

func (c *EventController) list(w http.ResponseWriter, r *http.Request) {
	result, err := c.service.Events(r.Context())
	respond(c.logger, w, result, err, http.StatusOK)
}

func (c *EventController) create(w http.ResponseWriter, r *http.Request) {
	var input domain.Event
	if !decodeBody(w, r, &input) {
		return
	}
	result, err := c.service.CreateEvent(r.Context(), input)
	respond(c.logger, w, result, err, http.StatusCreated)
}

func (c *EventController) remove(w http.ResponseWriter, r *http.Request) {
	if err := c.service.DeleteEvent(r.Context(), r.PathValue("id")); err != nil {
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
