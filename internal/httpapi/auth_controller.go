package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"eventkit/internal/domain"
	"eventkit/internal/service"
)

const (
	loginWindow           = 15 * time.Minute
	loginMaxTries         = 10
	loginUsernameMaxTries = 20
	loginMaxBuckets       = 2048
	loginRetrySecs        = 900
)

type loginBucket struct {
	count       int
	windowStart time.Time
	lastSeen    time.Time
}

type AuthController struct {
	service         service.AuthService
	logger          *slog.Logger
	cookieSecure    bool
	limiter         *loginLimiter
	usernameLimiter *loginLimiter
	mfaLimiter      *loginLimiter
	loginSlots      chan struct{}
}

func NewAuthController(app service.AuthService, logger *slog.Logger, cookieSecure bool) *AuthController {
	return &AuthController{
		service: app, logger: logger, cookieSecure: cookieSecure,
		limiter:         newLoginLimiter(loginMaxTries),
		usernameLimiter: newLoginLimiter(loginUsernameMaxTries),
		mfaLimiter:      newLoginLimiter(loginMaxTries),
		loginSlots:      make(chan struct{}, 4),
	}
}

func (c *AuthController) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/auth/login", c.login)
	mux.HandleFunc("GET /api/auth/me", c.me)
	mux.HandleFunc("POST /api/auth/logout", c.logout)
	mux.HandleFunc("PUT /api/auth/password", c.changePassword)
	mux.HandleFunc("POST /api/auth/totp/setup", c.setupTOTP)
	mux.HandleFunc("POST /api/auth/totp/verify", c.verifyTOTP)
	mux.HandleFunc("DELETE /api/auth/totp", c.disableTOTP)
	mux.HandleFunc("GET /api/auth/passkeys", c.listPasskeys)
	mux.HandleFunc("DELETE /api/auth/passkeys/{id}", c.deletePasskey)
	mux.HandleFunc("PATCH /api/auth/passkeys/{id}", c.renamePasskey)
	mux.HandleFunc("POST /api/auth/passkeys/register/begin", c.beginPasskeyRegistration)
	mux.HandleFunc("POST /api/auth/passkeys/register/finish", c.finishPasskeyRegistration)
	mux.HandleFunc("POST /api/auth/passkeys/login/begin", c.beginPasskeyLogin)
	mux.HandleFunc("POST /api/auth/passkeys/login/finish", c.finishPasskeyLogin)
	mux.HandleFunc("GET /api/users", c.listUsers)
	mux.HandleFunc("POST /api/users", c.createUser)
	mux.HandleFunc("PUT /api/users/{id}", c.updateUser)
}

func (c *AuthController) changePassword(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var input struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
		return
	}
	userID := currentUser(r).ID
	if !c.mfaLimiter.allow(userID) {
		w.Header().Set("Retry-After", strconv.Itoa(loginRetrySecs))
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "too many password attempts; try again later"})
		return
	}
	select {
	case c.loginSlots <- struct{}{}:
		defer func() { <-c.loginSlots }()
	default:
		w.Header().Set("Retry-After", "5")
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "authentication service is busy; try again shortly"})
		return
	}
	if err := c.service.ChangeOwnPassword(r.Context(), userID, input.CurrentPassword, input.NewPassword, cookie.Value); err != nil {
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	c.mfaLimiter.reset(userID)
	w.WriteHeader(http.StatusNoContent)
}

func (c *AuthController) setupTOTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
		return
	}
	setup, err := c.service.BeginTOTPEnrollment(r.Context(), currentUser(r).ID, cookie.Value)
	if err != nil {
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	writeJSON(w, http.StatusOK, setup)
}

