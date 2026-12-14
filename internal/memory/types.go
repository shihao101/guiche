package memory

import (
	"context"
	"strings"
	"time"

	"github.com/shihao101/guiche/internal/project"
)

type Record struct {
	ID              string         `json:"id"`
	ScopeType       string         `json:"scope_type"`
	ScopeID         string         `json:"scope_id,omitempty"`
	ProjectID       string         `json:"project_id,omitempty"`
	RuntimeRunID    string         `json:"runtime_run_id,omitempty"`
	TaskID          string         `json:"task_id,omitempty"`
	RuntimeTurnID   string         `json:"runtime_turn_id,omitempty"`
	MemoryType      string         `json:"memory_type"`
	Title           string         `json:"title"`
	Content         string         `json:"content"`
	SourceType      string         `json:"source_type"`
	SourceReference string         `json:"source_reference"`
	Confidence      float64        `json:"confidence"`
	TrustLevel      string         `json:"trust_level"`
	Status          string         `json:"status"`
	Version         int            `json:"version"`
	Metadata        map[string]any `json:"metadata"`
	CreatedAt       time.Time      `json:"created_at"`
	UpdatedAt       time.Time      `json:"updated_at"`
}

type SearchInput struct {
	UserID       string
	ProjectID    string
	RuntimeRunID string
	TaskID       string
	RuntimeTurnID string
	Query        string
	Limit        int
}

type CandidateInput struct {
	ScopeType       string
	ScopeID         string
	UserID          string
	ProjectID       string
	RuntimeRunID    string
	TaskID          string
	RuntimeTurnID   string
	MemoryType      string
	Title           string
	Content         string
	SourceType      string
	SourceReference string
	Confidence      float64
	TrustLevel      string
	Metadata        map[string]any
	Reason          string
}

type Repository interface {
	Retrieve(ctx context.Context, input SearchInput) ([]Record, error)
	CreateCandidate(ctx context.Context, input CandidateInput) (Record, error)
	ReviewCandidate(ctx context.Context, reviewerUserID, projectID, candidateID, decision, reason string) error
}

type ProjectAuthorizer interface {
	CheckProjectPermission(ctx context.Context, userID, projectID string, permissionKeys ...string) error
}

type Service struct {
	repository Repository
	projects   ProjectAuthorizer
}

func NewService(repository Repository, projects ProjectAuthorizer) (*Service, error) {
	if repository == nil || projects == nil {
		return nil, ErrDependenciesRequired
	}
	return &Service{repository: repository, projects: projects}, nil
}

func (s *Service) Retrieve(ctx context.Context, input SearchInput) ([]Record, error) {
	input.Query = normalize(input.Query, 2000)
	if input.UserID == "" || input.ProjectID == "" || input.RuntimeRunID == "" || input.Query == "" {
		return nil, ErrInvalidInput
	}
	if err := s.projects.CheckProjectPermission(
		ctx, input.UserID, input.ProjectID,
		"project.read", "assessment.read", "assessment.execute", "assessment.manage",
	); err != nil {
		return nil, ErrForbidden
	}
	if input.Limit <= 0 || input.Limit > 30 {
		input.Limit = 10
	}
	return s.repository.Retrieve(ctx, input)
}

func (s *Service) CreateCandidate(ctx context.Context, input CandidateInput) (Record, error) {
	input.Title = normalize(input.Title, 240)
	input.Content = normalize(input.Content, 6000)
	input.Reason = normalize(input.Reason, 2000)
	input.MemoryType = normalize(input.MemoryType, 80)
	if input.UserID == "" || input.ProjectID == "" || input.Title == "" || input.Content == "" ||
		input.Reason == "" || input.MemoryType == "" || !validScope(input) ||
		!validSource(input.SourceType) || !validTrust(input.TrustLevel) ||
		input.Confidence < 0 || input.Confidence > 1 {
		return Record{}, ErrInvalidInput
	}
	if err := s.projects.CheckProjectPermission(
		ctx, input.UserID, input.ProjectID, "assessment.execute", "assessment.manage",
	); err != nil {
		return Record{}, ErrForbidden
	}
	return s.repository.CreateCandidate(ctx, input)
}

func (s *Service) ReviewCandidate(
	ctx context.Context,
	reviewerUserID, projectID, candidateID, decision, reason string,
) error {
	if reviewerUserID == "" || projectID == "" || candidateID == "" ||
		(decision != "APPROVED" && decision != "REJECTED") {
		return ErrInvalidInput
	}
	if err := s.projects.CheckProjectPermission(
		ctx, reviewerUserID, projectID, "assessment.manage", "project.manage",
	); err != nil {
		return ErrForbidden
	}
	return s.repository.ReviewCandidate(ctx, reviewerUserID, projectID, candidateID, decision, normalize(reason, 2000))
}

func validScope(input CandidateInput) bool {
	switch input.ScopeType {
	case "TURN":
		return input.ScopeID != "" && input.RuntimeTurnID != "" && input.RuntimeRunID != "" && input.TaskID != ""
	case "TASK":
		return input.ScopeID != "" && input.TaskID != "" && input.RuntimeRunID != ""
	case "RUN":
		return input.ScopeID != "" && input.RuntimeRunID != ""
	case "PROJECT":
		return input.ScopeID == input.ProjectID
	case "GLOBAL":
		return input.ScopeID == ""
	default:
		return false
	}
}

func validSource(value string) bool {
	switch value {
	case "USER_INPUT", "DATABASE_RECORD", "TOOL_RESULT", "VERIFIED_EVIDENCE",
		"LLM_SUMMARY", "KNOWLEDGE_REFERENCE", "SYSTEM_EVENT", "MANUAL_CONFIRMATION":
		return true
	default:
		return false
	}
}

func validTrust(value string) bool {
	switch value {
	case "T1", "T2", "T3", "T4", "T5":
		return true
	default:
		return false
	}
}

func normalize(value string, maximum int) string {
	value = strings.TrimSpace(value)
	runes := []rune(value)
	if len(runes) > maximum {
		return string(runes[:maximum])
	}
	return value
}

var (
	ErrDependenciesRequired = project.ErrInvalidInput
	ErrInvalidInput          = project.ErrInvalidInput
	ErrForbidden             = project.ErrForbidden
	ErrNotFound              = project.ErrNotFound
)
