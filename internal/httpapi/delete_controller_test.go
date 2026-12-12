package httpapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"eventkit/internal/domain"
	"eventkit/internal/repository"
	"eventkit/internal/service"
)

type deleteTestRepository struct {
	repository.Store
	deleted string
	err     error
}

func (s *deleteTestRepository) DeleteMaterial(context.Context, string) error {
	s.deleted = "material"
	return s.err
}

func (s *deleteTestRepository) DeleteTag(context.Context, string) error {
	s.deleted = "tag"
	return s.err
}

func (s *deleteTestRepository) DeleteEvent(context.Context, string) error {
	s.deleted = "event"
	return s.err
}

func (s *deleteTestRepository) DeleteDocument(context.Context, string) error {
	s.deleted = "document"
	return s.err
}

func TestDeleteRoutes(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	auth, err := NewBasicAuthConfig("test-user", "a-long-test-password-12345")
	if err != nil {
		t.Fatalf("NewBasicAuthConfig() error = %v", err)
	}
	repo := &deleteTestRepository{}
	router := NewRouter(logger, auth,
		NewMaterialController(service.NewMaterialService(repo), logger),
		NewTagController(service.NewTagService(repo), logger),
		NewEventController(service.NewEventService(repo), logger),
		NewDocumentController(service.NewDocumentService(repo), logger, SellerConfig{}),
	)

	tests := []struct {
		path string
		want string
	}{
		{path: "/api/materials/material-id", want: "material"},
		{path: "/api/tags/tag-id", want: "tag"},
		{path: "/api/events/event-id", want: "event"},
		{path: "/api/documents/document-id", want: "document"},
	}

	for _, test := range tests {
		t.Run(test.want, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodDelete, test.path, nil)
			request.SetBasicAuth("test-user", "a-long-test-password-12345")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != http.StatusNoContent {
				t.Fatalf("DELETE status = %d, want %d", response.Code, http.StatusNoContent)
			}
			if repo.deleted != test.want {
				t.Fatalf("deleted resource = %q, want %q", repo.deleted, test.want)
			}
		})
	}

	repo.err = domain.ErrInUse
	request := httptest.NewRequest(http.MethodDelete, "/api/materials/material-id", nil)
	request.SetBasicAuth("test-user", "a-long-test-password-12345")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "packing list") {
		t.Fatalf("in-use material response = %d %q, want 409 with packing-list explanation", response.Code, response.Body.String())
	}

	repo.err = errors.New("unexpected repository error")
	request = httptest.NewRequest(http.MethodDelete, "/api/events/event-id", nil)
	request.SetBasicAuth("test-user", "a-long-test-password-12345")
	response = httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("unexpected error status = %d, want %d", response.Code, http.StatusInternalServerError)
	}
}
