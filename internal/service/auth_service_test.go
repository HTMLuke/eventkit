package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"eventkit/internal/domain"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
)

func TestPasswordHashIsArgon2idAndVerifiesWithoutStoringPlaintext(t *testing.T) {
	const password = "a-strong-password-with-at-least-16-chars"
	encoded, err := hashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(encoded, "$argon2id$") {
		t.Fatalf("password hash = %q, want Argon2id encoding", encoded)
	}
	if strings.Contains(encoded, password) {
		t.Fatal("password hash contains the plaintext password")
	}
	matches, err := verifyPassword(encoded, password)
	if err != nil {
		t.Fatal(err)
	}
	if !matches {
		t.Fatal("correct password did not verify")
	}
	matches, err = verifyPassword(encoded, password+"!")
	if err != nil {
		t.Fatal(err)
	}
	if matches {
		t.Fatal("incorrect password verified")
	}
}

func TestPasswordAndUsernameValidation(t *testing.T) {
	for _, password := range []string{"short", strings.Repeat("x", 129)} {
		if err := validatePassword(password); err == nil {
			t.Errorf("validatePassword(%q) error = nil, want error", password)
		}
	}
	if err := validatePassword(strings.Repeat("x", 10)); err != nil {
		t.Fatalf("validatePassword() rejected valid password: %v", err)
	}
	if err := validatePassword(strings.Repeat("x", 9)); err == nil {
		t.Fatal("validatePassword() accepted a nine-character password")
	}

	username, err := normalizeUsername("Event.Admin_1")
	if err != nil {
		t.Fatalf("normalizeUsername() error = %v", err)
	}
	if username != "event.admin_1" {
		t.Fatalf("normalized username = %q", username)
	}
	for _, invalid := range []string{"ab", "bad name", "admin@example.com", strings.Repeat("a", 65)} {
		if _, err := normalizeUsername(invalid); err == nil {
			t.Errorf("normalizeUsername(%q) error = nil, want error", invalid)
		}
	}
}

func TestUserRoleAssignmentAndValidation(t *testing.T) {
	repo := newAuthRepoStub()
	auth, err := NewAuthService(repo, strings.Repeat("c", 64))
	if err != nil {
		t.Fatal(err)
	}

	created, err := auth.CreateUser(context.Background(), "new.admin", "a-strong-password", domain.RoleAdmin, "Ada", "Lovelace")
	if err != nil {
		t.Fatal(err)
	}
	if created.Role != domain.RoleAdmin {
		t.Fatalf("created role = %q, want %q", created.Role, domain.RoleAdmin)
	}

	updated, err := auth.UpdateUser(context.Background(), created.ID, "new.admin", "", domain.RoleUser, "Ada", "Lovelace")
	if err != nil {
		t.Fatal(err)
	}
	if updated.Role != domain.RoleUser {
		t.Fatalf("updated role = %q, want %q", updated.Role, domain.RoleUser)
	}

	if _, err := auth.CreateUser(context.Background(), "invalid.role", "a-strong-password", "owner", "", ""); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("invalid role create error = %v, want invalid input", err)
	}
	if _, err := auth.UpdateUser(context.Background(), created.ID, "new.admin", "", "owner", "", ""); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("invalid role update error = %v, want invalid input", err)
	}
}

