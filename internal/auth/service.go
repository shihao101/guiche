package auth

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/shihao101/guiche/internal/identity"
)

var (
	ErrLoginRejected      = errors.New("login failed; check the credentials and CAPTCHA, then try again")
	ErrLoginRateLimited   = errors.New("login rate limit exceeded; try again later")
	ErrCaptchaRateLimited = errors.New("CAPTCHA request rate limit exceeded; try again later")
)

type ServiceConfig struct {
	HMACKey            []byte
	CaptchaTTL         time.Duration
	CaptchaMaxAttempts int
	SessionTTL         time.Duration
	SessionIdleTimeout time.Duration
	// TestCaptchaAnswer is only wired by the API when GQ_ENV=test.
	TestCaptchaAnswer string
}

type Service struct {
	repository Repository
	config     ServiceConfig
	dummyHash  string
}

type CaptchaChallenge struct {
	ID        string
	ImageURL  string
	ExpiresAt time.Time
}

type LoginInput struct {
	Username      string
	Password      string
	CaptchaID     string
	CaptchaAnswer string
	ClientBinding string
	IPAddress     string
	UserAgent     string
	RequestID     string
}

type LoginResult struct {
	User         User
	SessionID    string
	SessionToken string
	CSRFToken    string
	ExpiresAt    time.Time
}

func NewService(repository Repository, config ServiceConfig) (*Service, error) {
	if repository == nil {
		return nil, errors.New("authentication repository is required")
	}
	if len(config.HMACKey) < minimumCaptchaHMACKeyLength {
		return nil, errors.New("authentication HMAC key must contain at least 32 bytes")
	}
	if config.CaptchaTTL == 0 {
		config.CaptchaTTL = 2 * time.Minute
	}
	if config.CaptchaMaxAttempts == 0 {
		config.CaptchaMaxAttempts = 5
	}
	if config.SessionTTL == 0 {
		config.SessionTTL = 12 * time.Hour
	}
	if config.SessionIdleTimeout == 0 {
		config.SessionIdleTimeout = 30 * time.Minute
	}
	if config.CaptchaTTL < 30*time.Second || config.CaptchaTTL > 5*time.Minute {
		return nil, errors.New("CAPTCHA TTL must be between 30 seconds and 5 minutes")
	}
	if config.CaptchaMaxAttempts < 1 || config.CaptchaMaxAttempts > 10 {
		return nil, errors.New("CAPTCHA attempts must be between 1 and 10")
	}
	if config.SessionTTL < time.Hour || config.SessionTTL > 72*time.Hour {
		return nil, errors.New("session TTL must be between 1 and 72 hours")
	}
	if config.SessionIdleTimeout < 5*time.Minute || config.SessionIdleTimeout > config.SessionTTL {
		return nil, errors.New("session idle timeout must be between 5 minutes and the session TTL")
	}

	dummyHash, err := HashPassword("dummy-password-for-timing-equalization")
	if err != nil {
		return nil, fmt.Errorf("initialize authentication timing guard: %w", err)
	}
	return &Service{repository: repository, config: config, dummyHash: dummyHash}, nil
}

func (s *Service) CreateCaptcha(ctx context.Context, clientBinding string, ipAddress string) (CaptchaChallenge, error) {
	if strings.TrimSpace(clientBinding) == "" {
		return CaptchaChallenge{}, errors.New("client binding is required")
	}
	if net.ParseIP(ipAddress) == nil {
		return CaptchaChallenge{}, errors.New("valid client IP address is required for CAPTCHA rate limiting")
	}

	challengeID, err := identity.NewUUID()
	if err != nil {
		return CaptchaChallenge{}, err
	}
	answer, pngData, err := GenerateCaptcha()
	if s.config.TestCaptchaAnswer != "" {
		answer = strings.ToUpper(strings.TrimSpace(s.config.TestCaptchaAnswer))
		if len(answer) != 5 { return CaptchaChallenge{}, errors.New("test CAPTCHA answer must contain five characters") }
		pngData, err = RenderCaptcha(answer)
	}
	if err != nil {
		return CaptchaChallenge{}, fmt.Errorf("generate CAPTCHA image: %w", err)
	}
	answerHash, err := HashCaptchaAnswer(s.config.HMACKey, challengeID, answer)
	if err != nil {
		return CaptchaChallenge{}, err
	}
	bindingHash, err := ClientBindingFingerprint(s.config.HMACKey, clientBinding)
	if err != nil {
		return CaptchaChallenge{}, err
	}
	if err := s.repository.CreateCaptchaChallenge(
		ctx, challengeID, answerHash, bindingHash, pngData, ipAddress,
		s.config.CaptchaTTL, s.config.CaptchaMaxAttempts,
	); err != nil {
		return CaptchaChallenge{}, err
	}

	return CaptchaChallenge{
		ID:        challengeID,
		ImageURL:  "/api/v1/auth/captcha/" + challengeID + "/image",
		ExpiresAt: time.Now().Add(s.config.CaptchaTTL).UTC(),
	}, nil
}

