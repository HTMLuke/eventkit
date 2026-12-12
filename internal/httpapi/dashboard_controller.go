package httpapi

import (
	"log/slog"
	"net/http"

	"eventkit/internal/service"
)

type DashboardController struct {
	service service.DashboardService
	logger  *slog.Logger
}

func NewDashboardController(app service.DashboardService, logger *slog.Logger) *DashboardController {
	return &DashboardController{service: app, logger: logger}
}

func (c *DashboardController) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/dashboard", c.get)
}

func (c *DashboardController) get(w http.ResponseWriter, r *http.Request) {
	result, err := c.service.Dashboard(r.Context())
	respond(c.logger, w, result, err, http.StatusOK)
}