func TestResetInitialAdminRestoresBootstrapLoginAndClearsFactors(t *testing.T) {
	repo := newAuthRepoStub()
	auth, err := NewAuthService(repo, strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.EnsureInitialAdmin(context.Background(), "first.admin", "initial-admin-password"); err != nil {
		t.Fatal(err)
	}
	user := repo.users["first.admin"]
	user.MustChangePassword = false
	user.TOTPEnabled = true
	user.PasskeyEnabled = true
	repo.users["first.admin"] = user
	repo.totp[user.ID] = []byte("encrypted-totp")
	repo.credentials[user.ID] = [][]byte{[]byte("encrypted-passkey")}
	repo.credentialIDs[user.ID] = [][]byte{[]byte("passkey-id")}
	repo.sessions["session-hash"] = authRepoSession{userID: user.ID, expires: time.Now().Add(time.Hour)}

	if err := auth.ResetInitialAdmin(context.Background(), "FIRST.ADMIN", "reset-admin-password"); err != nil {
		t.Fatal(err)
	}
	reset := repo.users["first.admin"]
	if !reset.MustChangePassword || reset.TOTPEnabled || reset.PasskeyEnabled {
		t.Fatalf("reset admin state = %+v, want password change and fresh factor setup", reset)
	}
	if len(repo.totp[user.ID]) != 0 || len(repo.credentials[user.ID]) != 0 || len(repo.credentialIDs[user.ID]) != 0 {
		t.Fatal("reset admin retained TOTP or passkey credentials")
	}
	if len(repo.sessions) != 0 {
		t.Fatal("reset admin retained active sessions")
	}
	matches, err := verifyPassword(repo.hashes[user.ID], "reset-admin-password")
	if err != nil || !matches {
		t.Fatalf("reset password verification = %v, error %v", matches, err)
	}
}

func TestFirstLoginMustChangePasswordAndEnrollTOTP(t *testing.T) {
	repo := &authRepoStub{
		users: make(map[string]domain.User), hashes: make(map[string]string),
		sessions: make(map[string]authRepoSession), lastStep: make(map[string]int64),
		totpFailed: make(map[string]int), totpBlocked: make(map[string]time.Time),
	}
	auth, err := NewAuthService(repo, strings.Repeat("b", 64))
	if err != nil {
		t.Fatal(err)
	}
	const initialPassword = "initial-admin-password"
	if err := auth.EnsureInitialAdmin(context.Background(), "first.admin", initialPassword); err != nil {
		t.Fatal(err)
	}
	session, err := auth.Login(context.Background(), "first.admin", initialPassword)
	if err != nil {
		t.Fatal(err)
	}
	user, _, err := auth.Authenticate(context.Background(), session.Token)
	if err != nil || !user.MustChangePassword || user.TOTPEnabled || user.MFAVerified {
		t.Fatalf("initial session user = %+v, error = %v", user, err)
	}

	const newPassword = "a-new-password"
	if err := auth.ChangeOwnPassword(context.Background(), user.ID, initialPassword, newPassword, session.Token); err != nil {
		t.Fatal(err)
	}
	user, _, err = auth.Authenticate(context.Background(), session.Token)
	if err != nil || user.MustChangePassword {
		t.Fatalf("user after password change = %+v, error = %v", user, err)
	}

	enrollment, err := auth.BeginTOTPEnrollment(context.Background(), user.ID, session.Token)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(enrollment.Provisioning, "otpauth://totp/") || !strings.HasPrefix(enrollment.QRCodeDataURL, "data:image/png;base64,") {
		t.Fatalf("TOTP enrollment payload = %+v", enrollment)
	}
	encrypted := repo.totp[user.ID]
	if strings.Contains(string(encrypted), enrollment.Secret) {
		t.Fatal("TOTP secret was stored without encryption")
	}
	code, err := totp.GenerateCodeCustom(enrollment.Secret, time.Now(), totp.ValidateOpts{
		Period: 30, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.VerifyTOTP(context.Background(), user.ID, session.Token, code); err != nil {
		t.Fatal(err)
	}
	user, _, err = auth.Authenticate(context.Background(), session.Token)
	if err != nil || user.MustChangePassword || !user.TOTPEnabled || !user.MFAVerified {
		t.Fatalf("user after MFA enrollment = %+v, error = %v", user, err)
	}
	if err := auth.VerifyTOTP(context.Background(), user.ID, session.Token, code); err == nil {
		t.Fatal("replayed TOTP code was accepted")
	}
	secondSession, err := auth.Login(context.Background(), "first.admin", newPassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := auth.BeginPasskeyRegistration(context.Background(), user.ID, secondSession.Token); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("unverified session added a second factor, error = %v", err)
	}
	if _, err := auth.BeginPasskeyRegistration(context.Background(), user.ID, session.Token); err != nil {
		t.Fatalf("verified session could not add a passkey: %v", err)
	}
}

func TestPasskeyRegistrationStoresSessionBoundChallenge(t *testing.T) {
	repo := newAuthRepoStub()
	auth, err := NewAuthService(repo, strings.Repeat("c", 64))
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.EnsureInitialAdmin(context.Background(), "first.admin", "initial-admin-password"); err != nil {
		t.Fatal(err)
	}
	session, err := auth.Login(context.Background(), "first.admin", "initial-admin-password")
	if err != nil {
		t.Fatal(err)
	}
	user, _, err := auth.Authenticate(context.Background(), session.Token)
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.ChangeOwnPassword(context.Background(), user.ID, "initial-admin-password", "changed-password", session.Token); err != nil {
		t.Fatal(err)
	}

	options, err := auth.BeginPasskeyRegistration(context.Background(), user.ID, session.Token)
	if err != nil {
		t.Fatal(err)
	}
	if options.Response.RelyingParty.ID != "localhost" || len(options.Response.Challenge) == 0 {
		t.Fatalf("registration options did not include expected RP and challenge: %+v", options)
	}
	selection := options.Response.AuthenticatorSelection
	if selection.AuthenticatorAttachment != "" ||
		selection.RequireResidentKey == nil || !*selection.RequireResidentKey ||
		selection.ResidentKey != protocol.ResidentKeyRequirementRequired ||
		selection.UserVerification != protocol.VerificationRequired {
		t.Fatalf("registration authenticator selection = %+v; want platform and roaming options with discoverable credentials and user verification", selection)
	}
	ceremony, exists := repo.ceremonies[tokenDigest(session.Token)+"|registration"]
	if !exists || ceremony.userID != user.ID {
		t.Fatalf("registration challenge was not bound to current user session: %+v", ceremony)
	}
	if !ceremony.expires.After(time.Now()) {
		t.Fatalf("registration challenge expiry = %v, want a future time", ceremony.expires)
	}
	if _, exists := repo.ceremonies[session.Token+"|registration"]; exists {
		t.Fatal("raw session token was used as ceremony storage key")
	}
}

func TestPasskeyLoginChallengeHasServerExpiry(t *testing.T) {
	const userID = "123e4567-e89b-12d3-a456-426614174000"
	const sessionToken = "login-session-token"
	repo := newAuthRepoStub()
	repo.users["first.admin"] = domain.User{
		ID: userID, Username: "first.admin", Role: "admin", PasskeyEnabled: true,
	}
	auth, err := NewAuthService(repo, strings.Repeat("c", 64))
	if err != nil {
		t.Fatal(err)
	}
	credential := &webauthn.Credential{ID: []byte("passkey-id"), PublicKey: []byte("public-key")}
	encrypted, err := auth.(*authService).encryptWebAuthnCredential(credential)
	if err != nil {
		t.Fatal(err)
	}
	repo.credentials[userID] = [][]byte{encrypted}

	if _, err := auth.BeginPasskeyLogin(context.Background(), userID, sessionToken); err != nil {
		t.Fatal(err)
	}
	ceremony, exists := repo.ceremonies[tokenDigest(sessionToken)+"|login"]
	if !exists || ceremony.userID != userID {
		t.Fatalf("login challenge was not stored: %+v", ceremony)
	}
	if !ceremony.expires.After(time.Now()) {
		t.Fatalf("login challenge expiry = %v, want a future time", ceremony.expires)
	}
}

func TestPasskeyCredentialEncryptionProtectsStoredCredential(t *testing.T) {
	auth, err := NewAuthService(newAuthRepoStub(), strings.Repeat("d", 64))
	if err != nil {
		t.Fatal(err)
	}
	credential := &webauthn.Credential{
		ID:        []byte("credential-id"),
		PublicKey: []byte("public-key-marker"),
	}
	encrypted, err := auth.(*authService).encryptWebAuthnCredential(credential)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encrypted), "public-key-marker") || len(encrypted) == 0 {
		t.Fatal("credential was not encrypted at rest")
	}
	plain, err := auth.(*authService).decryptWebAuthnCredential(encrypted)
	if err != nil {
		t.Fatal(err)
	}
	var decoded webauthn.Credential
	if err := json.Unmarshal(plain, &decoded); err != nil {
		t.Fatal(err)
	}
	if string(decoded.ID) != string(credential.ID) || string(decoded.PublicKey) != string(credential.PublicKey) {
		t.Fatalf("decrypted credential = %+v, want original credential", decoded)
	}
}

func TestMFAFactorRemovalRequiresVerifiedSessionAndPreservesOneFactor(t *testing.T) {
	const userID = "123e4567-e89b-12d3-a456-426614174000"
	const verifiedToken = "verified-session-token"
	const unverifiedToken = "unverified-session-token"
	repo := newAuthRepoStub()
	repo.users["first.admin"] = domain.User{
		ID: userID, Username: "first.admin", Role: "admin", TOTPEnabled: true, PasskeyEnabled: true,
	}
	repo.sessions[tokenDigest(verifiedToken)] = authRepoSession{
		userID: userID, expires: time.Now().Add(time.Hour), mfaVerified: true, mfaVerifiedAt: time.Now(),
	}
	repo.sessions[tokenDigest(unverifiedToken)] = authRepoSession{
		userID: userID, expires: time.Now().Add(time.Hour), mfaVerified: false,
	}
	const staleToken = "stale-session-token"
	repo.sessions[tokenDigest(staleToken)] = authRepoSession{
		userID: userID, expires: time.Now().Add(time.Hour), mfaVerified: true,
		mfaVerifiedAt: time.Now().Add(-domain.MFAReauthenticationWindow - time.Second),
	}
	repo.credentialIDs[userID] = [][]byte{[]byte("passkey-id")}
	auth, err := NewAuthService(repo, strings.Repeat("e", 64))
	if err != nil {
		t.Fatal(err)
	}
	passkeyID := base64.RawURLEncoding.EncodeToString([]byte("passkey-id"))
	if err := auth.DeletePasskey(context.Background(), userID, unverifiedToken, passkeyID); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("unverified session could remove a passkey: %v", err)
	}
	if err := auth.DeletePasskey(context.Background(), userID, staleToken, passkeyID); !errors.Is(err, domain.ErrMFAReauthenticationRequired) {
		t.Fatalf("stale MFA verification could remove a passkey: %v", err)
	}
	if err := auth.DeletePasskey(context.Background(), userID, verifiedToken, passkeyID); err != nil {
		t.Fatalf("verified session could not remove a passkey while TOTP remains: %v", err)
	}
	if err := auth.DisableTOTP(context.Background(), userID, verifiedToken); !errors.Is(err, domain.ErrMFAFactorRequired) {
		t.Fatalf("last remaining MFA factor removal error = %v, want factor-required conflict", err)
	}
	user := repo.users["first.admin"]
	if !user.TOTPEnabled || user.PasskeyEnabled {
		t.Fatalf("user factor state after passkey removal = %+v, want TOTP only", user)
	}
	if _, exists := repo.sessions[tokenDigest(unverifiedToken)]; exists {
		t.Fatal("removing a factor did not revoke the user's other sessions")
	}
}

