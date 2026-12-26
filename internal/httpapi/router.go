package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"eventkit/internal/domain"
	"eventkit/internal/service"
)

type Controller interface {
	RegisterRoutes(*http.ServeMux)
}

func NewRouter(logger *slog.Logger, auth service.AuthService, cookieSecure bool, controllers ...Controller) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	NewAuthController(auth, logger, cookieSecure).RegisterRoutes(mux)
	for _, controller := range controllers {
		controller.RegisterRoutes(mux)
	}
	mux.Handle("/", assets())
	return requestLogging(logger, securityHeaders(cookieSecure, sessionAuth(auth, logger, mux)))
}

func respond(logger *slog.Logger, w http.ResponseWriter, result any, err error, successStatus int) {
	if err == nil {
		writeJSON(w, successStatus, result)
		return
	}
	var stockConflict *domain.StockConflictError
	if errors.As(err, &stockConflict) {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":     stockConflict.Error(),
			"conflicts": stockConflict.Conflicts,
		})
		return
	}
	if errors.Is(err, domain.ErrInvalidInput) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if errors.Is(err, domain.ErrInvalidTOTP) || errors.Is(err, domain.ErrInvalidCurrentPassword) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if errors.Is(err, domain.ErrInvalidPasskey) {
		if err != domain.ErrInvalidPasskey {
			logger.Warn("passkey ceremony rejected", "error", err)
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid or expired passkey challenge"})
		return
	}
	if errors.Is(err, domain.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "record not found"})
		return
	}
	if errors.Is(err, domain.ErrAlreadyExists) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "record already exists"})
		return
	}
	if errors.Is(err, domain.ErrConflict) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "not enough available stock for these dates"})
		return
	}
	if errors.Is(err, domain.ErrMFAFactorRequired) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "at least one second factor must remain enabled"})
		return
	}
	if errors.Is(err, domain.ErrLastAdmin) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	if errors.Is(err, domain.ErrMFAReauthenticationRequired) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}
	if errors.Is(err, domain.ErrInUse) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "material is still used by a packing list"})
		return
	}
	if errors.Is(err, domain.ErrUnauthorized) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid username or password"})
		return
	}
	logger.Error("request failed", "error", err)
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal server error"})
}

func decodeBody(w http.ResponseWriter, r *http.Request, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
		return false
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "request body must contain one JSON value"})
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		slog.Error("write JSON response", "error", err)
	}
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func requestLogging(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wrapped := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(wrapped, r)
		logger.Info("http request", "method", r.Method, "path", r.URL.Path, "status", wrapped.status, "remote_addr", r.RemoteAddr)
	})
}
