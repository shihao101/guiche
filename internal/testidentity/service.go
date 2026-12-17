package testidentity

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/shihao101/guiche/internal/identity"
	"github.com/shihao101/guiche/internal/modelgateway"
)

const credentialKeyVersion = modelgateway.EncryptionKeyVersion

func NewService(repository repository, encryptionKey []byte) (*Service, error) {
	if repository == nil {
		return nil, errors.New("test identity repository is required")
	}
	cipher, err := modelgateway.NewCredentialCipher(encryptionKey)
	if err != nil {
		return nil, err
	}
	return &Service{repository: repository, cipher: cipher}, nil
}

func NewPostgresRepository(pool interface {
	Begin(context.Context) (transaction, error)
}) (repository, error) {
	return nil, errors.New("unreachable")
}

type transaction interface{}

func (s *Service) List(ctx context.Context, projectID, engagementID string) ([]Identity, error) {
	if s == nil || s.repository == nil || strings.TrimSpace(projectID) == "" {
		return nil, ErrInvalidInput
	}
	return s.repository.List(ctx, projectID, strings.TrimSpace(engagementID))
}

func (s *Service) Create(ctx context.Context, userID string, input CreateInput) (Identity, error) {
	if s == nil || s.repository == nil || userID == "" {
		return Identity{}, ErrInvalidInput
	}
	input.ProjectID = strings.TrimSpace(input.ProjectID)
	input.EngagementID = strings.TrimSpace(input.EngagementID)
	input.Name = strings.TrimSpace(input.Name)
	input.IdentityType = strings.ToUpper(strings.TrimSpace(input.IdentityType))
	input.Username = strings.TrimSpace(input.Username)
	input.HTTPAuthScheme = strings.ToUpper(strings.TrimSpace(input.HTTPAuthScheme))
	input.TargetOrigin = strings.TrimSpace(input.TargetOrigin)
	input.Notes = strings.TrimSpace(input.Notes)
	if input.ProjectID == "" || input.Name == "" || len(input.Name) > 160 ||
		len(input.Username) > 240 || len(input.Notes) > 4000 {
		return Identity{}, ErrInvalidInput
	}
	switch input.IdentityType {
	case "USERNAME_PASSWORD", "TOKEN", "CERTIFICATE", "TEST_ACCOUNT", "OTHER":
	default:
		return Identity{}, ErrInvalidInput
	}
	if input.Secret == "" {
		return Identity{}, errors.New("test identity secret is required")
	}
	if input.HTTPAuthScheme != "" {
		switch input.HTTPAuthScheme {
		case "BASIC":
			if input.IdentityType != "USERNAME_PASSWORD" || input.Username == "" {
				return Identity{}, ErrInvalidInput
			}
		case "BEARER":
			if input.IdentityType != "TOKEN" {
				return Identity{}, ErrInvalidInput
			}
		default:
			return Identity{}, ErrInvalidInput
		}
		if input.TargetOrigin == "" {
			return Identity{}, ErrInvalidInput
		}
		origin, err := normalizeTargetOrigin(input.TargetOrigin)
		if err != nil {
			return Identity{}, err
		}
		input.TargetOrigin = origin
	} else if input.TargetOrigin != "" {
		return Identity{}, ErrInvalidInput
	}
	for _, role := range input.Roles {
		if strings.TrimSpace(role) == "" {
			return Identity{}, ErrInvalidInput
		}
	}
	id, err := identity.NewUUID()
	if err != nil {
		return Identity{}, err
	}
	ciphertext, err := s.cipher.Encrypt("test-identity:"+id, input.Secret)
	if err != nil {
		return Identity{}, err
	}
	input.Secret = ""
	return s.repository.Create(ctx, userID, input, credentialKeyVersion, ciphertext)
}

func (s *Service) Disable(ctx context.Context, userID, projectID, identityID string) error {
	if s == nil || s.repository == nil || userID == "" || strings.TrimSpace(projectID) == "" || strings.TrimSpace(identityID) == "" {
		return ErrInvalidInput
	}
	return s.repository.Disable(ctx, userID, strings.TrimSpace(projectID), strings.TrimSpace(identityID))
}

// ResolveHTTPAuth is an internal execution-only path. API handlers expose only
// Identity metadata and never return plaintext credentials.
func (s *Service) ResolveHTTPAuth(ctx context.Context, projectID, engagementID, identityID string) (HTTPAuthCredential, error) {
	if s == nil || s.repository == nil || strings.TrimSpace(projectID) == "" ||
		strings.TrimSpace(identityID) == "" || strings.TrimSpace(engagementID) == "" {
		return HTTPAuthCredential{}, ErrCredentialUnavailable
	}
	credential, err := s.repository.ResolveHTTPAuth(ctx, projectID, engagementID, identityID)
	if err != nil {
		return HTTPAuthCredential{}, err
	}
	if credential.Scheme != "BASIC" && credential.Scheme != "BEARER" {
		return HTTPAuthCredential{}, ErrCredentialUnavailable
	}
	plaintext, err := s.cipher.Decrypt("test-identity:"+identityID, []byte(credential.Secret))
	if err != nil {
		return HTTPAuthCredential{}, ErrCredentialUnavailable
	}
	credential.Secret = plaintext
	return credential, nil
}

func normalizeTargetOrigin(value string) (string, error) {
	parsed, err := url.Parse(value)
	if err != nil || parsed == nil || parsed.Scheme != "https" || parsed.Hostname() == "" ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery ||
		parsed.Fragment != "" || parsed.Opaque != "" ||
		(parsed.Path != "" && parsed.Path != "/") {
		return "", ErrInvalidInput
	}
	return "https://" + strings.ToLower(parsed.Host), nil
}