func (c *AuthController) verifyTOTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	userID := currentUser(r).ID
	if !c.mfaLimiter.allow(userID) {
		w.Header().Set("Retry-After", strconv.Itoa(loginRetrySecs))
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "too many two-factor attempts; try again later"})
		return
	}
	var input struct {
		Code string `json:"code"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
		return
	}
	if err := c.service.VerifyTOTP(r.Context(), userID, cookie.Value, input.Code); err != nil {
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	c.mfaLimiter.reset(userID)
	w.WriteHeader(http.StatusNoContent)
}

func (c *AuthController) disableTOTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
		return
	}
	if err := c.service.DisableTOTP(r.Context(), currentUser(r).ID, cookie.Value); err != nil {
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (c *AuthController) listPasskeys(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	passkeys, err := c.service.Passkeys(r.Context(), currentUser(r).ID)
	respond(c.logger, w, passkeys, err, http.StatusOK)
}

func (c *AuthController) deletePasskey(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
		return
	}
	if err := c.service.DeletePasskey(r.Context(), currentUser(r).ID, cookie.Value, r.PathValue("id")); err != nil {
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (c *AuthController) renamePasskey(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var input struct {
		Label string `json:"label"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
		return
	}
	if err := c.service.RenamePasskey(r.Context(), currentUser(r).ID, cookie.Value, r.PathValue("id"), input.Label); err != nil {
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (c *AuthController) beginPasskeyRegistration(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
		return
	}
	options, err := c.service.BeginPasskeyRegistration(r.Context(), currentUser(r).ID, cookie.Value)
	if err != nil {
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	writeJSON(w, http.StatusOK, options)
}

func (c *AuthController) finishPasskeyRegistration(w http.ResponseWriter, r *http.Request) {
	c.finishPasskeyCeremony(w, r, true)
}

func (c *AuthController) beginPasskeyLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
		return
	}
	options, err := c.service.BeginPasskeyLogin(r.Context(), currentUser(r).ID, cookie.Value)
	if err != nil {
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	writeJSON(w, http.StatusOK, options)
}

func (c *AuthController) finishPasskeyLogin(w http.ResponseWriter, r *http.Request) {
	c.finishPasskeyCeremony(w, r, false)
}

func (c *AuthController) finishPasskeyCeremony(w http.ResponseWriter, r *http.Request, registration bool) {
	w.Header().Set("Cache-Control", "no-store")
	if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "content type must be application/json"})
		return
	}
	userID := currentUser(r).ID
	if !c.mfaLimiter.allow(userID) {
		w.Header().Set("Retry-After", strconv.Itoa(loginRetrySecs))
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "too many two-factor attempts; try again later"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
		return
	}
	if registration {
		err = c.service.FinishPasskeyRegistration(r.Context(), userID, cookie.Value, r)
	} else {
		err = c.service.FinishPasskeyLogin(r.Context(), userID, cookie.Value, r)
	}
	if err != nil {
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	c.mfaLimiter.reset(userID)
	w.WriteHeader(http.StatusNoContent)
}

func (c *AuthController) login(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "content type must be application/json"})
		return
	}
	if !c.limiter.allow(clientAddress(r)) {
		w.Header().Set("Retry-After", strconv.Itoa(loginRetrySecs))
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "too many login attempts; try again later"})
		return
	}
	select {
	case c.loginSlots <- struct{}{}:
		defer func() { <-c.loginSlots }()
	default:
		w.Header().Set("Retry-After", "5")
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "login service is busy; try again shortly"})
		return
	}
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	usernameKey := loginUsernameKey(input.Username)
	if !c.usernameLimiter.allow(usernameKey) {
		w.Header().Set("Retry-After", strconv.Itoa(loginRetrySecs))
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "too many login attempts for this account; try again later"})
		return
	}
	session, err := c.service.Login(r.Context(), input.Username, input.Password)
	if err != nil {
		if errors.Is(err, domain.ErrUnauthorized) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid username or password"})
			return
		}
		respond(c.logger, w, nil, err, http.StatusOK)
		return
	}
	c.limiter.reset(clientAddress(r))
	c.usernameLimiter.reset(usernameKey)
	setAuthCookies(w, r, session.Token, session.CSRFToken, session.ExpiresAt, c.cookieSecure)
	writeJSON(w, http.StatusOK, map[string]any{
		"user": session.User, "csrf_token": session.CSRFToken,
	})
}

