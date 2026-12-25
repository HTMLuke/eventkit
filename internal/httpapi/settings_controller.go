package httpapi

import (
	"log/slog"
	"net/http"

	"eventkit/internal/domain"
	"eventkit/internal/service"
)

type SettingsController struct {
	service service.SettingsService
	logger  *slog.Logger
}

func NewSettingsController(app service.SettingsService, logger *slog.Logger) *SettingsController {
	return &SettingsController{service: app, logger: logger}
}

func (c *SettingsController) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/settings", c.get)
	mux.HandleFunc("PUT /api/settings", c.save)
}

func (c *SettingsController) get(w http.ResponseWriter, r *http.Request) {
	if currentUser(r).Role != "admin" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "admin access required"})
		return
	}
	result, err := c.service.Get(r.Context())
	respond(c.logger, w, result, err, http.StatusOK)
}

func (c *SettingsController) save(w http.ResponseWriter, r *http.Request) {
	if currentUser(r).Role != "admin" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "admin access required"})
		return
	}
	var input domain.WorkspaceSettings
	if !decodeBody(w, r, &input) {
		return
	}
	result, err := c.service.Save(r.Context(), input)
	respond(c.logger, w, result, err, http.StatusOK)
}
