package service

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"eventkit/internal/domain"
	"eventkit/internal/repository"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/argon2"
)

const sessionLifetime = 12 * time.Hour
const (
	passwordMemory      = 64 * 1024
	passwordIterations  = 3
	passwordParallelism = 2
	passwordSaltBytes   = 16
	passwordHashBytes   = 32
)

var (
	usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9._-]{3,64}$`)
	userIDPattern   = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

type AuthSession struct {
	User      domain.User
	Token     string
	CSRFToken string
	ExpiresAt time.Time
}

type AuthService interface {
	EnsureInitialAdmin(context.Context, string, string) error
	ResetInitialAdmin(context.Context, string, string) error
	Login(context.Context, string, string) (AuthSession, error)
	Authenticate(context.Context, string) (domain.User, string, error)
	Logout(context.Context, string) error
	ChangeOwnPassword(context.Context, string, string, string, string) error
	Users(context.Context) ([]domain.User, error)
	CreateUser(ctx context.Context, username, password, role, firstName, lastName string) (domain.User, error)
	UpdateUser(ctx context.Context, id, username, password, role, firstName, lastName string) (domain.User, error)
	BeginTOTPEnrollment(context.Context, string, string) (TOTPEnrollment, error)
	VerifyTOTP(context.Context, string, string, string) error
	BeginPasskeyRegistration(context.Context, string, string) (*protocol.CredentialCreation, error)
	FinishPasskeyRegistration(context.Context, string, string, *http.Request) error
	BeginPasskeyLogin(context.Context, string, string) (*protocol.CredentialAssertion, error)
	FinishPasskeyLogin(context.Context, string, string, *http.Request) error
	Passkeys(context.Context, string) ([]Passkey, error)
	RenamePasskey(context.Context, string, string, string, string) error
	DisableTOTP(context.Context, string, string) error
	DeletePasskey(context.Context, string, string, string) error
}

type WebAuthnConfig struct {
	RPID      string
	RPOrigins []string
	RPName    string
}

type Passkey struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type TOTPEnrollment struct {
	Secret        string `json:"secret"`
	Provisioning  string `json:"provisioning_uri"`
	QRCodeDataURL string `json:"qr_code_data_url"`
}

type authService struct {
	repository    repository.UserRepository
	dummyHash     string
	encryptionKey []byte
	webAuthn      *webauthn.WebAuthn
}

func NewAuthService(repository repository.UserRepository, encryptionKey string, config ...WebAuthnConfig) (AuthService, error) {
	if len(config) > 1 {
		return nil, errors.New("only one WebAuthn configuration may be supplied")
	}
	key, err := hex.DecodeString(strings.TrimSpace(encryptionKey))
	if err != nil || len(key) != 32 {
		return nil, errors.New("AUTH_ENCRYPTION_KEY must be 64 hexadecimal characters (32 bytes)")
	}
	webAuthnConfig := WebAuthnConfig{
		RPID: "localhost", RPOrigins: []string{"http://localhost:8080", "http://localhost:8079"}, RPName: "Eventkit",
	}
	if len(config) > 0 {
		webAuthnConfig = config[0]
	}
	if strings.TrimSpace(webAuthnConfig.RPID) == "" || len(webAuthnConfig.RPOrigins) == 0 || strings.TrimSpace(webAuthnConfig.RPName) == "" {
		return nil, errors.New("WebAuthn RP ID, origins, and display name must be configured")
	}
	wa, err := webauthn.New(&webauthn.Config{
		RPID: webAuthnConfig.RPID, RPOrigins: webAuthnConfig.RPOrigins, RPDisplayName: webAuthnConfig.RPName,
		Timeouts: webauthn.TimeoutsConfig{
			Login:        webauthn.TimeoutConfig{Enforce: true},
			Registration: webauthn.TimeoutConfig{Enforce: true},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("configure WebAuthn: %w", err)
	}
	dummyHash, err := hashPassword("eventkit-invalid-login-timing-only")
	if err != nil {
		return nil, fmt.Errorf("initialize authentication: %w", err)
	}
	return &authService{repository: repository, dummyHash: dummyHash, encryptionKey: key, webAuthn: wa}, nil
}

func (s *authService) EnsureInitialAdmin(ctx context.Context, username, password string) error {
	hasUsers, err := s.repository.HasUsers(ctx)
	if err != nil {
		return fmt.Errorf("check initial admin: %w", err)
	}
	if hasUsers {
		return nil
	}
	username, err = normalizeUsername(username)
	if err != nil {
		return fmt.Errorf("configure initial admin username: %w", err)
	}
	if err := validatePassword(password); err != nil {
		return fmt.Errorf("configure initial admin password: %w", err)
	}
	passwordHash, err := hashPassword(password)
	if err != nil {
		return fmt.Errorf("hash initial admin password: %w", err)
	}
	if err := s.repository.CreateInitialAdmin(ctx, username, passwordHash); err != nil {
		return fmt.Errorf("create initial admin: %w", err)
	}
	return s.repository.DeleteExpiredSessions(ctx)
}

func (s *authService) ResetInitialAdmin(ctx context.Context, username, password string) error {
	username, err := normalizeUsername(username)
	if err != nil {
		return fmt.Errorf("configure initial admin username: %w", err)
	}
	if err := validatePassword(password); err != nil {
		return fmt.Errorf("configure initial admin password: %w", err)
	}
	passwordHash, err := hashPassword(password)
	if err != nil {
		return fmt.Errorf("hash initial admin password: %w", err)
	}
	return s.repository.ResetInitialAdmin(ctx, username, passwordHash)
}

func (s *authService) Login(ctx context.Context, username, password string) (AuthSession, error) {
	username, usernameErr := normalizeUsername(username)
	if !utf8.ValidString(password) || utf8.RuneCountInString(password) > 128 {
		password = ""
	}
	if usernameErr != nil {
		_, _ = verifyPassword(s.dummyHash, password)
		return AuthSession{}, domain.ErrUnauthorized
	}
	user, encodedPassword, err := s.repository.GetAuthUserByUsername(ctx, username)
	if errors.Is(err, domain.ErrUnauthorized) {
		_, _ = verifyPassword(s.dummyHash, password)
		return AuthSession{}, domain.ErrUnauthorized
	}
	if err != nil {
		return AuthSession{}, err
	}
	passwordMatches, err := verifyPassword(encodedPassword, password)
	if err != nil {
		return AuthSession{}, fmt.Errorf("verify stored password hash: %w", err)
	}
	if !passwordMatches {
		return AuthSession{}, domain.ErrUnauthorized
	}

	token, err := randomToken()
	if err != nil {
		return AuthSession{}, err
	}
	csrfToken, err := randomToken()
	if err != nil {
		return AuthSession{}, err
	}
	expiresAt := time.Now().Add(sessionLifetime)
	if err := s.repository.CreateSession(ctx, tokenDigest(token), tokenDigest(csrfToken), user.ID, expiresAt); err != nil {
		return AuthSession{}, err
	}
	return AuthSession{User: user, Token: token, CSRFToken: csrfToken, ExpiresAt: expiresAt}, nil
}

func (s *authService) Authenticate(ctx context.Context, token string) (domain.User, string, error) {
	if token == "" {
		return domain.User{}, "", domain.ErrUnauthorized
	}
	return s.repository.GetSession(ctx, tokenDigest(token))
}

func (s *authService) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return s.repository.DeleteSession(ctx, tokenDigest(token))
}

func (s *authService) ChangeOwnPassword(ctx context.Context, userID, currentPassword, newPassword, currentToken string) error {
	if !userIDPattern.MatchString(userID) || currentToken == "" {
		return domain.ErrInvalidInput
	}
	if !utf8.ValidString(currentPassword) || utf8.RuneCountInString(currentPassword) == 0 || utf8.RuneCountInString(currentPassword) > 128 {
		return domain.ErrUnauthorized
	}
	if err := validatePassword(newPassword); err != nil {
		return err
	}
	_, currentHash, err := s.repository.GetAuthUserByID(ctx, userID)
	if err != nil {
		return err
	}
	matches, err := verifyPassword(currentHash, currentPassword)
	if err != nil {
		return fmt.Errorf("verify stored password hash: %w", err)
	}
	if !matches {
		return domain.ErrInvalidCurrentPassword
	}
	newHash, err := hashPassword(newPassword)
	if err != nil {
		return err
	}
	return s.repository.ChangePassword(ctx, userID, newHash, tokenDigest(currentToken))
}

func (s *authService) Users(ctx context.Context) ([]domain.User, error) {
	return s.repository.ListUsers(ctx)
}

func (s *authService) CreateUser(ctx context.Context, username, password, role, firstName, lastName string) (domain.User, error) {
	if !validUserRole(role) {
		return domain.User{}, domain.ErrInvalidInput
	}
	username, err := normalizeUsername(username)
	if err != nil {
		return domain.User{}, err
	}
	if err := validatePassword(password); err != nil {
		return domain.User{}, err
	}
	passwordHash, err := hashPassword(password)
	if err != nil {
		return domain.User{}, err
	}
	return s.repository.CreateUser(ctx, username, passwordHash, role, strings.TrimSpace(firstName), strings.TrimSpace(lastName))
}

func (s *authService) UpdateUser(ctx context.Context, id, username, password, role, firstName, lastName string) (domain.User, error) {
	if !userIDPattern.MatchString(id) {
		return domain.User{}, domain.ErrInvalidInput
	}
	if !validUserRole(role) {
		return domain.User{}, domain.ErrInvalidInput
	}
	username, err := normalizeUsername(username)
	if err != nil {
		return domain.User{}, err
	}
	passwordHash := ""
	if password != "" {
		if err := validatePassword(password); err != nil {
			return domain.User{}, err
		}
		passwordHash, err = hashPassword(password)
		if err != nil {
			return domain.User{}, err
		}
	}
	return s.repository.UpdateUser(ctx, id, username, passwordHash, role, strings.TrimSpace(firstName), strings.TrimSpace(lastName))
}

func validUserRole(role string) bool {
	return role == domain.RoleAdmin || role == domain.RoleUser
}

func (s *authService) BeginTOTPEnrollment(ctx context.Context, userID, sessionToken string) (TOTPEnrollment, error) {
	user, _, err := s.repository.GetAuthUserByID(ctx, userID)
	if err != nil {
		return TOTPEnrollment{}, err
	}
	if user.MustChangePassword || user.TOTPEnabled {
		return TOTPEnrollment{}, domain.ErrConflict
	}
	if err := s.ensureFactorEnrollmentAllowed(ctx, user, sessionToken); err != nil {
		return TOTPEnrollment{}, err
	}
	key, err := totp.Generate(totp.GenerateOpts{
		Issuer: "Eventkit", AccountName: user.Username, SecretSize: 20,
	})
	if err != nil {
		return TOTPEnrollment{}, fmt.Errorf("generate TOTP secret: %w", err)
	}
	encrypted, err := s.encryptTOTPSecret([]byte(key.Secret()))
	if err != nil {
		return TOTPEnrollment{}, err
	}
	if err := s.repository.SetPendingTOTP(ctx, userID, encrypted); err != nil {
		return TOTPEnrollment{}, err
	}
	image, err := key.Image(220, 220)
	if err != nil {
		return TOTPEnrollment{}, fmt.Errorf("generate TOTP QR code: %w", err)
	}
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image); err != nil {
		return TOTPEnrollment{}, fmt.Errorf("encode TOTP QR code: %w", err)
	}
	return TOTPEnrollment{
		Secret: key.Secret(), Provisioning: key.URL(),
		QRCodeDataURL: "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngData.Bytes()),
	}, nil
}

func (s *authService) VerifyTOTP(ctx context.Context, userID, sessionToken, code string) error {
	if !userIDPattern.MatchString(userID) || sessionToken == "" {
		return domain.ErrInvalidInput
	}
	allowed, err := s.repository.TOTPAttemptAllowed(ctx, userID)
	if err != nil {
		return err
	}
	if !allowed {
		return domain.ErrInvalidTOTP
	}
	if len(code) != 6 {
		if err := s.repository.RecordTOTPFailure(ctx, userID); err != nil {
			return err
		}
		return domain.ErrInvalidTOTP
	}
	for _, digit := range code {
		if digit < '0' || digit > '9' {
			if err := s.repository.RecordTOTPFailure(ctx, userID); err != nil {
				return err
			}
			return domain.ErrInvalidTOTP
		}
	}
	user, _, err := s.repository.GetAuthUserByID(ctx, userID)
	if err != nil {
		return err
	}
	if !user.TOTPEnabled && user.PasskeyEnabled {
		if err := s.requireMFAVerifiedSession(ctx, userID, sessionToken); err != nil {
			return err
		}
	}
	encrypted, err := s.repository.GetTOTPSecret(ctx, userID)
	if err != nil {
		return err
	}
	secret, err := s.decryptTOTPSecret(encrypted)
	if err != nil {
		return fmt.Errorf("decrypt TOTP secret: %w", err)
	}
	step, valid, err := matchingTOTPStep(string(secret), code, time.Now())
	if err != nil {
		return err
	}
	if !valid {
		if err := s.repository.RecordTOTPFailure(ctx, userID); err != nil {
			return err
		}
		return domain.ErrInvalidTOTP
	}
	sessionHash := tokenDigest(sessionToken)
	if user.TOTPEnabled {
		err := s.repository.VerifyTOTPSession(ctx, userID, sessionHash, step)
		if errors.Is(err, domain.ErrUnauthorized) {
			if recordErr := s.repository.RecordTOTPFailure(ctx, userID); recordErr != nil {
				return recordErr
			}
			return domain.ErrInvalidTOTP
		}
		return err
	}
	err = s.repository.CompleteTOTPEnrollment(ctx, userID, sessionHash, step)
	if errors.Is(err, domain.ErrUnauthorized) {
		if recordErr := s.repository.RecordTOTPFailure(ctx, userID); recordErr != nil {
			return recordErr
		}
		return domain.ErrInvalidTOTP
	}
	return err
}

func (s *authService) Passkeys(ctx context.Context, userID string) ([]Passkey, error) {
	user, err := s.loadWebAuthnUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	labels, err := s.repository.ListWebAuthnCredentialLabels(ctx, userID)
	if err != nil {
		return nil, err
	}
	passkeys := make([]Passkey, 0, len(user.credentials))
	for i, credential := range user.credentials {
		id := base64.RawURLEncoding.EncodeToString(credential.ID)
		if label := labels[string(credential.ID)]; label != "" {
			passkeys = append(passkeys, Passkey{ID: id, Label: label})
			continue
		}
		suffix := id
		if len(suffix) > 8 {
			suffix = suffix[len(suffix)-8:]
		}
		passkeys = append(passkeys, Passkey{ID: id, Label: fmt.Sprintf("Passkey %d (%s)", i+1, suffix)})
	}
	return passkeys, nil
}

func (s *authService) RenamePasskey(ctx context.Context, userID, sessionToken, encodedID, label string) error {
	if err := s.requireMFAVerifiedSession(ctx, userID, sessionToken); err != nil {
		return err
	}
	credentialID, err := decodePasskeyID(encodedID)
	if err != nil {
		return err
	}
	label, err = normalizePasskeyLabel(label)
	if err != nil {
		return err
	}
	return s.repository.RenameWebAuthnCredential(ctx, userID, credentialID, label)
}

func (s *authService) DisableTOTP(ctx context.Context, userID, sessionToken string) error {
	if err := s.requireMFAVerifiedSession(ctx, userID, sessionToken); err != nil {
		return err
	}
	user, _, err := s.repository.GetAuthUserByID(ctx, userID)
	if err != nil {
		return err
	}
	if !user.TOTPEnabled {
		return domain.ErrNotFound
	}
	return s.repository.DisableTOTP(ctx, userID, tokenDigest(sessionToken))
}

func (s *authService) DeletePasskey(ctx context.Context, userID, sessionToken, encodedID string) error {
	if err := s.requireMFAVerifiedSession(ctx, userID, sessionToken); err != nil {
		return err
	}
	credentialID, err := decodePasskeyID(encodedID)
	if err != nil {
		return err
	}
	return s.repository.DeleteWebAuthnCredential(ctx, userID, tokenDigest(sessionToken), credentialID)
}

func decodePasskeyID(encodedID string) ([]byte, error) {
	credentialID, err := base64.RawURLEncoding.DecodeString(encodedID)
	if err != nil || len(credentialID) == 0 || base64.RawURLEncoding.EncodeToString(credentialID) != encodedID {
		return nil, domain.ErrInvalidInput
	}
	return credentialID, nil
}

func normalizePasskeyLabel(label string) (string, error) {
	label = strings.TrimSpace(label)
	if !utf8.ValidString(label) || utf8.RuneCountInString(label) == 0 || utf8.RuneCountInString(label) > 64 {
		return "", domain.ErrInvalidInput
	}
	return label, nil
}

func (s *authService) requireMFAVerifiedSession(ctx context.Context, userID, sessionToken string) error {
	if sessionToken == "" {
		return domain.ErrUnauthorized
	}
	sessionUser, _, err := s.Authenticate(ctx, sessionToken)
	if errors.Is(err, domain.ErrUnauthorized) {
		return domain.ErrUnauthorized
	}
	if err != nil {
		return err
	}
	if sessionUser.ID != userID || !sessionUser.MFAVerified {
		return domain.ErrUnauthorized
	}
	if !sessionUser.MFAVerifiedRecently {
		return domain.ErrMFAReauthenticationRequired
	}
	return nil
}

type webAuthnUser struct {
	user        domain.User
	credentials []webauthn.Credential
}

func (u webAuthnUser) WebAuthnID() []byte                         { return []byte(u.user.ID) }
func (u webAuthnUser) WebAuthnName() string                       { return u.user.Username }
func (u webAuthnUser) WebAuthnDisplayName() string                { return u.user.Username }
func (u webAuthnUser) WebAuthnCredentials() []webauthn.Credential { return u.credentials }

func (s *authService) loadWebAuthnUser(ctx context.Context, userID string) (webAuthnUser, error) {
	user, _, err := s.repository.GetAuthUserByID(ctx, userID)
	if err != nil {
		return webAuthnUser{}, err
	}
	encryptedCredentials, err := s.repository.ListWebAuthnCredentials(ctx, userID)
	if err != nil {
		return webAuthnUser{}, err
	}
	credentials := make([]webauthn.Credential, 0, len(encryptedCredentials))
	for _, encrypted := range encryptedCredentials {
		payload, err := s.decryptWebAuthnCredential(encrypted)
		if err != nil {
			return webAuthnUser{}, fmt.Errorf("decrypt stored WebAuthn credential: %w", err)
		}
		var credential webauthn.Credential
		if err := json.Unmarshal(payload, &credential); err != nil {
			return webAuthnUser{}, fmt.Errorf("decode stored WebAuthn credential: %w", err)
		}
		if len(credential.ID) == 0 || len(credential.PublicKey) == 0 {
			return webAuthnUser{}, errors.New("stored WebAuthn credential is incomplete")
		}
		credentials = append(credentials, credential)
	}
	return webAuthnUser{user: user, credentials: credentials}, nil
}

func (s *authService) BeginPasskeyRegistration(ctx context.Context, userID, sessionToken string) (*protocol.CredentialCreation, error) {
	user, err := s.loadWebAuthnUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if user.user.MustChangePassword {
		return nil, domain.ErrConflict
	}
	if err := s.ensureFactorEnrollmentAllowed(ctx, user.user, sessionToken); err != nil {
		return nil, err
	}
	requireResidentKey := true
	options, state, err := s.webAuthn.BeginRegistration(
		user,
		webauthn.WithExclusions(credentialDescriptors(user.credentials)),
		// Let the browser choose between platform and roaming authenticators.
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
			RequireResidentKey: &requireResidentKey,
			ResidentKey:        protocol.ResidentKeyRequirementRequired,
			UserVerification:   protocol.VerificationRequired,
		}),
	)
	if err != nil {
		return nil, fmt.Errorf("begin passkey registration: %w", err)
	}
	if err := s.saveWebAuthnCeremony(ctx, userID, sessionToken, "registration", state); err != nil {
		return nil, err
	}
	return options, nil
}

func (s *authService) FinishPasskeyRegistration(ctx context.Context, userID, sessionToken string, request *http.Request) error {
	user, err := s.loadWebAuthnUser(ctx, userID)
	if err != nil {
		return err
	}
	if user.user.MustChangePassword {
		return domain.ErrConflict
	}
	if err := s.ensureFactorEnrollmentAllowed(ctx, user.user, sessionToken); err != nil {
		return err
	}
	state, err := s.consumeWebAuthnCeremony(ctx, userID, sessionToken, "registration")
	if err != nil {
		return err
	}
	credential, err := s.webAuthn.FinishRegistration(user, state, request)
	if err != nil {
		return fmt.Errorf("%w: verify WebAuthn registration response: %v", domain.ErrInvalidPasskey, err)
	}
	encrypted, err := s.encryptWebAuthnCredential(credential)
	if err != nil {
		return fmt.Errorf("encrypt WebAuthn credential: %w", err)
	}
	if err := s.repository.CompleteWebAuthnRegistration(ctx, userID, tokenDigest(sessionToken), credential.ID, encrypted); err != nil {
		return err
	}
	return nil
}

func (s *authService) BeginPasskeyLogin(ctx context.Context, userID, sessionToken string) (*protocol.CredentialAssertion, error) {
	if sessionToken == "" {
		return nil, domain.ErrUnauthorized
	}
	user, err := s.loadWebAuthnUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if user.user.MustChangePassword || !user.user.PasskeyEnabled || len(user.credentials) == 0 {
		return nil, domain.ErrNotFound
	}
	options, state, err := s.webAuthn.BeginLogin(user, webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return nil, fmt.Errorf("begin passkey authentication: %w", err)
	}
	if err := s.saveWebAuthnCeremony(ctx, userID, sessionToken, "login", state); err != nil {
		return nil, err
	}
	return options, nil
}

func (s *authService) ensureFactorEnrollmentAllowed(ctx context.Context, user domain.User, sessionToken string) error {
	if sessionToken == "" {
		return domain.ErrUnauthorized
	}
	sessionUser, _, err := s.Authenticate(ctx, sessionToken)
	if errors.Is(err, domain.ErrUnauthorized) {
		return domain.ErrUnauthorized
	}
	if err != nil {
		return err
	}
	if sessionUser.ID != user.ID {
		return domain.ErrUnauthorized
	}
	if user.TOTPEnabled || user.PasskeyEnabled {
		if !sessionUser.MFAVerified {
			return domain.ErrUnauthorized
		}
		if !sessionUser.MFAVerifiedRecently {
			return domain.ErrMFAReauthenticationRequired
		}
	}
	return nil
}

func (s *authService) FinishPasskeyLogin(ctx context.Context, userID, sessionToken string, request *http.Request) error {
	user, err := s.loadWebAuthnUser(ctx, userID)
	if err != nil {
		return err
	}
	if user.user.MustChangePassword || !user.user.PasskeyEnabled {
		return domain.ErrInvalidPasskey
	}
	state, err := s.consumeWebAuthnCeremony(ctx, userID, sessionToken, "login")
	if err != nil {
		return err
	}
	credential, err := s.webAuthn.FinishLogin(user, state, request)
	if err != nil {
		return domain.ErrInvalidPasskey
	}
	encrypted, err := s.encryptWebAuthnCredential(credential)
	if err != nil {
		return fmt.Errorf("encrypt updated WebAuthn credential: %w", err)
	}
	return s.repository.CompleteWebAuthnLogin(ctx, userID, tokenDigest(sessionToken), credential.ID, encrypted)
}

func credentialDescriptors(credentials []webauthn.Credential) []protocol.CredentialDescriptor {
	descriptors := make([]protocol.CredentialDescriptor, 0, len(credentials))
	for _, credential := range credentials {
		descriptors = append(descriptors, credential.Descriptor())
	}
	return descriptors
}

func (s *authService) saveWebAuthnCeremony(ctx context.Context, userID, sessionToken, kind string, state *webauthn.SessionData) error {
	serialized, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("encode WebAuthn ceremony: %w", err)
	}
	return s.repository.SaveWebAuthnCeremony(ctx, tokenDigest(sessionToken), userID, kind, serialized, state.Expires)
}

func (s *authService) consumeWebAuthnCeremony(ctx context.Context, userID, sessionToken, kind string) (webauthn.SessionData, error) {
	if sessionToken == "" {
		return webauthn.SessionData{}, domain.ErrInvalidPasskey
	}
	storedUserID, serialized, err := s.repository.ConsumeWebAuthnCeremony(ctx, tokenDigest(sessionToken), kind)
	if err != nil {
		return webauthn.SessionData{}, fmt.Errorf("consume WebAuthn %s ceremony: %w", kind, err)
	}
	if storedUserID != userID {
		return webauthn.SessionData{}, fmt.Errorf("%w: WebAuthn ceremony user mismatch", domain.ErrInvalidPasskey)
	}
	var state webauthn.SessionData
	if err := json.Unmarshal(serialized, &state); err != nil {
		return webauthn.SessionData{}, fmt.Errorf("%w: decode WebAuthn ceremony: %v", domain.ErrInvalidPasskey, err)
	}
	if time.Now().After(state.Expires) {
		return webauthn.SessionData{}, fmt.Errorf("%w: WebAuthn ceremony expired", domain.ErrInvalidPasskey)
	}
	return state, nil
}

func (s *authService) encryptWebAuthnCredential(credential *webauthn.Credential) ([]byte, error) {
	serialized, err := json.Marshal(credential)
	if err != nil {
		return nil, err
	}
	return s.encryptSecret(serialized, []byte("eventkit-webauthn-credential-v1"))
}

func (s *authService) decryptWebAuthnCredential(encrypted []byte) ([]byte, error) {
	return s.decryptSecret(encrypted, []byte("eventkit-webauthn-credential-v1"))
}

func matchingTOTPStep(secret, code string, now time.Time) (int64, bool, error) {
	const period = 30
	currentStep := now.Unix() / period
	var matched int64 = -1
	for step := currentStep - 1; step <= currentStep+1; step++ {
		if step < 0 {
			continue
		}
		candidate, err := totp.GenerateCodeCustom(secret, time.Unix(step*period, 0), totp.ValidateOpts{
			Period: period, Skew: 0, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1,
		})
		if err != nil {
			return 0, false, fmt.Errorf("generate TOTP validation code: %w", err)
		}
		if subtle.ConstantTimeCompare([]byte(candidate), []byte(code)) == 1 && step > matched {
			matched = step
		}
	}
	return matched, matched >= 0, nil
}

func (s *authService) encryptTOTPSecret(plaintext []byte) ([]byte, error) {
	return s.encryptSecret(plaintext, []byte("eventkit-totp-v1"))
}

func (s *authService) encryptSecret(plaintext, additionalData []byte) ([]byte, error) {
	block, err := aes.NewCipher(s.encryptionKey)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return aead.Seal(nonce, nonce, plaintext, additionalData), nil
}

func (s *authService) decryptTOTPSecret(encrypted []byte) ([]byte, error) {
	return s.decryptSecret(encrypted, []byte("eventkit-totp-v1"))
}

func (s *authService) decryptSecret(encrypted, additionalData []byte) ([]byte, error) {
	block, err := aes.NewCipher(s.encryptionKey)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(encrypted) < aead.NonceSize()+aead.Overhead() {
		return nil, errors.New("invalid encrypted TOTP secret")
	}
	nonce, ciphertext := encrypted[:aead.NonceSize()], encrypted[aead.NonceSize():]
	return aead.Open(nil, nonce, ciphertext, additionalData)
}

func normalizeUsername(username string) (string, error) {
	username = strings.TrimSpace(username)
	if !usernamePattern.MatchString(username) || !utf8.ValidString(username) {
		return "", domain.ErrInvalidInput
	}
	return strings.ToLower(username), nil
}

func validatePassword(password string) error {
	if !utf8.ValidString(password) || utf8.RuneCountInString(password) < 10 || utf8.RuneCountInString(password) > 128 {
		return domain.ErrInvalidInput
	}
	return nil
}

func hashPassword(password string) (string, error) {
	salt := make([]byte, passwordSaltBytes)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	hash := argon2.IDKey([]byte(password), salt, passwordIterations, passwordMemory, passwordParallelism, passwordHashBytes)
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s",
		passwordMemory, passwordIterations, passwordParallelism,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash)), nil
}

func verifyPassword(encoded, password string) (bool, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" || parts[2] != "v=19" {
		return false, errors.New("invalid password hash format")
	}
	parameters := strings.Split(parts[3], ",")
	if len(parameters) != 3 {
		return false, errors.New("invalid password hash parameters")
	}
	values := make(map[string]uint32, 3)
	for _, parameter := range parameters {
		pair := strings.SplitN(parameter, "=", 2)
		if len(pair) != 2 {
			return false, errors.New("invalid password hash parameter")
		}
		if pair[0] != "m" && pair[0] != "t" && pair[0] != "p" {
			return false, errors.New("unknown password hash parameter")
		}
		if _, exists := values[pair[0]]; exists {
			return false, errors.New("duplicate password hash parameter")
		}
		value, err := strconv.ParseUint(pair[1], 10, 32)
		if err != nil {
			return false, errors.New("invalid password hash parameter")
		}
		values[pair[0]] = uint32(value)
	}
	memory, iterations, parallelism := values["m"], values["t"], values["p"]
	if memory != passwordMemory || iterations != passwordIterations || parallelism != passwordParallelism {
		return false, errors.New("unsupported password hash parameters")
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) < 16 || len(salt) > 64 {
		return false, errors.New("invalid password hash salt")
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(expected) < 16 || len(expected) > 64 {
		return false, errors.New("invalid password hash digest")
	}
	actual := argon2.IDKey([]byte(password), salt, iterations, memory, uint8(parallelism), uint32(len(expected)))
	return subtle.ConstantTimeCompare(actual, expected) == 1, nil
}

func randomToken() (string, error) {
	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(token), nil
}

func tokenDigest(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}
