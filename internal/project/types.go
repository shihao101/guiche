package project

import (
	"context"
	"time"
)

type Workspace struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
}

type Project struct {
	ID          string    `json:"id"`
	WorkspaceID string    `json:"workspace_id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	StorageKey  string    `json:"storage_key"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type CreateProjectInput struct {
	WorkspaceID string `json:"workspace_id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	StoragePath string `json:"storage_path"`
}

type UpdateProjectInput struct {
	ProjectID   string
	UserID      string
	Name        string
	Description string
}

type AuthorizationScopeInput struct {
	TargetType  string         `json:"target_type"`
	TargetValue string         `json:"target_value"`
	Action      string         `json:"action"`
	Constraints map[string]any `json:"constraints"`
}

type AuthorizationScope struct {
	ID              string         `json:"id"`
	TargetType      string         `json:"target_type"`
	TargetValue     string         `json:"target_value"`
	NormalizedValue string         `json:"normalized_value"`
	Action          string         `json:"action"`
	Constraints     map[string]any `json:"constraints"`
}

type CreateAuthorizationInput struct {
	ProjectID              string
	Name                   string
	AuthorityName          string
	AuthorizationReference string
	AuthorizationSource    string
	AuthorizationNote      string
	ValidFrom              time.Time
	ValidUntil             *time.Time
	Confirmed              bool
	Scopes                 []AuthorizationScopeInput
}

type Authorization struct {
	ID                     string               `json:"id"`
	ProjectID              string               `json:"project_id"`
	Name                   string               `json:"name"`
	AuthorityName          string               `json:"authority_name"`
	AuthorizationReference string               `json:"authorization_reference"`
	AuthorizationSource    string               `json:"authorization_source"`
	AuthorizationNote      string               `json:"authorization_note"`
	Status                 string               `json:"status"`
	ValidFrom              time.Time            `json:"valid_from"`
	ValidUntil             *time.Time           `json:"valid_until,omitempty"`
	ConfirmedAt            *time.Time           `json:"confirmed_at,omitempty"`
	Scopes                 []AuthorizationScope `json:"scopes"`
	CreatedAt              time.Time            `json:"created_at"`
}

type ProjectRepository interface {
	ListWorkspaces(ctx context.Context, userID string) ([]Workspace, error)
	CanCreateProject(ctx context.Context, userID, workspaceID string) error
	CreateProject(ctx context.Context, project Project, userID string, storage StorageIdentity) error
	ListProjects(ctx context.Context, userID, workspaceID string) ([]Project, error)
	GetProject(ctx context.Context, userID, projectID string) (Project, error)
	UpdateProject(ctx context.Context, input UpdateProjectInput) (Project, error)
}

type CreateEngagementInput struct {
	ProjectID       string
	Name            string
	Description     string
	AuthorizationID string
	Domains         []string
}

type Engagement struct {
	ID              string    `json:"id"`
	ProjectID       string    `json:"project_id"`
	Name            string    `json:"name"`
	Description     string    `json:"description"`
	AuthorizationID string    `json:"authorization_id,omitempty"`
	Domains         []string  `json:"domains"`
	Status          string    `json:"status"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type EngagementRepository interface {
	CreateEngagement(ctx context.Context, userID string, input CreateEngagementInput) (Engagement, error)
	ListEngagements(ctx context.Context, userID, projectID string) ([]Engagement, error)
}

type AuthorizationRepository interface {
	CheckProjectPermission(ctx context.Context, userID, projectID string, permissionKeys ...string) error
	CreateAuthorization(ctx context.Context, userID string, input CreateAuthorizationInput, scopes []AuthorizationScope) (Authorization, error)
	ListAuthorizations(ctx context.Context, userID, projectID string) ([]Authorization, error)
	ActivateAuthorization(ctx context.Context, userID, projectID, authorizationID string) (Authorization, error)
	SetEngagementReady(ctx context.Context, userID, projectID, engagementID, authorizationID string) (Engagement, error)
}

type Repository interface {
	ProjectRepository
	EngagementRepository
	AuthorizationRepository
}
