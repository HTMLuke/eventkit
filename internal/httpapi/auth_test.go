package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"eventkit/internal/domain"
	"eventkit/internal/service"
	"github.com/go-webauthn/webauthn/protocol"
)

type authTestService struct{}

func (authTestService) EnsureInitialAdmin(context.Context, string, string) error { return nil }
func (authTestService) ResetInitialAdmin(context.Context, string, string) error  { return nil }
func (authTestService) Login(context.Context, string, string) (service.AuthSession, error) {
	return service.AuthSession{
		User:  domain.User{ID: "test-id", Username: "admin", Role: "admin"},
		Token: "session-token", CSRFToken: "csrf-token", ExpiresAt: time.Now().Add(time.Hour),
	}, nil
}
func (authTestService) Authenticate(_ context.Context, token string) (domain.User, string, error) {
	user := domain.User{
		ID: "test-id", Username: "test", Role: "user", TOTPEnabled: true, MFAVerified: true,
		MFAVerifiedRecently: true,
	}
	if token == "admin-session" {
		user.Role = "admin"
	} else if token == "setup-session" {
		user.MustChangePassword = true
		user.TOTPEnabled = false
		user.MFAVerified = false
	} else if token == "stale-session" {
		user.MFAVerifiedRecently = false
	} else if token != "session-token" {
		return domain.User{}, "", domain.ErrUnauthorized
	}
	return user, tokenHash("csrf-token"), nil
}
func (authTestService) Logout(context.Context, string) error { return nil }
func (authTestService) ChangeOwnPassword(context.Context, string, string, string, string) error {
	return nil
}
func (authTestService) Users(context.Context) ([]domain.User, error) {
	return []domain.User{}, nil
}
func (authTestService) CreateUser(_ context.Context, username, _, role, firstName, lastName string) (domain.User, error) {
	return domain.User{ID: "new-id", Username: username, Role: role, FirstName: firstName, LastName: lastName}, nil
}
func (authTestService) UpdateUser(_ context.Context, id, username, _, role, firstName, lastName string) (domain.User, error) {
	return domain.User{ID: id, Username: username, Role: role, FirstName: firstName, LastName: lastName}, nil
}
func (authTestService) BeginTOTPEnrollment(context.Context, string, string) (service.TOTPEnrollment, error) {
	return service.TOTPEnrollment{}, nil
}
func (authTestService) VerifyTOTP(context.Context, string, string, string) error { return nil }
func (authTestService) BeginPasskeyRegistration(context.Context, string, string) (*protocol.CredentialCreation, error) {
	return nil, nil
}
func (authTestService) FinishPasskeyRegistration(context.Context, string, string, *http.Request) error {
	return nil
}
func (authTestService) BeginPasskeyLogin(context.Context, string, string) (*protocol.CredentialAssertion, error) {
	return nil, nil
}
func (authTestService) FinishPasskeyLogin(context.Context, string, string, *http.Request) error {
	return nil
}
func (authTestService) Passkeys(context.Context, string) ([]service.Passkey, error) {
	return []service.Passkey{}, nil
}
func (authTestService) RenamePasskey(context.Context, string, string, string, string) error {
	return nil
}
func (authTestService) DisableTOTP(context.Context, string, string) error { return nil }
func (authTestService) DeletePasskey(context.Context, string, string, string) error {
	return nil
}

type authTestController struct{}

func (authTestController) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/private", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /api/private", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
}

