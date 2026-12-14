package activity

import (
	"context"
	"time"

	"github.com/shihao101/guiche/internal/project"
)

type Event struct {
	ID           string         `json:"id"`
	ProjectID    string         `json:"project_id"`
	EngagementID string         `json:"engagement_id,omitempty"`
	TaskID       string         `json:"task_id,omitempty"`
	AgentRunID   string         `json:"agent_run_id,omitempty"`
	ToolRunID    string         `json:"tool_run_id,omitempty"`
	Sequence     int64          `json:"sequence"`
	Type         string         `json:"event_type"`
	Severity     string         `json:"severity"`
	Summary      string         `json:"summary"`
	Detail       map[string]any `json:"detail"`
	OccurredAt   time.Time      `json:"occurred_at"`
}

type Repository interface {
	ListProjectEvents(ctx context.Context, projectID string, afterSequence int64, limit int) ([]Event, error)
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

func (s *Service) ListProjectEvents(
	ctx context.Context,
	userID, projectID string,
	afterSequence int64,
	limit int,
) ([]Event, error) {
	if userID == "" || projectID == "" || afterSequence < 0 {
		return nil, ErrInvalidQuery
	}
	if err := s.projects.CheckProjectPermission(
		ctx, userID, projectID,
		"project.read", "assessment.read", "assessment.execute", "assessment.manage",
	); err != nil {
		return nil, ErrForbidden
	}
	return s.repository.ListProjectEvents(ctx, projectID, afterSequence, limit)
}

var (
	ErrDependenciesRequired = project.ErrInvalidInput
	ErrInvalidQuery          = project.ErrInvalidInput
	ErrForbidden             = project.ErrForbidden
)
