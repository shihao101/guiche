package auth

import (
	"context"
	"time"
)

type Repository interface {
	CreateCaptchaChallenge(
		ctx context.Context,
		id string,
		answerHash []byte,
		clientBindingHash []byte,
		imagePNG []byte,
		ipAddress string,
		ttl time.Duration,
		maxAttempts int,
	) error
	GetCaptchaImage(ctx context.Context, id string, clientBindingHash []byte) ([]byte, error)
	ConsumeCaptchaChallenge(
		ctx context.Context,
		id string,
		answerHash []byte,
		clientBindingHash []byte,
	) (bool, error)
	FindUserByUsername(ctx context.Context, normalizedUsername string) (User, error)
	IsLoginRateLimited(ctx context.Context, usernameFingerprint []byte, ipAddress string) (bool, error)
	RecordLoginAttempt(
		ctx context.Context,
		id string,
		usernameFingerprint []byte,
		ipAddress string,
		outcome LoginOutcome,
		requestID string,
	) error
	CreateSession(
		ctx context.Context,
		id string,
		userID string,
		tokenHash []byte,
		csrfTokenHash []byte,
		ipAddress string,
		userAgent string,
		expiresAt time.Time,
	) error
	FindSessionByTokenHash(
		ctx context.Context,
		tokenHash []byte,
		idleTimeout time.Duration,
	) (*SessionRecord, error)
	RevokeSession(ctx context.Context, sessionID string) error
	RevokeUserSessions(ctx context.Context, userID string) error
	UpdateLastLogin(ctx context.Context, userID string) error
	HasPermission(ctx context.Context, userID, permissionKey string) (bool, error)
	BootstrapInitialAdmin(ctx context.Context, input BootstrapInput) (BootstrapResult, error)
}