func TestSessionAuthProtectsAPIsAndAllowsLoginSite(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := NewRouter(logger, authTestService{}, false, authTestController{})

	for _, path := range []string{"/login.html", "/api/healthz"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusOK {
			t.Fatalf("public %s status = %d, want %d", path, response.Code, http.StatusOK)
		}
		if path == "/login.html" {
			if !strings.Contains(response.Body.String(), `id="login-form"`) || strings.Contains(response.Body.String(), `id="app-shell"`) {
				t.Fatal("login page must contain only the login form, not the workspace")
			}
		}
	}

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))
	if response.Code != http.StatusSeeOther || response.Header().Get("Location") != "/login.html" {
		t.Fatalf("unauthenticated workspace response = %d Location:%q, want redirect to login", response.Code, response.Header().Get("Location"))
	}

	request := httptest.NewRequest(http.MethodGet, "/account-security.html", nil)
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "setup-session"})
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusSeeOther || response.Header().Get("Location") != "/" {
		t.Fatalf("legacy security page response = %d Location:%q, want redirect to workspace", response.Code, response.Header().Get("Location"))
	}

	request = httptest.NewRequest(http.MethodGet, "/", nil)
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "setup-session"})
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK ||
		!strings.Contains(response.Body.String(), `id="security-modal-root"`) ||
		!strings.Contains(response.Body.String(), `id="app-shell" class="app-shell" hidden`) {
		t.Fatalf("setup user workspace response = %d, want hidden workspace shell and modal root", response.Code)
	}

	request = httptest.NewRequest(http.MethodGet, "/", nil)
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "session-token"})
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `class="app-shell"`) || strings.Contains(response.Body.String(), `id="login-form"`) {
		t.Fatalf("authenticated workspace response = %d; body does not contain only workspace document", response.Code)
	}

	unauthorized := httptest.NewRecorder()
	handler.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodGet, "/api/private", nil))
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated API status = %d, want %d", unauthorized.Code, http.StatusUnauthorized)
	}
	if unauthorized.Header().Get("WWW-Authenticate") != "" {
		t.Fatal("session authentication unexpectedly requested HTTP Basic Auth")
	}
	if unauthorized.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("unauthenticated API response is cacheable")
	}

	request = httptest.NewRequest(http.MethodGet, "/api/private", nil)
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "setup-session"})
	request.AddCookie(&http.Cookie{Name: csrfCookieName, Value: "csrf-token"})
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("pre-MFA API status = %d, want %d", response.Code, http.StatusForbidden)
	}

	request = httptest.NewRequest(http.MethodGet, "/api/auth/passkeys", nil)
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "stale-session"})
	request.AddCookie(&http.Cookie{Name: csrfCookieName, Value: "csrf-token"})
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden ||
		!strings.Contains(response.Body.String(), "verify your second factor again") {
		t.Fatalf("stale MFA passkey-list response = %d %q, want step-up challenge", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodGet, "/api/auth/passkeys", nil)
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "session-token"})
	request.AddCookie(&http.Cookie{Name: csrfCookieName, Value: "csrf-token"})
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("recently verified passkey-list status = %d, want %d", response.Code, http.StatusOK)
	}

	request = httptest.NewRequest(http.MethodPatch, "/api/auth/passkeys/aWQ", strings.NewReader(`{"label":"phone"}`))
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "stale-session"})
	request.AddCookie(&http.Cookie{Name: csrfCookieName, Value: "csrf-token"})
	request.Header.Set(csrfHeaderName, "csrf-token")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden ||
		!strings.Contains(response.Body.String(), "verify your second factor again") {
		t.Fatalf("stale MFA passkey rename status = %d %q, want step-up challenge", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodPatch, "/api/auth/passkeys/aWQ", strings.NewReader(`{"label":"phone"}`))
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "session-token"})
	request.AddCookie(&http.Cookie{Name: csrfCookieName, Value: "csrf-token"})
	request.Header.Set(csrfHeaderName, "csrf-token")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatalf("recently verified passkey rename status = %d, want %d: %s", response.Code, http.StatusNoContent, response.Body.String())
	}

	request = authenticatedRequest(http.MethodGet, "/api/private", false)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatalf("authenticated GET status = %d, want %d", response.Code, http.StatusNoContent)
	}

	request = httptest.NewRequest(http.MethodPost, "/api/private", nil)
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "session-token"})
	request.AddCookie(&http.Cookie{Name: csrfCookieName, Value: "csrf-token"})
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("POST without CSRF token status = %d, want %d", response.Code, http.StatusForbidden)
	}

	request = authenticatedRequest(http.MethodPost, "/api/private", true)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatalf("authenticated POST status = %d, want %d", response.Code, http.StatusNoContent)
	}
}

