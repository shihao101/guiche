package testidentity

import (
	"context"
	"errors"
	"time"
)

var (
	ErrInvalidInput = errors.New("test identity input is invalid")
	ErrNotFound = errors.New("test identity not found")
	ErrCredentialUnavailable = errors.New("test identity credential is unavailable for this execution")
)

type Identity struct {
	ID string `json:"id"`
	ProjectID string `json:"project_id"`
	EngagementID *string `json:"engagement_id,omitempty"`
	Name string `json:"name"`
	IdentityType string `json:"identity_type"`
	Username string `json:"username,omitempty"`
	Roles []string `json:"roles"`
	HTTPAuthScheme string `json:"http_auth_scheme,omitempty"`
	TargetOrigin string `json:"target_origin,omitempty"`
	Notes string `json:"notes,omitempty"`
	SecretConfigured bool `json:"secret_configured"`
	Status string `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type CreateInput struct {
	ProjectID string
	EngagementID string
	Name string
	IdentityType string
	Username string
	Secret string
	Roles []string
	HTTPAuthScheme string
	TargetOrigin string
	Notes string
}

type HTTPAuthCredential struct {
	Scheme string
	Username string
	Secret string
	Ciphertext []byte
	TargetOrigin string
}

type Service struct {
	repository repository
	cipher credentialCipher
}

type repository interface {
	List(context.Context, string, string) ([]Identity, error)
	Create(context.Context, string, string, CreateInput, string, []byte) (Identity, error)
	Disable(context.Context, string, string, string) error
	ResolveHTTPAuth(context.Context, string, string, string) (HTTPAuthCredential, error)
}

type credentialCipher interface {
	Encrypt(string, string) ([]byte, error)
	Decrypt(string, []byte) (string, error)
}
