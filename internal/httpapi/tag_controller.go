package httpapi

import (
	"log/slog"
	"net/http"

	"eventkit/internal/service"
)

type TagController struct {
	service service.TagService
	logger  *slog.Logger
}

func NewTagController(app service.TagService, logger *slog.Logger) *TagController {
	return &TagController{service: app, logger: logger}
}

func (c *TagController) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/tags", c.list)
	mux.HandleFunc("POST /api/tags", c.create)
	mux.HandleFunc("POST /api/tags/bulk", c.createBulk)
	mux.HandleFunc("DELETE /api/tags/{id}", c.remove)
}

func (c *TagController) list(w http.ResponseWriter, r *http.Request) {
	result, err := c.service.Tags(r.Context())
	respond(c.logger, w, result, err, http.StatusOK)
}

func (c *TagController) create(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name string `json:"name"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	result, err := c.service.CreateTag(r.Context(), input.Name)
	respond(c.logger, w, result, err, http.StatusCreated)
}

func (c *TagController) createBulk(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Names []string `json:"names"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	tags, err := c.service.CreateTagsBulk(r.Context(), input.Names)
	if err != nil {
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	respond(c.logger, w, map[string]any{
		"tags":  tags,
		"count": len(tags),
	}, nil, http.StatusCreated)
}

func (c *TagController) remove(w http.ResponseWriter, r *http.Request) {
	if err := c.service.DeleteTag(r.Context(), r.PathValue("id")); err != nil {
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