func TestLoginSetsSecureHttpOnlySessionCookies(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := NewRouter(logger, authTestService{}, true)
	request := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"username":"admin","password":"not-real"}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("login status = %d, want %d: %s", response.Code, http.StatusOK, response.Body.String())
	}
	cookies := response.Result().Cookies()
	if len(cookies) != 2 {
		t.Fatalf("login cookies = %d, want 2", len(cookies))
	}
	for _, cookie := range cookies {
		if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode {
			t.Errorf("cookie %q security attributes = HttpOnly:%v Secure:%v SameSite:%v", cookie.Name, cookie.HttpOnly, cookie.Secure, cookie.SameSite)
		}
	}
	var body struct {
		User      domain.User `json:"user"`
		CSRFToken string      `json:"csrf_token"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.User.Role != "admin" || body.CSRFToken != "csrf-token" {
		t.Fatalf("login response = %+v", body)
	}
}

func TestUserManagementRequiresAdminRole(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := NewRouter(logger, authTestService{}, false)
	request := authenticatedRequest(http.MethodGet, "/api/users", false)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("normal-user user-list status = %d, want %d", response.Code, http.StatusForbidden)
	}
	request = httptest.NewRequest(http.MethodPost, "/api/users", strings.NewReader(`{"username":"new-user","password":"a-password-that-is-long-enough"}`))
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "session-token"})
	request.AddCookie(&http.Cookie{Name: csrfCookieName, Value: "csrf-token"})
	request.Header.Set(csrfHeaderName, "csrf-token")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("normal-user create status = %d, want %d", response.Code, http.StatusForbidden)
	}
	request = httptest.NewRequest(http.MethodPut, "/api/users/test-id", strings.NewReader(`{"username":"other-user","password":"","role":"admin"}`))
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "session-token"})
	request.AddCookie(&http.Cookie{Name: csrfCookieName, Value: "csrf-token"})
	request.Header.Set(csrfHeaderName, "csrf-token")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("normal-user update status = %d, want %d", response.Code, http.StatusForbidden)
	}

	request = httptest.NewRequest(http.MethodGet, "/api/users", nil)
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "admin-session"})
	request.AddCookie(&http.Cookie{Name: csrfCookieName, Value: "csrf-token"})
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("admin user-list status = %d, want %d", response.Code, http.StatusOK)
	}
	request = httptest.NewRequest(http.MethodPost, "/api/users", strings.NewReader(`{"username":"new-admin","password":"a-password-that-is-long-enough","role":"admin"}`))
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "admin-session"})
	request.AddCookie(&http.Cookie{Name: csrfCookieName, Value: "csrf-token"})
	request.Header.Set(csrfHeaderName, "csrf-token")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), `"role":"admin"`) {
		t.Fatalf("admin create status/body = %d %q, want 201 administrator", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodPut, "/api/users/test-id", strings.NewReader(`{"username":"updated-user","password":"","role":"user"}`))
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "admin-session"})
	request.AddCookie(&http.Cookie{Name: csrfCookieName, Value: "csrf-token"})
	request.Header.Set(csrfHeaderName, "csrf-token")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"role":"user"`) {
		t.Fatalf("admin update status/body = %d %q, want 200 normal user", response.Code, response.Body.String())
	}
}

