package httpapi

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"eventkit/internal/domain"
	"eventkit/internal/service"
)

const (
	sessionCookieName = "eventkit_session"
	csrfCookieName    = "eventkit_csrf"
	csrfHeaderName    = "X-CSRF-Token"
)

type authContextKey int

const (
	userContextKey authContextKey = iota
	csrfHashContextKey
)

func currentUser(r *http.Request) domain.User {
	user, _ := r.Context().Value(userContextKey).(domain.User)
	return user
}

func currentCSRFHash(r *http.Request) string {
	hash, _ := r.Context().Value(csrfHashContextKey).(string)
	return hash
}

func sessionAuth(auth service.AuthService, logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login.html" || r.URL.Path == "/login.js" || r.URL.Path == "/styles.css" {
			if r.URL.Path == "/login.html" {
				w.Header().Set("Cache-Control", "no-store")
			}
			next.ServeHTTP(w, r)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			if r.URL.Path == "/account-security.html" {
				http.Redirect(w, r, "/", http.StatusSeeOther)
				return
			}
			if r.URL.Path != "/" && r.URL.Path != "/index.html" {
				next.ServeHTTP(w, r)
				return
			}
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				next.ServeHTTP(w, r)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			cookie, err := r.Cookie(sessionCookieName)
			if err == nil {
				_, _, err = auth.Authenticate(r.Context(), cookie.Value)
			}
			if errors.Is(err, domain.ErrUnauthorized) || err == http.ErrNoCookie {
				http.Redirect(w, r, "/login.html", http.StatusSeeOther)
				return
			}
			if err != nil {
				logger.Error("authenticate workspace request", "error", err)
				http.Error(w, "Internal server error", http.StatusInternalServerError)
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		if r.URL.Path == "/api/healthz" || r.URL.Path == "/api/auth/login" {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		cookie, err := r.Cookie(sessionCookieName)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
			return
		}
		user, csrfHash, err := auth.Authenticate(r.Context(), cookie.Value)
		if err != nil {
			if !errors.Is(err, domain.ErrUnauthorized) {
				logger.Error("authenticate session", "error", err)
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "authentication failed"})
				return
			}
			clearAuthCookies(w, r, false)
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
			return
		}
		csrfCookie, err := r.Cookie(csrfCookieName)
		if err != nil || !secureEqual(tokenHash(csrfCookie.Value), csrfHash) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			headerToken := r.Header.Get(csrfHeaderName)
			if subtle.ConstantTimeCompare([]byte(headerToken), []byte(csrfCookie.Value)) != 1 {
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "invalid CSRF token"})
				return
			}
		}
		if !authRouteAllowed(r, user) {
			message := "complete password and two-factor setup to continue"
			if mfaStepUpRequired(r, user) {
				message = domain.ErrMFAReauthenticationRequired.Error()
			}
			writeJSON(w, http.StatusForbidden, map[string]string{"error": message})
			return
		}
		ctx := context.WithValue(r.Context(), userContextKey, user)
		ctx = context.WithValue(ctx, csrfHashContextKey, csrfHash)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func mfaStepUpRequired(r *http.Request, user domain.User) bool {
	factorManagement := r.Method == http.MethodGet && r.URL.Path == "/api/auth/passkeys"
	factorManagement = factorManagement || (r.Method == http.MethodDelete &&
		(r.URL.Path == "/api/auth/totp" || strings.HasPrefix(r.URL.Path, "/api/auth/passkeys/")))
	factorManagement = factorManagement || (r.Method == http.MethodPatch &&
		strings.HasPrefix(r.URL.Path, "/api/auth/passkeys/"))
	factorManagement = factorManagement ||
		(r.URL.Path == "/api/auth/totp/setup" && user.PasskeyEnabled && !user.TOTPEnabled) ||
		((r.URL.Path == "/api/auth/passkeys/register/begin" ||
			r.URL.Path == "/api/auth/passkeys/register/finish") &&
			(user.TOTPEnabled || user.PasskeyEnabled))
	return factorManagement && user.MFAVerified && !user.MFAVerifiedRecently
}

func authRouteAllowed(r *http.Request, user domain.User) bool {
	if (r.Method == http.MethodDelete &&
		(r.URL.Path == "/api/auth/totp" || strings.HasPrefix(r.URL.Path, "/api/auth/passkeys/"))) ||
		(r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/api/auth/passkeys/")) {
		return (user.TOTPEnabled || user.PasskeyEnabled) && user.MFAVerified &&
			user.MFAVerifiedRecently && !user.MustChangePassword
	}
	switch r.URL.Path {
	case "/api/auth/me", "/api/auth/logout":
		return true
	case "/api/auth/passkeys":
		return r.Method == http.MethodGet && (user.TOTPEnabled || user.PasskeyEnabled) &&
			user.MFAVerified && user.MFAVerifiedRecently && !user.MustChangePassword
	case "/api/auth/password":
		return user.MFAVerified || user.MustChangePassword
	case "/api/auth/totp/setup":
		return !user.MustChangePassword && !user.TOTPEnabled &&
			(!user.PasskeyEnabled || (user.MFAVerified && user.MFAVerifiedRecently))
	case "/api/auth/totp/verify":
		return !user.MustChangePassword || user.TOTPEnabled
	case "/api/auth/passkeys/register/begin", "/api/auth/passkeys/register/finish":
		return !user.MustChangePassword &&
			((!user.TOTPEnabled && !user.PasskeyEnabled) ||
				(user.MFAVerified && user.MFAVerifiedRecently))
	case "/api/auth/passkeys/login/begin", "/api/auth/passkeys/login/finish":
		return !user.MustChangePassword && user.PasskeyEnabled
	default:
		return (user.TOTPEnabled || user.PasskeyEnabled) && user.MFAVerified && !user.MustChangePassword
	}
}

func setAuthCookies(w http.ResponseWriter, r *http.Request, token, csrf string, expiresAt time.Time, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName, Value: token, Path: "/", Expires: expiresAt,
		MaxAge: int(time.Until(expiresAt).Seconds()), HttpOnly: true, Secure: secure || r.TLS != nil,
		SameSite: http.SameSiteStrictMode,
	})
	http.SetCookie(w, &http.Cookie{
		Name: csrfCookieName, Value: csrf, Path: "/", Expires: expiresAt,
		MaxAge: int(time.Until(expiresAt).Seconds()), HttpOnly: true, Secure: secure || r.TLS != nil,
		SameSite: http.SameSiteStrictMode,
	})
}

func clearAuthCookies(w http.ResponseWriter, r *http.Request, secure bool) {
	for _, name := range []string{sessionCookieName, csrfCookieName} {
		http.SetCookie(w, &http.Cookie{
			Name: name, Value: "", Path: "/", MaxAge: -1, HttpOnly: true,
			Secure: secure || r.TLS != nil, SameSite: http.SameSiteStrictMode,
		})
	}
}

func tokenHash(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}

func secureEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func securityHeaders(cookieSecure bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; object-src 'none'; base-uri 'self'; frame-ancestors 'none'; form-action 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'")
		if cookieSecure || r.TLS != nil {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}
