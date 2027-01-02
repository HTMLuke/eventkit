package httpapi

import (
	"io"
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
	mux.HandleFunc("GET /api/materials/grouped", c.list)
	mux.HandleFunc("POST /api/materials", c.create)
	mux.HandleFunc("POST /api/materials/bulk", c.createBulk)
	mux.HandleFunc("PUT /api/materials/{id}", c.update)
	mux.HandleFunc("DELETE /api/materials/{id}", c.remove)
	mux.HandleFunc("GET /api/materials/{id}/picture", c.getPicture)
	mux.HandleFunc("PUT /api/materials/{id}/picture", c.setPicture)
	mux.HandleFunc("DELETE /api/materials/{id}/picture", c.deletePicture)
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

func (c *MaterialController) createBulk(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Items []domain.Material `json:"items"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	created, err := c.service.CreateMaterialsBulk(r.Context(), input.Items)
	if err != nil {
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	respond(c.logger, w, map[string]any{
		"created": created,
		"count":   len(created),
	}, nil, http.StatusCreated)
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

func (c *MaterialController) getPicture(w http.ResponseWriter, r *http.Request) {
	data, mime, err := c.service.MaterialPicture(r.Context(), r.PathValue("id"))
	if err != nil {
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (c *MaterialController) setPicture(w http.ResponseWriter, r *http.Request) {
	const maxPictureBytes = 10 << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxPictureBytes+64*1024)
	if err := r.ParseMultipartForm(maxPictureBytes); err != nil {
		c.logger.Warn("parse material picture multipart form", "error", err)
		respond(c.logger, w, nil, domain.ErrInvalidInput, http.StatusOK)
		return
	}
	file, header, err := r.FormFile("picture")
	if err != nil {
		c.logger.Warn("read material picture form file", "error", err)
		respond(c.logger, w, nil, domain.ErrInvalidInput, http.StatusOK)
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxPictureBytes+1))
	if err != nil {
		c.logger.Warn("read material picture bytes", "error", err)
		respond(c.logger, w, nil, domain.ErrInvalidInput, http.StatusOK)
		return
	}
	mime := http.DetectContentType(data)
	if mime == "application/octet-stream" && header != nil {
		mime = header.Header.Get("Content-Type")
	}
	if err := c.service.SetMaterialPicture(r.Context(), r.PathValue("id"), data, mime); err != nil {
		c.logger.Warn("set material picture", "error", err, "mime", mime, "bytes", len(data))
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (c *MaterialController) deletePicture(w http.ResponseWriter, r *http.Request) {
	if err := c.service.DeleteMaterialPicture(r.Context(), r.PathValue("id")); err != nil {
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