func TestAuthRouteGateRequiresPasswordAndMFASetup(t *testing.T) {
	setupUser := domain.User{MustChangePassword: true}
	for _, path := range []string{
		"/api/auth/me", "/api/auth/logout", "/api/auth/password",
	} {
		if !authRouteAllowed(httptest.NewRequest(http.MethodPost, path, nil), setupUser) {
			t.Errorf("initial user route %s was blocked", path)
		}
	}
	for _, path := range []string{"/api/dashboard", "/api/auth/totp/setup"} {
		if authRouteAllowed(httptest.NewRequest(http.MethodPost, path, nil), setupUser) {
			t.Errorf("initial user route %s was allowed before password change", path)
		}
	}

	enrollmentUser := domain.User{TOTPEnabled: false, MFAVerified: false}
	if !authRouteAllowed(httptest.NewRequest(http.MethodPost, "/api/auth/totp/setup", nil), enrollmentUser) {
		t.Fatal("TOTP enrollment was blocked after password change")
	}
	if !authRouteAllowed(httptest.NewRequest(http.MethodPost, "/api/auth/totp/verify", nil), enrollmentUser) {
		t.Fatal("TOTP verification was blocked during enrollment")
	}
	if authRouteAllowed(httptest.NewRequest(http.MethodPost, "/api/dashboard", nil), enrollmentUser) {
		t.Fatal("business API was allowed before TOTP enrollment")
	}
	if !authRouteAllowed(httptest.NewRequest(http.MethodPost, "/api/auth/passkeys/register/begin", nil), enrollmentUser) {
		t.Fatal("passkey enrollment was blocked before MFA setup")
	}
	if authRouteAllowed(httptest.NewRequest(http.MethodPost, "/api/auth/passkeys/login/begin", nil), enrollmentUser) {
		t.Fatal("passkey login challenge was allowed without an enrolled passkey")
	}
	passkeyUser := domain.User{PasskeyEnabled: true}
	if authRouteAllowed(httptest.NewRequest(http.MethodPost, "/api/auth/passkeys/register/begin", nil), passkeyUser) {
		t.Fatal("an unverified passkey session was allowed to register another passkey")
	}
	if authRouteAllowed(httptest.NewRequest(http.MethodPost, "/api/auth/totp/setup", nil), passkeyUser) {
		t.Fatal("an unverified passkey session was allowed to enroll a replacement MFA factor")
	}
	if authRouteAllowed(httptest.NewRequest(http.MethodPost, "/api/dashboard", nil), passkeyUser) {
		t.Fatal("business API was allowed before passkey verification")
	}
	for _, path := range []string{"/api/auth/passkeys", "/api/auth/passkeys/aWQ", "/api/auth/totp"} {
		if authRouteAllowed(httptest.NewRequest(http.MethodDelete, path, nil), passkeyUser) {
			t.Errorf("factor management route %s was allowed before MFA verification", path)
		}
	}
	passkeyUser.MFAVerified = true
	passkeyUser.MFAVerifiedRecently = true
	if !authRouteAllowed(httptest.NewRequest(http.MethodPost, "/api/auth/passkeys/register/begin", nil), passkeyUser) {
		t.Fatal("a verified session was blocked from registering an additional passkey")
	}
	if !authRouteAllowed(httptest.NewRequest(http.MethodGet, "/api/auth/passkeys", nil), passkeyUser) {
		t.Fatal("a recently verified session was blocked from viewing passkeys")
	}
	if !authRouteAllowed(httptest.NewRequest(http.MethodPost, "/api/auth/passkeys/login/begin", nil), passkeyUser) {
		t.Fatal("passkey login challenge was blocked for an enrolled passkey user")
	}
	if !authRouteAllowed(httptest.NewRequest(http.MethodPost, "/api/dashboard", nil), passkeyUser) {
		t.Fatal("business API remained blocked after passkey verification")
	}
	if !authRouteAllowed(httptest.NewRequest(http.MethodDelete, "/api/auth/passkeys/aWQ", nil), passkeyUser) ||
		!authRouteAllowed(httptest.NewRequest(http.MethodDelete, "/api/auth/totp", nil), passkeyUser) {
		t.Fatal("verified session was blocked from managing MFA factors")
	}
	passkeyUser.MFAVerifiedRecently = false
	if authRouteAllowed(httptest.NewRequest(http.MethodPost, "/api/auth/passkeys/register/begin", nil), passkeyUser) ||
		authRouteAllowed(httptest.NewRequest(http.MethodDelete, "/api/auth/passkeys/aWQ", nil), passkeyUser) ||
		authRouteAllowed(httptest.NewRequest(http.MethodDelete, "/api/auth/totp", nil), passkeyUser) ||
		authRouteAllowed(httptest.NewRequest(http.MethodGet, "/api/auth/passkeys", nil), passkeyUser) {
		t.Fatal("session with stale MFA verification was allowed to manage factors")
	}
	if !mfaStepUpRequired(httptest.NewRequest(http.MethodGet, "/api/auth/passkeys", nil), passkeyUser) ||
		!mfaStepUpRequired(httptest.NewRequest(http.MethodDelete, "/api/auth/totp", nil), passkeyUser) ||
		mfaStepUpRequired(httptest.NewRequest(http.MethodPost, "/api/auth/totp/verify", nil), passkeyUser) {
		t.Fatal("fresh-MFA step-up error was not limited to security settings routes")
	}
}

func TestSecurityHeadersDisallowInlineScripts(t *testing.T) {
	handler := securityHeaders(false, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))
	policy := response.Header().Get("Content-Security-Policy")
	if !strings.Contains(policy, "script-src 'self'") || strings.Contains(policy, "script-src 'self' 'unsafe-inline'") {
		t.Fatalf("Content-Security-Policy script directive = %q; inline scripts must be disallowed", policy)
	}
}