// GetCaptchaImage returns an image only while its challenge is pending and unexpired.
func (s *Service) GetCaptchaImage(ctx context.Context, challengeID string, clientBinding string) ([]byte, error) {
	if strings.TrimSpace(challengeID) == "" || strings.TrimSpace(clientBinding) == "" {
		return nil, errors.New("CAPTCHA challenge ID and client binding are required")
	}
	bindingHash, err := ClientBindingFingerprint(s.config.HMACKey, clientBinding)
	if err != nil {
		return nil, err
	}
	return s.repository.GetCaptchaImage(ctx, challengeID, bindingHash)
}

func (s *Service) Login(ctx context.Context, input LoginInput) (LoginResult, error) {
	username := normalizeUsername(input.Username)
	if username == "" || input.Password == "" || input.CaptchaID == "" {
		return LoginResult{}, ErrLoginRejected
	}
	if input.IPAddress != "" && net.ParseIP(input.IPAddress) == nil {
		return LoginResult{}, ErrLoginRejected
	}

	usernameFingerprint, err := FingerprintValue(s.config.HMACKey, "username", username)
	if err != nil {
		return LoginResult{}, err
	}
	limited, err := s.repository.IsLoginRateLimited(ctx, usernameFingerprint, input.IPAddress)
	if err != nil {
		return LoginResult{}, err
	}
	if limited {
		if err := s.recordAttempt(ctx, usernameFingerprint, input.IPAddress, LoginRateLimited, input.RequestID); err != nil {
			return LoginResult{}, err
		}
		return LoginResult{}, ErrLoginRateLimited
	}

	answerHash, err := HashCaptchaAnswer(s.config.HMACKey, input.CaptchaID, input.CaptchaAnswer)
	if err != nil {
		if recordErr := s.recordAttempt(ctx, usernameFingerprint, input.IPAddress, LoginCaptchaFailure, input.RequestID); recordErr != nil {
			return LoginResult{}, recordErr
		}
		return LoginResult{}, ErrLoginRejected
	}
	bindingHash, err := ClientBindingFingerprint(s.config.HMACKey, input.ClientBinding)
	if err != nil {
		return LoginResult{}, ErrLoginRejected
	}
	captchaValid, err := s.repository.ConsumeCaptchaChallenge(
		ctx, input.CaptchaID, answerHash, bindingHash,
	)
	if err != nil {
		return LoginResult{}, err
	}
	if !captchaValid {
		if err := s.recordAttempt(ctx, usernameFingerprint, input.IPAddress, LoginCaptchaFailure, input.RequestID); err != nil {
			return LoginResult{}, err
		}
		return LoginResult{}, ErrLoginRejected
	}

	user, findErr := s.repository.FindUserByUsername(ctx, username)
	if findErr != nil && !errors.Is(findErr, ErrUserNotFound) {
		return LoginResult{}, findErr
	}
	if errors.Is(findErr, ErrUserNotFound) {
		_ = VerifyPassword(s.dummyHash, input.Password)
		if err := s.recordAttempt(ctx, usernameFingerprint, input.IPAddress, LoginPasswordFailure, input.RequestID); err != nil {
			return LoginResult{}, err
		}
		return LoginResult{}, ErrLoginRejected
	}

	passwordValid := VerifyPassword(user.PasswordHash, input.Password)
	if !passwordValid {
		if err := s.recordAttempt(ctx, usernameFingerprint, input.IPAddress, LoginPasswordFailure, input.RequestID); err != nil {
			return LoginResult{}, err
		}
		return LoginResult{}, ErrLoginRejected
	}
	if user.Status != "ACTIVE" {
		if err := s.recordAttempt(ctx, usernameFingerprint, input.IPAddress, LoginAccountDisabled, input.RequestID); err != nil {
			return LoginResult{}, err
		}
		return LoginResult{}, ErrLoginRejected
	}

	sessionID, err := identity.NewUUID()
	if err != nil {
		return LoginResult{}, err
	}
	sessionToken, err := identity.NewOpaqueToken(32)
	if err != nil {
		return LoginResult{}, err
	}
	csrfToken, err := identity.NewOpaqueToken(32)
	if err != nil {
		return LoginResult{}, err
	}
	expiresAt := time.Now().Add(s.config.SessionTTL).UTC()
	if err := s.repository.CreateSession(
		ctx, sessionID, user.ID,
		identity.HashOpaqueToken(sessionToken),
		hashCSRFToken(csrfToken),
		input.IPAddress, input.UserAgent, expiresAt,
	); err != nil {
		return LoginResult{}, err
	}

	if err := s.repository.UpdateLastLogin(ctx, user.ID); err != nil {
		_ = s.repository.RevokeSession(ctx, sessionID)
		return LoginResult{}, err
	}
	if err := s.recordAttempt(ctx, usernameFingerprint, input.IPAddress, LoginSuccess, input.RequestID); err != nil {
		_ = s.repository.RevokeSession(ctx, sessionID)
		return LoginResult{}, err
	}

	user.PasswordHash = ""
	return LoginResult{
		User:         user,
		SessionID:    sessionID,
		SessionToken: sessionToken,
		CSRFToken:    csrfToken,
		ExpiresAt:    expiresAt,
	}, nil
}

