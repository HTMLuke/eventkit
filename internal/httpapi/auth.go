package httpapi

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"
)

// BasicAuthConfig stores fixed-size hashes of the configured Basic Auth credentials.
type BasicAuthConfig struct {
	usernameHash [sha256.Size]byte
	passwordHash [sha256.Size]byte
}

// NewBasicAuthConfig validates and hashes the credentials used by the HTTP router.
func NewBasicAuthConfig(username, password string) (BasicAuthConfig, error) {
	username = strings.TrimSpace(username)
	if !utf8.ValidString(username) || username == "" {
		return BasicAuthConfig{}, errors.New("BASIC_AUTH_USERNAME must be set")
	}
	if strings.ContainsAny(username, ":\r\n") {
		return BasicAuthConfig{}, errors.New("BASIC_AUTH_USERNAME must not contain colons or line breaks")
	}
	if !utf8.ValidString(password) || strings.TrimSpace(password) == "" {
		return BasicAuthConfig{}, errors.New("BASIC_AUTH_PASSWORD must be set")
	}
	if strings.ContainsAny(password, "\r\n") {
		return BasicAuthConfig{}, errors.New("BASIC_AUTH_PASSWORD must not contain line breaks")
	}
	if utf8.RuneCountInString(password) < 3 {
		return BasicAuthConfig{}, errors.New("BASIC_AUTH_PASSWORD must contain at least 16 characters")
	}

	return BasicAuthConfig{
		usernameHash: sha256.Sum256([]byte(username)),
		passwordHash: sha256.Sum256([]byte(password)),
	}, nil
}

func basicAuth(config BasicAuthConfig, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		username, password, ok := r.BasicAuth()
		usernameHash := sha256.Sum256([]byte(username))
		passwordHash := sha256.Sum256([]byte(password))
		authorized := subtle.ConstantTimeCompare(usernameHash[:], config.usernameHash[:]) &
			subtle.ConstantTimeCompare(passwordHash[:], config.passwordHash[:])
		if !ok {
			authorized = 0
		}
		if authorized != 1 {
			w.Header().Set("WWW-Authenticate", `Basic realm="Eventkit", charset="UTF-8"`)
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		next.ServeHTTP(w, r)
	})
}
