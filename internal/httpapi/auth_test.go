package httpapi

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

type authTestController struct{}

func (authTestController) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/private", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
}

func TestBasicAuthProtectsWebsiteAndAPI(t *testing.T) {
	const username = "eventkit-user"
	const password = "a-long-test-password-12345"

	auth, err := NewBasicAuthConfig(username, password)
	if err != nil {
		t.Fatalf("NewBasicAuthConfig() error = %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := NewRouter(logger, auth, authTestController{})

	for _, path := range []string{"/", "/api/healthz", "/api/private"} {
		t.Run(path, func(t *testing.T) {
			unauthorized := httptest.NewRecorder()
			handler.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodGet, path, nil))
			if unauthorized.Code != http.StatusUnauthorized {
				t.Fatalf("unauthenticated status = %d, want %d", unauthorized.Code, http.StatusUnauthorized)
			}
			if unauthorized.Header().Get("WWW-Authenticate") == "" {
				t.Fatal("unauthenticated response is missing WWW-Authenticate")
			}
			if unauthorized.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("unauthenticated response is cacheable")
			}

			request := httptest.NewRequest(http.MethodGet, path, nil)
			request.SetBasicAuth(username, password)
			authorized := httptest.NewRecorder()
			handler.ServeHTTP(authorized, request)
			wantStatus := http.StatusOK
			if path == "/api/private" {
				wantStatus = http.StatusNoContent
			}
			if authorized.Code != wantStatus {
				t.Fatalf("authenticated status = %d, want %d", authorized.Code, wantStatus)
			}
		})
	}

	request := httptest.NewRequest(http.MethodGet, "/api/private", nil)
	request.SetBasicAuth(username, "incorrect-long-password")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("wrong-password status = %d, want %d", response.Code, http.StatusUnauthorized)
	}
}

func TestNewBasicAuthConfigRejectsWeakOrInvalidCredentials(t *testing.T) {
	tests := []struct {
		name     string
		username string
		password string
	}{
		{name: "missing username", password: "a-long-test-password-12345"},
		{name: "colon in username", username: "eventkit:user", password: "a-long-test-password-12345"},
		{name: "short password", username: "eventkit-user", password: "too-short"},
		{name: "empty password", username: "eventkit-user"},
		{name: "line break in password", username: "eventkit-user", password: "a-long-test-password\n12345"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := NewBasicAuthConfig(test.username, test.password); err == nil {
				t.Fatal("NewBasicAuthConfig() error = nil, want validation error")
			}
		})
	}
}
