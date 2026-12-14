package project

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/shihao101/guiche/internal/identity"
)

var (
	ErrAuthorizationInvalid  = errors.New("authorization information is invalid")
	ErrAuthorizationNotFound = errors.New("authorization not found")
	ErrAuthorizationNotReady = errors.New("authorization is not active and valid")
	ErrEngagementNotReady    = errors.New("engagement is not ready for execution")
)

var domainLabelPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

func (s *Service) CreateAuthorization(ctx context.Context, userID string, input CreateAuthorizationInput) (Authorization, error) {
	input.Name = strings.TrimSpace(input.Name)
	input.AuthorityName = strings.TrimSpace(input.AuthorityName)
	input.AuthorizationReference = strings.TrimSpace(input.AuthorizationReference)
	input.AuthorizationNote = strings.TrimSpace(input.AuthorizationNote)
	input.AuthorizationSource = strings.ToUpper(strings.TrimSpace(input.AuthorizationSource))
	if userID == "" || input.ProjectID == "" || input.Name == "" ||
		input.AuthorityName == "" || len(input.Name) > 160 ||
		len(input.AuthorityName) > 240 || len(input.AuthorizationReference) > 1024 ||
		len(input.AuthorizationNote) > 4000 || !input.Confirmed ||
		len(input.Scopes) == 0 || len(input.Scopes) > 200 ||
		input.ValidFrom.IsZero() || (input.ValidUntil != nil && !input.ValidUntil.After(input.ValidFrom)) {
		return Authorization{}, ErrAuthorizationInvalid
	}
	if input.AuthorizationSource == "" {
		input.AuthorizationSource = "USER_ATTESTATION"
	}
	if input.AuthorizationSource != "USER_ATTESTATION" && input.AuthorizationSource != "DOCUMENT_REFERENCE" {
		return Authorization{}, ErrAuthorizationInvalid
	}
	if input.AuthorizationSource == "DOCUMENT_REFERENCE" && input.AuthorizationReference == "" {
		return Authorization{}, fmt.Errorf("%w: document reference is required", ErrAuthorizationInvalid)
	}

	scopes := make([]AuthorizationScope, 0, len(input.Scopes))
	seen := make(map[string]struct{}, len(input.Scopes))
	includeCount := 0
	for _, scopeInput := range input.Scopes {
		scope, err := normalizeAuthorizationScope(scopeInput)
		if err != nil {
			return Authorization{}, err
		}
		key := scope.Action + "|" + scope.TargetType + "|" + scope.NormalizedValue
		if _, duplicate := seen[key]; duplicate {
			return Authorization{}, fmt.Errorf("%w: duplicate authorization scope", ErrAuthorizationInvalid)
		}
		seen[key] = struct{}{}
		if scope.Action == "INCLUDE" {
			includeCount++
		}
		scopes = append(scopes, scope)
	}
	if includeCount == 0 {
		return Authorization{}, fmt.Errorf("%w: at least one INCLUDE scope is required", ErrAuthorizationInvalid)
	}
	return s.repository.CreateAuthorization(ctx, userID, input, scopes)
}

func (s *Service) ListAuthorizations(ctx context.Context, userID, projectID string) ([]Authorization, error) {
	if userID == "" || projectID == "" {
		return nil, ErrInvalidInput
	}
	return s.repository.ListAuthorizations(ctx, userID, projectID)
}

func (s *Service) ActivateAuthorization(ctx context.Context, userID, projectID, authorizationID string) (Authorization, error) {
	if userID == "" || projectID == "" || authorizationID == "" {
		return Authorization{}, ErrInvalidInput
	}
	return s.repository.ActivateAuthorization(ctx, userID, projectID, authorizationID)
}

func (s *Service) SetEngagementReady(ctx context.Context, userID, projectID, engagementID, authorizationID string) (Engagement, error) {
	if userID == "" || projectID == "" || engagementID == "" || authorizationID == "" {
		return Engagement{}, ErrInvalidInput
	}
	return s.repository.SetEngagementReady(ctx, userID, projectID, engagementID, authorizationID)
}

