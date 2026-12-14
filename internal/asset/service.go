package asset

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"

	"github.com/shihao101/guiche/internal/identity"
)

var (
	ErrRepositoryRequired = errors.New("asset repository is required")
	ErrInvalidInput = errors.New("asset input is invalid")
	ErrDuplicate = errors.New("asset already exists in this project")
	ErrNotFound = errors.New("asset not found")
)

var dnsLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

type Service struct { repository Repository }

func NewService(repository Repository) (*Service, error) {
	if repository == nil { return nil, ErrRepositoryRequired }
	return &Service{repository: repository}, nil
}

func (s *Service) Create(ctx context.Context, input CreateInput) (Asset, error) {
	input.ProjectID = strings.TrimSpace(input.ProjectID)
	input.EngagementID = strings.TrimSpace(input.EngagementID)
	input.AssetType = strings.ToUpper(strings.TrimSpace(input.AssetType))
	input.Domain = strings.ToUpper(strings.TrimSpace(input.Domain))
	input.Name = strings.TrimSpace(input.Name)
	input.Identifier = strings.TrimSpace(input.Identifier)
	input.Criticality = strings.ToUpper(strings.TrimSpace(input.Criticality))
	if input.ProjectID == "" || input.AssetType == "" || input.Domain == "" ||
		input.Name == "" || input.Identifier == "" || len(input.Name) > 240 ||
		len(input.Identifier) > 2048 || input.RiskPriority < 0 || input.RiskPriority > 100 {
		return Asset{}, ErrInvalidInput
	}
	if !validDomain(input.Domain) || !validAssetType(input.AssetType) {
		return Asset{}, ErrInvalidInput
	}
	if input.Criticality == "" { input.Criticality = "UNKNOWN" }
	if !validCriticality(input.Criticality) { return Asset{}, ErrInvalidInput }
	normalized, err := normalizeIdentifier(input.AssetType, input.Identifier)
	if err != nil { return Asset{}, err }
	if input.Metadata == nil { input.Metadata = map[string]any{} }
	encoded, err := json.Marshal(input.Metadata)
	if err != nil || len(encoded) > 8192 { return Asset{}, ErrInvalidInput }
	for key := range input.Metadata {
		if strings.TrimSpace(key) == "" || len(key) > 80 { return Asset{}, ErrInvalidInput }
	}
	id, err := identity.NewUUID()
	if err != nil { return Asset{}, err }
	engagementID := (*string)(nil)
	if input.EngagementID != "" {
		engagementID = &input.EngagementID
	}
	item := Asset{
		ID: id, ProjectID: input.ProjectID, EngagementID: engagementID,
		AssetType: input.AssetType, Domain: input.Domain, Name: input.Name,
		Identifier: input.Identifier, NormalizedIdentifier: normalized,
		SourceType: "USER_INPUT", AuthorizationStatus: "UNKNOWN",
		Criticality: input.Criticality, RiskPriority: input.RiskPriority,
		Status: "ACTIVE", Metadata: input.Metadata,
	}
	return s.repository.Create(ctx, item)
}

func (s *Service) List(ctx context.Context, projectID string, filter Filter) ([]Asset, error) {
	if strings.TrimSpace(projectID) == "" { return nil, ErrInvalidInput }
	filter.AssetType = strings.ToUpper(strings.TrimSpace(filter.AssetType))
	filter.Domain = strings.ToUpper(strings.TrimSpace(filter.Domain))
	filter.AuthorizationStatus = strings.ToUpper(strings.TrimSpace(filter.AuthorizationStatus))
	if filter.Limit <= 0 { filter.Limit = 100 }
	if filter.Limit > 500 { return nil, ErrInvalidInput }
	if filter.AssetType != "" && !validAssetType(filter.AssetType) { return nil, ErrInvalidInput }
	if filter.Domain != "" && !validDomain(filter.Domain) { return nil, ErrInvalidInput }
	switch filter.AuthorizationStatus {
	case "", "UNKNOWN", "IN_SCOPE", "OUT_OF_SCOPE", "EXCLUDED", "PENDING_APPROVAL":
	default: return nil, ErrInvalidInput
	}
	return s.repository.List(ctx, projectID, filter)
}

