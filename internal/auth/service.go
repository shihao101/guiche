package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/shihao101/guiche/internal/identity"
)

var ErrLoginRejected = errors.New("login failed; check the credentials and CAPTCHA, then try again")

type ServiceConfig struct {
	HMACKey            []byte
	CaptchaTTL         time.Duration
	CaptchaMaxAttempts int
	SessionTTL         time.Duration
	SessionIdleTimeout time.Duration
}

type Service struct {
	repository Repository
	config     ServiceConfig
	dummyHash  string
}

type CaptchaChallenge struct {
	ID        string
	ImageData string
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
	if ipAddress != "" && net.ParseIP(ipAddress) == nil {
		return CaptchaChallenge{}, errors.New("invalid client IP address")
	}

	challengeID, err := identity.NewUUID()
	if err != nil {
		return CaptchaChallenge{}, err
	}
	answer, pngData, err := GenerateCaptcha()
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
		ctx, challengeID, answerHash, bindingHash, ipAddress,
		s.config.CaptchaTTL, s.config.CaptchaMaxAttempts,
	); err != nil {
		return CaptchaChallenge{}, err
	}

	return CaptchaChallenge{
		ID:        challengeID,
		ImageData: "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngData),
		ExpiresAt: time.Now().Add(s.config.CaptchaTTL).UTC(),
	}, nil
}