func TestPasskeyListingReturnsOnlyCredentialIdentifiers(t *testing.T) {
	const userID = "123e4567-e89b-12d3-a456-426614174000"
	repo := newAuthRepoStub()
	repo.users["first.admin"] = domain.User{ID: userID, Username: "first.admin", Role: "admin", PasskeyEnabled: true}
	auth, err := NewAuthService(repo, strings.Repeat("f", 64))
	if err != nil {
		t.Fatal(err)
	}
	credential := &webauthn.Credential{ID: []byte("opaque-passkey-1234"), PublicKey: []byte("public-key")}
	encrypted, err := auth.(*authService).encryptWebAuthnCredential(credential)
	if err != nil {
		t.Fatal(err)
	}
	repo.credentials[userID] = [][]byte{encrypted}
	passkeys, err := auth.Passkeys(context.Background(), userID)
	if err != nil {
		t.Fatal(err)
	}
	wantID := base64.RawURLEncoding.EncodeToString(credential.ID)
	if len(passkeys) != 1 || passkeys[0].ID != wantID || !strings.Contains(passkeys[0].Label, wantID[len(wantID)-8:]) {
		t.Fatalf("passkey summaries = %+v, want identifier-only summary", passkeys)
	}
}

func TestPasskeyCanBeRenamed(t *testing.T) {
	const userID = "123e4567-e89b-12d3-a456-426614174000"
	const sessionToken = "verified-passkey-session"
	repo := newAuthRepoStub()
	repo.users["first.admin"] = domain.User{
		ID: userID, Username: "first.admin", Role: "admin", PasskeyEnabled: true,
	}
	repo.sessions[tokenDigest(sessionToken)] = authRepoSession{
		userID: userID, expires: time.Now().Add(time.Hour), mfaVerified: true, mfaVerifiedAt: time.Now(),
	}
	auth, err := NewAuthService(repo, strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	credential := &webauthn.Credential{ID: []byte("passkey-id"), PublicKey: []byte("public-key")}
	encrypted, err := auth.(*authService).encryptWebAuthnCredential(credential)
	if err != nil {
		t.Fatal(err)
	}
	repo.credentials[userID] = [][]byte{encrypted}
	repo.credentialIDs[userID] = [][]byte{credential.ID}

	encodedID := base64.RawURLEncoding.EncodeToString(credential.ID)
	if err := auth.RenamePasskey(context.Background(), userID, sessionToken, encodedID, "My Android phone"); err != nil {
		t.Fatal(err)
	}
	passkeys, err := auth.Passkeys(context.Background(), userID)
	if err != nil {
		t.Fatal(err)
	}
	if len(passkeys) != 1 || passkeys[0].Label != "My Android phone" {
		t.Fatalf("passkeys = %+v, want renamed passkey", passkeys)
	}
}

func TestPasswordHashRejectsExtremeParameters(t *testing.T) {
	if _, err := verifyPassword("$argon2id$v=19$m=4294967295,t=3,p=2$c2FsdHNhbHQ$YWJjZGVmZ2hpamtsbW5vcA", "password"); err == nil {
		t.Fatal("verifyPassword() error = nil for excessive memory cost")
	}
}

func TestBootstrapAndLoginStoreOnlyPasswordAndSessionHashes(t *testing.T) {
	repo := &authRepoStub{
		users: make(map[string]domain.User), hashes: make(map[string]string),
		sessions: make(map[string]authRepoSession), lastStep: make(map[string]int64),
		totpFailed: make(map[string]int), totpBlocked: make(map[string]time.Time),
	}
	auth, err := NewAuthService(repo, strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	const password = "bootstrap-password-with-at-least-16-chars"
	if err := auth.EnsureInitialAdmin(context.Background(), "Admin.User", password); err != nil {
		t.Fatal(err)
	}
	admin := repo.users["admin.user"]
	if admin.Role != "admin" || !strings.HasPrefix(repo.hashes[admin.ID], "$argon2id$") || strings.Contains(repo.hashes[admin.ID], password) {
		t.Fatalf("bootstrapped user/hash are not secure: user=%+v hash=%q", admin, repo.hashes[admin.ID])
	}

	session, err := auth.Login(context.Background(), "ADMIN.USER", password)
	if err != nil {
		t.Fatal(err)
	}
	stored, ok := repo.sessions[tokenDigest(session.Token)]
	if !ok || tokenDigest(session.Token) == session.Token || tokenDigest(session.CSRFToken) != stored.csrfHash {
		t.Fatal("session secrets were not stored as hashes")
	}
	user, csrfHash, err := auth.Authenticate(context.Background(), session.Token)
	if err != nil {
		t.Fatal(err)
	}
	if user.Role != "admin" || csrfHash != tokenDigest(session.CSRFToken) {
		t.Fatalf("authenticated session = user:%+v csrfHash:%q", user, csrfHash)
	}
	if err := auth.Logout(context.Background(), session.Token); err != nil {
		t.Fatal(err)
	}
	if _, _, err := auth.Authenticate(context.Background(), session.Token); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("Authenticate() after logout error = %v, want unauthorized", err)
	}
}

type authRepoSession struct {
	userID        string
	csrfHash      string
	expires       time.Time
	mfaVerified   bool
	mfaVerifiedAt time.Time
}

type authRepoStub struct {
	users            map[string]domain.User
	hashes           map[string]string
	sessions         map[string]authRepoSession
	totp             map[string][]byte
	credentials      map[string][][]byte
	credentialIDs    map[string][][]byte
	credentialLabels map[string]map[string]string
	ceremonies       map[string]authRepoCeremony
	lastStep         map[string]int64
	totpFailed       map[string]int
	totpBlocked      map[string]time.Time
}

type authRepoCeremony struct {
	userID  string
	data    []byte
	expires time.Time
}

func newAuthRepoStub() *authRepoStub {
	return &authRepoStub{
		users: make(map[string]domain.User), hashes: make(map[string]string),
		sessions: make(map[string]authRepoSession), totp: make(map[string][]byte),
		credentials: make(map[string][][]byte), credentialIDs: make(map[string][][]byte),
		credentialLabels: make(map[string]map[string]string),
		ceremonies:       make(map[string]authRepoCeremony),
		lastStep:         make(map[string]int64), totpFailed: make(map[string]int),
		totpBlocked: make(map[string]time.Time),
	}
}

func (s *authRepoStub) HasUsers(context.Context) (bool, error) {
	return len(s.users) > 0, nil
}

func (s *authRepoStub) CreateInitialAdmin(_ context.Context, username, hash string) error {
	if len(s.users) > 0 {
		return nil
	}
	user := domain.User{ID: "123e4567-e89b-12d3-a456-426614174000", Username: username, Role: "admin", CreatedAt: time.Now()}
	user.MustChangePassword = true
	s.users[username], s.hashes[user.ID] = user, hash
	return nil
}

func (s *authRepoStub) ResetInitialAdmin(_ context.Context, username, hash string) error {
	user, exists := s.users[username]
	if !exists || user.Role != "admin" {
		return domain.ErrNotFound
	}
	user.MustChangePassword = true
	user.TOTPEnabled = false
	user.PasskeyEnabled = false
	s.users[username] = user
	s.hashes[user.ID] = hash
	delete(s.totp, user.ID)
	delete(s.credentials, user.ID)
	delete(s.credentialIDs, user.ID)
	delete(s.credentialLabels, user.ID)
	for tokenHash, session := range s.sessions {
		if session.userID == user.ID {
			delete(s.sessions, tokenHash)
		}
	}
	return nil
}

func (s *authRepoStub) GetAuthUserByUsername(_ context.Context, username string) (domain.User, string, error) {
	user, exists := s.users[username]
	if !exists {
		return domain.User{}, "", domain.ErrUnauthorized
	}
	return user, s.hashes[user.ID], nil
}

func (s *authRepoStub) GetAuthUserByID(_ context.Context, id string) (domain.User, string, error) {
	for _, user := range s.users {
		if user.ID == id {
			return user, s.hashes[id], nil
		}
	}
	return domain.User{}, "", domain.ErrNotFound
}

func (s *authRepoStub) ListUsers(context.Context) ([]domain.User, error) {
	return nil, nil
}

func (s *authRepoStub) CreateUser(_ context.Context, username, hash, role, firstName, lastName string) (domain.User, error) {
	user := domain.User{ID: "123e4567-e89b-12d3-a456-426614174001", Username: username, Role: role, FirstName: firstName, LastName: lastName}
	s.users[username], s.hashes[user.ID] = user, hash
	return user, nil
}

func (s *authRepoStub) UpdateUser(_ context.Context, id, username, hash, role, firstName, lastName string) (domain.User, error) {
	return domain.User{ID: id, Username: username, Role: role, FirstName: firstName, LastName: lastName}, nil
}

func (s *authRepoStub) ChangePassword(_ context.Context, userID, hash, keepTokenHash string) error {
	s.hashes[userID] = hash
	for name, user := range s.users {
		if user.ID == userID {
			user.MustChangePassword = false
			s.users[name] = user
		}
	}
	for tokenHash, session := range s.sessions {
		if session.userID == userID && tokenHash != keepTokenHash {
			delete(s.sessions, tokenHash)
		}
	}
	return nil
}

func (s *authRepoStub) SetPendingTOTP(_ context.Context, userID string, secret []byte) error {
	if s.totp == nil {
		s.totp = make(map[string][]byte)
	}
	s.totp[userID] = append([]byte(nil), secret...)
	return nil
}

func (s *authRepoStub) GetTOTPSecret(_ context.Context, userID string) ([]byte, error) {
	secret, ok := s.totp[userID]
	if !ok {
		return nil, domain.ErrNotFound
	}
	return append([]byte(nil), secret...), nil
}

func (s *authRepoStub) TOTPAttemptAllowed(_ context.Context, userID string) (bool, error) {
	return !s.totpBlocked[userID].After(time.Now()), nil
}

func (s *authRepoStub) RecordTOTPFailure(_ context.Context, userID string) error {
	if s.totpBlocked[userID].Before(time.Now()) {
		s.totpFailed[userID] = 0
	}
	s.totpFailed[userID]++
	if s.totpFailed[userID] >= 10 {
		s.totpBlocked[userID] = time.Now().Add(15 * time.Minute)
	}
	return nil
}

func (s *authRepoStub) CompleteTOTPEnrollment(_ context.Context, userID, tokenHash string, step int64) error {
	user, session, ok := s.findSessionUser(userID, tokenHash)
	if !ok || step <= s.lastStep[userID] {
		return domain.ErrUnauthorized
	}
	user.TOTPEnabled = true
	user.MFAVerified = true
	s.updateUser(user)
	session.mfaVerified = true
	session.mfaVerifiedAt = time.Now()
	s.sessions[tokenHash] = session
	s.lastStep[userID] = step
	return nil
}

func (s *authRepoStub) VerifyTOTPSession(_ context.Context, userID, tokenHash string, step int64) error {
	user, session, ok := s.findSessionUser(userID, tokenHash)
	if !ok || step <= s.lastStep[userID] {
		return domain.ErrUnauthorized
	}
	user.MFAVerified = true
	s.updateUser(user)
	session.mfaVerified = true
	session.mfaVerifiedAt = time.Now()
	s.sessions[tokenHash] = session
	s.lastStep[userID] = step
	return nil
}

func (s *authRepoStub) ListWebAuthnCredentials(_ context.Context, userID string) ([][]byte, error) {
	return s.credentials[userID], nil
}

func (s *authRepoStub) ListWebAuthnCredentialLabels(_ context.Context, userID string) (map[string]string, error) {
	return s.credentialLabels[userID], nil
}

func (s *authRepoStub) RenameWebAuthnCredential(_ context.Context, userID string, credentialID []byte, label string) error {
	for _, id := range s.credentialIDs[userID] {
		if string(id) == string(credentialID) {
			if s.credentialLabels[userID] == nil {
				s.credentialLabels[userID] = make(map[string]string)
			}
			s.credentialLabels[userID][string(credentialID)] = label
			return nil
		}
	}
	return domain.ErrNotFound
}

func (s *authRepoStub) SaveWebAuthnCeremony(_ context.Context, tokenHash, userID, kind string, data []byte, expires time.Time) error {
	if s.ceremonies == nil {
		s.ceremonies = make(map[string]authRepoCeremony)
	}
	s.ceremonies[tokenHash+"|"+kind] = authRepoCeremony{userID: userID, data: append([]byte(nil), data...), expires: expires}
	return nil
}

func (s *authRepoStub) ConsumeWebAuthnCeremony(_ context.Context, tokenHash, kind string) (string, []byte, error) {
	key := tokenHash + "|" + kind
	ceremony, exists := s.ceremonies[key]
	delete(s.ceremonies, key)
	if !exists || !ceremony.expires.After(time.Now()) {
		return "", nil, domain.ErrInvalidPasskey
	}
	return ceremony.userID, ceremony.data, nil
}

func (s *authRepoStub) CompleteWebAuthnRegistration(_ context.Context, userID, tokenHash string, credentialID, encrypted []byte) error {
	user, session, ok := s.findSessionUser(userID, tokenHash)
	if !ok {
		return domain.ErrUnauthorized
	}
	user.PasskeyEnabled = true
	s.updateUser(user)
	s.credentials[userID] = append(s.credentials[userID], append([]byte(nil), encrypted...))
	s.credentialIDs[userID] = append(s.credentialIDs[userID], append([]byte(nil), credentialID...))
	session.mfaVerified = true
	session.mfaVerifiedAt = time.Now()
	s.sessions[tokenHash] = session
	return nil
}

func (s *authRepoStub) CompleteWebAuthnLogin(_ context.Context, userID, tokenHash string, credentialID, encrypted []byte) error {
	_, session, ok := s.findSessionUser(userID, tokenHash)
	if !ok {
		return domain.ErrUnauthorized
	}
	session.mfaVerified = true
	session.mfaVerifiedAt = time.Now()
	s.sessions[tokenHash] = session
	return nil
}

func (s *authRepoStub) DisableTOTP(_ context.Context, userID, tokenHash string) error {
	user, _, ok := s.findSessionUser(userID, tokenHash)
	if !ok {
		return domain.ErrUnauthorized
	}
	if len(s.credentialIDs[userID]) == 0 {
		return domain.ErrMFAFactorRequired
	}
	user.TOTPEnabled = false
	s.updateUser(user)
	delete(s.totp, userID)
	s.revokeOtherSessions(userID, tokenHash)
	return nil
}

func (s *authRepoStub) DeleteWebAuthnCredential(_ context.Context, userID, tokenHash string, credentialID []byte) error {
	user, _, ok := s.findSessionUser(userID, tokenHash)
	if !ok {
		return domain.ErrUnauthorized
	}
	if !user.TOTPEnabled && len(s.credentialIDs[userID]) <= 1 {
		return domain.ErrMFAFactorRequired
	}
	for i, id := range s.credentialIDs[userID] {
		if string(id) != string(credentialID) {
			continue
		}
		s.credentialIDs[userID] = append(s.credentialIDs[userID][:i], s.credentialIDs[userID][i+1:]...)
		if len(s.credentials[userID]) > i {
			s.credentials[userID] = append(s.credentials[userID][:i], s.credentials[userID][i+1:]...)
		}
		user.PasskeyEnabled = len(s.credentialIDs[userID]) > 0
		s.updateUser(user)
		s.revokeOtherSessions(userID, tokenHash)
		return nil
	}
	return domain.ErrNotFound
}

func (s *authRepoStub) revokeOtherSessions(userID, keepTokenHash string) {
	for tokenHash, session := range s.sessions {
		if session.userID == userID && tokenHash != keepTokenHash {
			delete(s.sessions, tokenHash)
		}
	}
}

func (s *authRepoStub) findSessionUser(userID, tokenHash string) (domain.User, authRepoSession, bool) {
	session, exists := s.sessions[tokenHash]
	if !exists || session.userID != userID || time.Now().After(session.expires) {
		return domain.User{}, authRepoSession{}, false
	}
	user, _, err := s.GetAuthUserByID(context.Background(), userID)
	return user, session, err == nil
}

func (s *authRepoStub) updateUser(updated domain.User) {
	for username, user := range s.users {
		if user.ID == updated.ID {
			s.users[username] = updated
		}
	}
}

func (s *authRepoStub) CreateSession(_ context.Context, tokenHash, csrfHash, userID string, expires time.Time) error {
	s.sessions[tokenHash] = authRepoSession{userID: userID, csrfHash: csrfHash, expires: expires}
	return nil
}

func (s *authRepoStub) GetSession(_ context.Context, tokenHash string) (domain.User, string, error) {
	session, exists := s.sessions[tokenHash]
	if !exists || time.Now().After(session.expires) {
		return domain.User{}, "", domain.ErrUnauthorized
	}
	user, _, err := s.GetAuthUserByID(context.Background(), session.userID)
	user.MFAVerified = session.mfaVerified
	user.MFAVerifiedRecently = session.mfaVerified &&
		time.Since(session.mfaVerifiedAt) <= domain.MFAReauthenticationWindow
	return user, session.csrfHash, err
}

func (s *authRepoStub) DeleteSession(_ context.Context, tokenHash string) error {
	delete(s.sessions, tokenHash)
	return nil
}

func (s *authRepoStub) DeleteSessionsForUser(context.Context, string) error { return nil }
func (s *authRepoStub) DeleteExpiredSessions(context.Context) error         { return nil }
