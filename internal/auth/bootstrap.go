package auth

import (
	"context"
	"errors"
	"strings"

	"github.com/shihao101/guiche/internal/identity"
)

// BootstrapFirstAdministrator creates the initial platform owner exactly once.
// It never creates a default account or password and stores only an Argon2id hash.
func BootstrapFirstAdministrator(
	ctx context.Context,
	repository Repository,
	username string,
	password string,
) (BootstrapResult, error) {
	if repository == nil {
		return BootstrapResult{}, errors.New("authentication repository is required")
	}
	normalizedUsername := normalizeUsername(username)
	if normalizedUsername == "" || strings.TrimSpace(username) == "" {
		return BootstrapResult{}, errors.New("username is invalid")
	}
	if err := ValidatePassword(password); err != nil {
		return BootstrapResult{}, err
	}

	passwordHash, err := HashPassword(password)
	if err != nil {
		return BootstrapResult{}, err
	}
	userID, err := identity.NewUUID()
	if err != nil {
		return BootstrapResult{}, err
	}
	workspaceID, err := identity.NewUUID()
	if err != nil {
		return BootstrapResult{}, err
	}
	auditEventID, err := identity.NewUUID()
	if err != nil {
		return BootstrapResult{}, err
	}

	return repository.BootstrapInitialAdmin(ctx, BootstrapInput{
		UserID:       userID,
		WorkspaceID:  workspaceID,
		AuditEventID: auditEventID,
		Username:     normalizedUsername,
		PasswordHash: passwordHash,
		DisplayName:  normalizedUsername,
	})
}
