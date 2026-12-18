package httpapi

import (
	"log/slog"
	"net/http"

	"eventkit/internal/domain"
	"eventkit/internal/service"
)

type CustomerController struct {
	service service.CustomerService
	logger  *slog.Logger
}

func NewCustomerController(svc service.CustomerService, logger *slog.Logger) *CustomerController {
	return &CustomerController{service: svc, logger: logger}
}

func (c *CustomerController) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/customers", c.list)
	mux.HandleFunc("POST /api/customers", c.create)
	mux.HandleFunc("GET /api/customers/{id}", c.get)
	mux.HandleFunc("PUT /api/customers/{id}", c.update)
	mux.HandleFunc("DELETE /api/customers/{id}", c.delete)
}

func (c *CustomerController) list(w http.ResponseWriter, r *http.Request) {
	items, err := c.service.List(r.Context(), r.URL.Query().Get("q"))
	respond(c.logger, w, items, err, http.StatusOK)
}

func (c *CustomerController) get(w http.ResponseWriter, r *http.Request) {
	item, err := c.service.Get(r.Context(), r.PathValue("id"))
	respond(c.logger, w, item, err, http.StatusOK)
}

func (c *CustomerController) create(w http.ResponseWriter, r *http.Request) {
	var input domain.CustomerInput
	if !decodeBody(w, r, &input) {
		return
	}
	item, err := c.service.Create(r.Context(), input)
	respond(c.logger, w, item, err, http.StatusCreated)
}

func (c *CustomerController) update(w http.ResponseWriter, r *http.Request) {
	var input domain.CustomerInput
	if !decodeBody(w, r, &input) {
		return
	}
	item, err := c.service.Update(r.Context(), r.PathValue("id"), input)
	respond(c.logger, w, item, err, http.StatusOK)
}

func (c *CustomerController) delete(w http.ResponseWriter, r *http.Request) {
	if err := c.service.Delete(r.Context(), r.PathValue("id")); err != nil {
		respond(c.logger, w, nil, err, http.StatusNoContent)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