func (s *Service) CreateRelation(ctx context.Context, input CreateRelationInput) (Relation, error) {
	input.ProjectID = strings.TrimSpace(input.ProjectID)
	input.SourceID = strings.TrimSpace(input.SourceID)
	input.TargetID = strings.TrimSpace(input.TargetID)
	input.Relation = strings.ToUpper(strings.TrimSpace(input.Relation))
	input.Confidence = strings.ToUpper(strings.TrimSpace(input.Confidence))
	input.SourceRef = strings.TrimSpace(input.SourceRef)
	if input.ProjectID == "" || input.SourceID == "" || input.TargetID == "" ||
		input.SourceID == input.TargetID || input.SourceRef == "" || len(input.SourceRef) > 1024 ||
		!validRelation(input.Relation) || !validConfidence(input.Confidence) {
		return Relation{}, ErrInvalidInput
	}
	id, err := identity.NewUUID()
	if err != nil { return Relation{}, err }
	return s.repository.CreateRelation(ctx, Relation{
		ID: id, ProjectID: input.ProjectID, SourceID: input.SourceID, TargetID: input.TargetID,
		Relation: input.Relation, Confidence: input.Confidence, SourceRef: input.SourceRef,
	})
}

func (s *Service) ListRelations(ctx context.Context, projectID, assetID string) ([]Relation, error) {
	if strings.TrimSpace(projectID) == "" || strings.TrimSpace(assetID) == "" { return nil, ErrInvalidInput }
	return s.repository.ListRelations(ctx, projectID, assetID)
}

func normalizeIdentifier(assetType, value string) (string, error) {
	switch assetType {
	case "IP":
		ip := net.ParseIP(value)
		if ip == nil { return "", ErrInvalidInput }
		return ip.String(), nil
	case "DOMAIN", "SUBDOMAIN":
		host := strings.TrimSuffix(strings.ToLower(value), ".")
		if host == "" || len(host) > 253 || strings.ContainsAny(host, "/?#@:") { return "", ErrInvalidInput }
		for _, label := range strings.Split(host, ".") {
			if !dnsLabel.MatchString(label) { return "", ErrInvalidInput }
		}
		return host, nil
	case "URL", "API_ENDPOINT":
		parsed, err := url.Parse(value)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
			parsed.Hostname() == "" || parsed.User != nil || parsed.Fragment != "" {
			return "", fmt.Errorf("%w: URL identifier must be absolute HTTP(S) without credentials or fragments", ErrInvalidInput)
		}
		parsed.Scheme = strings.ToLower(parsed.Scheme)
		parsed.Host = strings.ToLower(parsed.Host)
		if parsed.Path == "" { parsed.Path = "/" }
		return parsed.String(), nil
	default:
		if strings.ContainsAny(value, "\r\n\t") { return "", ErrInvalidInput }
		return value, nil
	}
}

func validAssetType(v string) bool {
	switch v {
	case "DOMAIN", "SUBDOMAIN", "IP", "URL", "API_ENDPOINT", "API_SERVICE",
		"CLOUD_RESOURCE", "MOBILE_APP", "MINI_PROGRAM", "LLM_APP", "SOURCE_CODE",
		"ENVIRONMENT", "HOST", "SERVICE", "REPOSITORY", "IDENTITY":
		return true
	default: return false
	}
}

func validDomain(v string) bool {
	switch v {
	case "WEB", "API", "CLOUD", "MOBILE_APP", "MINI_PROGRAM", "LLM", "GENERAL":
		return true
	default: return false
	}
}

func validCriticality(v string) bool {
	switch v {
	case "CRITICAL", "HIGH", "MEDIUM", "LOW", "UNKNOWN": return true
	default: return false
	}
}

func validRelation(v string) bool {
	switch v {
	case "CONTAINS", "DEPENDS_ON", "CALLS", "HOSTED_ON", "DEPLOYED_IN",
		"AUTHENTICATES_TO", "USES_IDENTITY", "STORES_DATA_IN", "EXPOSES",
		"INTEGRATES_WITH", "BELONGS_TO", "DERIVED_FROM": return true
	default: return false
	}
}

func validConfidence(v string) bool {
	return v == "HIGH" || v == "MEDIUM" || v == "LOW"
}
