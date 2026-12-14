package auth

import "time"

type User struct {
	ID           string
	Username     string
	PasswordHash string
	Status       string
}

type SessionRecord struct {
	ID            string
	UserID        string
	Username      string
	Status        string
	CSRFTokenHash []byte
	ExpiresAt     time.Time
	LastSeenAt    time.Time
}

type LoginOutcome string

const (
	LoginPasswordFailure LoginOutcome = "PASSWORD_FAILURE"
	LoginCaptchaFailure  LoginOutcome = "CAPTCHA_FAILURE"
	LoginRateLimited     LoginOutcome = "RATE_LIMITED"
	LoginAccountDisabled LoginOutcome = "ACCOUNT_DISABLED"
	LoginSuccess         LoginOutcome = "SUCCESS"
)

type BootstrapInput struct {
	UserID       string
	WorkspaceID  string
	AuditEventID string
	Username     string
	PasswordHash string
	DisplayName  string
}

type BootstrapResult struct {
	User        User
	WorkspaceID string
}
