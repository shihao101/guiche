package knowledge

import (
	"context"
	"strings"
	"time"

	"github.com/shihao101/guiche/internal/project"
)

type Snippet struct {
	ChunkID       string         `json:"chunk_id"`
	DocumentID    string         `json:"document_id"`
	SourceID      string         `json:"source_id"`
	SourceName    string         `json:"source_name"`
	SourceScope   string         `json:"source_scope"`
	Domain        string         `json:"domain"`
	Category      string         `json:"category"`
	Title         string         `json:"title"`
	Content       string         `json:"content"`
	ContentHash   string         `json:"content_hash"`
	SourceVersion string         `json:"source_version"`
	TrustLevel    string         `json:"trust_level"`
	Relevance     float64        `json:"relevance_score"`
	Location      map[string]any `json:"location"`
	Applicability map[string]any `json:"applicability"`
	VerifiedAt    *time.Time     `json:"verified_at,omitempty"`
}

type SearchInput struct {
	UserID       string
	ProjectID    string
	EngagementID string
	RuntimeRunID string
	TaskID       string
	AgentRunID   string
	Domain       string
	Query        string
	Limit        int
}

type ReferenceRepository interface {
	Search(ctx context.Context, input SearchInput) ([]Snippet, error)
	RecordReferences(ctx context.Context, input SearchInput, snippets []Snippet) error
}

type ProjectAuthorizer interface {
	CheckProjectPermission(ctx context.Context, userID, projectID string, permissionKeys ...string) error
}

type Service struct {
	repository ReferenceRepository
	projects   ProjectAuthorizer
}

func NewService(repository ReferenceRepository, projects ProjectAuthorizer) (*Service, error) {
	if repository == nil || projects == nil {
		return nil, ErrDependenciesRequired
	}
	return &Service{repository: repository, projects: projects}, nil
}

func (s *Service) Search(ctx context.Context, input SearchInput) ([]Snippet, error) {
	input.Query = normalizeQuery(input.Query)
	input.Domain = normalizeDomain(input.Domain)
	if input.UserID == "" || input.ProjectID == "" || input.Query == "" {
		return nil, ErrInvalidInput
	}
	if err := s.projects.CheckProjectPermission(
		ctx, input.UserID, input.ProjectID,
		"project.read", "assessment.read", "assessment.execute", "assessment.manage",
	); err != nil {
		return nil, ErrForbidden
	}
	if input.Limit <= 0 || input.Limit > 20 {
		input.Limit = 8
	}
	items, err := s.repository.Search(ctx, input)
	if err != nil {
		return nil, err
	}
	return items, nil
}

func (s *Service) RecordReferences(ctx context.Context, input SearchInput, snippets []Snippet) error {
	if len(snippets) == 0 {
		return nil
	}
	if input.UserID == "" || input.ProjectID == "" || input.RuntimeRunID == "" || input.TaskID == "" {
		return ErrInvalidInput
	}
	if err := s.projects.CheckProjectPermission(
		ctx, input.UserID, input.ProjectID,
		"project.read", "assessment.read", "assessment.execute", "assessment.manage",
	); err != nil {
		return ErrForbidden
	}
	return s.repository.RecordReferences(ctx, input, snippets)
}

func normalizeQuery(value string) string {
	value = strings.TrimSpace(value)
	runes := []rune(value)
	if len(runes) > 2000 {
		value = string(runes[:2000])
	}
	return value
}

func normalizeDomain(value string) string {
	return strings.ToUpper(strings.TrimSpace(value))
}

var (
	ErrDependenciesRequired = project.ErrInvalidInput
	ErrInvalidInput          = project.ErrInvalidInput
	ErrForbidden             = project.ErrForbidden
)