func (s *Service) AuthenticateSession(ctx context.Context, sessionToken string) (*SessionRecord, error) {
	if sessionToken == "" {
		return nil, nil
	}
	return s.repository.FindSessionByTokenHash(
		ctx,
		identity.HashOpaqueToken(sessionToken),
		s.config.SessionIdleTimeout,
	)
}

func (s *Service) VerifyCSRF(record *SessionRecord, csrfCookie, csrfHeader string) bool {
	if record == nil || len(record.CSRFTokenHash) != sha256.Size ||
		csrfCookie == "" || csrfHeader == "" || !constantTimeTokenEqual(csrfCookie, csrfHeader) {
		return false
	}
	return constantTimeCSRFMatch(record.CSRFTokenHash, csrfHeader)
}

func (s *Service) Logout(ctx context.Context, sessionID string) error {
	if sessionID == "" {
		return nil
	}
	return s.repository.RevokeSession(ctx, sessionID)
}

func (s *Service) recordAttempt(
	ctx context.Context,
	usernameFingerprint []byte,
	ipAddress string,
	outcome LoginOutcome,
	requestID string,
) error {
	id, err := identity.NewUUID()
	if err != nil {
		return err
	}
	return s.repository.RecordLoginAttempt(ctx, id, usernameFingerprint, ipAddress, outcome, requestID)
}

func normalizeUsername(username string) string {
	value := strings.ToLower(strings.TrimSpace(username))
	if value == "" || len(value) > 128 {
		return ""
	}
	for _, character := range value {
		if character < 0x21 || character == 0x7f {
			return ""
		}
	}
	return value
}

func hashCSRFToken(token string) []byte {
	hash := sha256.Sum256([]byte(token))
	return hash[:]
}

// HasPermission checks an active user's current permission assignment.
func (s *Service) HasPermission(ctx context.Context, userID, permissionKey string) (bool, error) {
	if userID == "" || strings.TrimSpace(permissionKey) == "" {
		return false, errors.New("user ID and permission key are required")
	}
	return s.repository.HasPermission(ctx, userID, permissionKey)
}