func TestLoginLimiterEvictsLeastRecentlyUsedBucket(t *testing.T) {
	now := time.Now()
	limiter := newLoginLimiter(2)
	limiter.maxBuckets = 2
	limiter.buckets["oldest"] = loginBucket{
		count: 1, windowStart: now, lastSeen: now.Add(-2 * time.Minute),
	}
	limiter.buckets["recent"] = loginBucket{
		count: 1, windowStart: now, lastSeen: now.Add(-time.Minute),
	}

	if !limiter.allow("new") {
		t.Fatal("new key was rejected when the limiter reached capacity")
	}
	if _, exists := limiter.buckets["oldest"]; exists {
		t.Fatal("least recently used bucket was not evicted")
	}
	if len(limiter.buckets) != 2 {
		t.Fatalf("bucket count = %d, want capped at 2", len(limiter.buckets))
	}
}

func TestClientAddressNormalizesIPv6To64(t *testing.T) {
	addresses := []string{
		"[2001:db8:abcd:12::1]:1234",
		"[2001:db8:abcd:12:ffff::1]:5678",
	}
	first := clientAddress(&http.Request{RemoteAddr: addresses[0]})
	second := clientAddress(&http.Request{RemoteAddr: addresses[1]})
	if first != "2001:db8:abcd:12::/64" || second != first {
		t.Fatalf("normalized IPv6 addresses = %q and %q, want the same /64 prefix", first, second)
	}
	if got := clientAddress(&http.Request{RemoteAddr: "192.0.2.10:1234"}); got != "192.0.2.10" {
		t.Fatalf("normalized IPv4 address = %q, want 192.0.2.10", got)
	}
}

func TestLoginUsesPerUsernameLimiter(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	controller := NewAuthController(authTestService{}, logger, false)
	key := loginUsernameKey(" ADMIN ")
	controller.usernameLimiter.buckets[key] = loginBucket{
		count: loginUsernameMaxTries, windowStart: time.Now(), lastSeen: time.Now(),
	}
	request := httptest.NewRequest(http.MethodPost, "/api/auth/login",
		strings.NewReader(`{"username":"admin","password":"password"}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()

	controller.login(response, request)

	if response.Code != http.StatusTooManyRequests || response.Header().Get("Retry-After") != strconv.Itoa(loginRetrySecs) {
		t.Fatalf("rate-limited login response = %d, Retry-After %q", response.Code, response.Header().Get("Retry-After"))
	}
}

func TestChangePasswordUsesAttemptLimiterAndArgonSlots(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	newRequest := func() *http.Request {
		request := httptest.NewRequest(http.MethodPut, "/api/auth/password",
			strings.NewReader(`{"current_password":"current-password","new_password":"new-password-long"}`))
		request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "session-token"})
		ctx := context.WithValue(request.Context(), userContextKey, domain.User{ID: "test-user"})
		return request.WithContext(ctx)
	}

	t.Run("attempt limit", func(t *testing.T) {
		controller := NewAuthController(authTestService{}, logger, false)
		controller.mfaLimiter.buckets["test-user"] = loginBucket{
			count: loginMaxTries, windowStart: time.Now(), lastSeen: time.Now(),
		}
		response := httptest.NewRecorder()
		controller.changePassword(response, newRequest())
		if response.Code != http.StatusTooManyRequests {
			t.Fatalf("password-change response = %d, want %d", response.Code, http.StatusTooManyRequests)
		}
	})

	t.Run("argon slot limit", func(t *testing.T) {
		controller := NewAuthController(authTestService{}, logger, false)
		for i := 0; i < cap(controller.loginSlots); i++ {
			controller.loginSlots <- struct{}{}
		}
		response := httptest.NewRecorder()
		controller.changePassword(response, newRequest())
		if response.Code != http.StatusTooManyRequests {
			t.Fatalf("password-change response = %d, want %d", response.Code, http.StatusTooManyRequests)
		}
	})
}

func authenticatedRequest(method, path string, csrfHeader bool) *http.Request {
	request := httptest.NewRequest(method, path, nil)
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "session-token"})
	request.AddCookie(&http.Cookie{Name: csrfCookieName, Value: "csrf-token"})
	if csrfHeader {
		request.Header.Set(csrfHeaderName, "csrf-token")
	}
	return request
}