func (c *AuthController) me(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	csrfCookie, err := r.Cookie(csrfCookieName)
	if err != nil || !secureEqual(tokenHash(csrfCookie.Value), currentCSRFHash(r)) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user": currentUser(r), "csrf_token": csrfCookie.Value,
	})
}

func (c *AuthController) logout(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	clearAuthCookies(w, r, c.cookieSecure)
	cookie, err := r.Cookie(sessionCookieName)
	if err == nil {
		if err := c.service.Logout(r.Context(), cookie.Value); err != nil {
			respond(c.logger, w, nil, err, http.StatusOK)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func (c *AuthController) listUsers(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	users, err := c.service.Users(r.Context())
	respond(c.logger, w, users, err, http.StatusOK)
}

func (c *AuthController) createUser(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	var input struct {
		Username  string `json:"username"`
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
		Password  string `json:"password"`
		Role      string `json:"role"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	user, err := c.service.CreateUser(r.Context(), input.Username, input.Password, input.Role, input.FirstName, input.LastName)
	respond(c.logger, w, user, err, http.StatusCreated)
}

func (c *AuthController) updateUser(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	var input struct {
		Username  string `json:"username"`
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
		Password  string `json:"password"`
		Role      string `json:"role"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	user, err := c.service.UpdateUser(r.Context(), r.PathValue("id"), input.Username, input.Password, input.Role, input.FirstName, input.LastName)
	respond(c.logger, w, user, err, http.StatusOK)
}

func requireAdmin(w http.ResponseWriter, r *http.Request) bool {
	if currentUser(r).Role == "admin" {
		return true
	}
	writeJSON(w, http.StatusForbidden, map[string]string{"error": "administrator access required"})
	return false
}

func clientAddress(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = strings.Trim(host, "[]")
	}
	address, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	address = address.WithZone("").Unmap()
	if address.Is6() {
		return netip.PrefixFrom(address, 64).Masked().String()
	}
	return address.String()
}

func loginUsernameKey(username string) string {
	normalized := strings.ToLower(strings.TrimSpace(username))
	digest := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(digest[:])
}

type loginLimiter struct {
	mu         sync.Mutex
	buckets    map[string]loginBucket
	maxTries   int
	maxBuckets int
}

func newLoginLimiter(maxTries int) *loginLimiter {
	return &loginLimiter{
		buckets: make(map[string]loginBucket), maxTries: maxTries, maxBuckets: loginMaxBuckets,
	}
}

func (l *loginLimiter) allow(key string) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.buckets == nil {
		l.buckets = make(map[string]loginBucket)
	}
	maxBuckets := l.maxBuckets
	if maxBuckets <= 0 {
		maxBuckets = loginMaxBuckets
	}
	maxTries := l.maxTries
	if maxTries <= 0 {
		maxTries = loginMaxTries
	}
	if len(l.buckets) >= maxBuckets {
		for address, bucket := range l.buckets {
			if now.Sub(bucket.windowStart) >= loginWindow {
				delete(l.buckets, address)
			}
		}
		if _, exists := l.buckets[key]; !exists && len(l.buckets) >= maxBuckets {
			oldestKey := ""
			var oldestSeen time.Time
			for bucketKey, bucket := range l.buckets {
				if oldestKey == "" || bucket.lastSeen.Before(oldestSeen) {
					oldestKey = bucketKey
					oldestSeen = bucket.lastSeen
				}
			}
			delete(l.buckets, oldestKey)
		}
	}
	bucket := l.buckets[key]
	if bucket.windowStart.IsZero() || now.Sub(bucket.windowStart) >= loginWindow {
		bucket = loginBucket{windowStart: now}
	}
	bucket.lastSeen = now
	if bucket.count >= maxTries {
		l.buckets[key] = bucket
		return false
	}
	bucket.count++
	l.buckets[key] = bucket
	return true
}

func (l *loginLimiter) reset(key string) {
	l.mu.Lock()
	delete(l.buckets, key)
	l.mu.Unlock()
}