func normalizeAuthorizationScope(input AuthorizationScopeInput) (AuthorizationScope, error) {
	targetType := strings.ToUpper(strings.TrimSpace(input.TargetType))
	targetValue := strings.TrimSpace(input.TargetValue)
	action := strings.ToUpper(strings.TrimSpace(input.Action))
	if targetValue == "" || len(targetValue) > 2048 || (action != "INCLUDE" && action != "EXCLUDE") {
		return AuthorizationScope{}, ErrAuthorizationInvalid
	}
	if input.Constraints == nil {
		input.Constraints = map[string]any{}
	}
	var normalized string
	switch targetType {
	case "DOMAIN", "SUBDOMAIN":
		normalized = strings.TrimSuffix(strings.ToLower(targetValue), ".")
		if strings.Contains(normalized, "*") || strings.Contains(normalized, "/") || net.ParseIP(normalized) != nil {
			return AuthorizationScope{}, fmt.Errorf("%w: wildcard or non-domain value is not allowed for exact domain scopes", ErrAuthorizationInvalid)
		}
		if err := validateDomainName(normalized); err != nil {
			return AuthorizationScope{}, err
		}
	case "IP":
		ip := net.ParseIP(targetValue)
		if ip == nil {
			return AuthorizationScope{}, fmt.Errorf("%w: IP target must be a valid IP address", ErrAuthorizationInvalid)
		}
		normalized = ip.String()
	case "CIDR":
		_, network, err := net.ParseCIDR(targetValue)
		if err != nil {
			return AuthorizationScope{}, fmt.Errorf("%w: CIDR target must be a valid network", ErrAuthorizationInvalid)
		}
		normalized = network.String()
	case "URL", "API_ENDPOINT":
		parsed, err := url.Parse(targetValue)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
			parsed.Hostname() == "" || parsed.User != nil || parsed.Fragment != "" {
			return AuthorizationScope{}, fmt.Errorf("%w: URL scope must be an absolute HTTP(S) URL without credentials or fragments", ErrAuthorizationInvalid)
		}
		parsed.Scheme = strings.ToLower(parsed.Scheme)
		parsed.Host = strings.ToLower(parsed.Host)
		if parsed.Path == "" {
			parsed.Path = "/"
		}
		normalized = parsed.String()
	case "MOBILE_APP", "MINI_PROGRAM", "CLOUD_RESOURCE", "ENVIRONMENT":
		if strings.ContainsAny(targetValue, "\r\n\t") {
			return AuthorizationScope{}, ErrAuthorizationInvalid
		}
		normalized = targetValue
	default:
		return AuthorizationScope{}, fmt.Errorf("%w: unsupported authorization target type %s", ErrAuthorizationInvalid, targetType)
	}
	if err := validateAuthorizationConstraints(input.Constraints); err != nil {
		return AuthorizationScope{}, err
	}
	return AuthorizationScope{
		TargetType: targetType, TargetValue: targetValue,
		NormalizedValue: normalized, Action: action,
		Constraints: input.Constraints,
	}, nil
}

func validateDomainName(value string) error {
	if value == "" || len(value) > 253 {
		return ErrAuthorizationInvalid
	}
	for _, label := range strings.Split(value, ".") {
		if !domainLabelPattern.MatchString(label) {
			return fmt.Errorf("%w: invalid domain label", ErrAuthorizationInvalid)
		}
	}
	return nil
}

func validateAuthorizationConstraints(value map[string]any) error {
	if len(value) > 32 {
		return ErrAuthorizationInvalid
	}
	allowed := map[string]struct{}{
		"protocols": {}, "ports": {}, "path_prefixes": {},
		"environment": {}, "engagement_ids": {}, "match_mode": {},
		"notes": {},
	}
	for key := range value {
		if _, ok := allowed[key]; !ok {
			return fmt.Errorf("%w: unsupported scope constraint %q", ErrAuthorizationInvalid, key)
		}
	}
	if mode, ok := value["match_mode"].(string); ok && mode != "EXACT" && mode != "PATH_PREFIX" && mode != "SUBDOMAIN" {
		return ErrAuthorizationInvalid
	}
	return nil
}

func authorizationValidity(input CreateAuthorizationInput, now time.Time) error {
	if now.Before(input.ValidFrom) {
		return ErrAuthorizationNotReady
	}
	if input.ValidUntil != nil && !now.Before(*input.ValidUntil) {
		return ErrAuthorizationNotReady
	}
	return nil
}

func ensureAuthorizationReference(input CreateAuthorizationInput) error {
	if input.AuthorizationSource == "DOCUMENT_REFERENCE" && strings.TrimSpace(input.AuthorizationReference) == "" {
		return ErrAuthorizationInvalid
	}
	return nil
}

func newAuthorizationScopeID() (string, error) {
	return identity.NewUUID()
}

func (s *Service) CheckProjectPermission(ctx context.Context, userID, projectID string, permissionKeys ...string) error {
	if userID == "" || projectID == "" || len(permissionKeys) == 0 {
		return ErrInvalidInput
	}
	return s.repository.CheckProjectPermission(ctx, userID, projectID, permissionKeys...)
}
