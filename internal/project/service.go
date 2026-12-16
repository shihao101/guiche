package project

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/shihao101/guiche/internal/identity"
)

var (
	ErrForbidden    = errors.New("project operation is not permitted")
	ErrNotFound     = errors.New("project or workspace not found")
	ErrInvalidInput = errors.New("invalid project input")
)

type Service struct {
	repository Repository
	storage    *StorageManager
}

func NewService(repository Repository, storage *StorageManager) (*Service, error) {
	if repository == nil || storage == nil {
		return nil, errors.New("project repository and storage manager are required")
	}
	return &Service{repository: repository, storage: storage}, nil
}

func (s *Service) ListWorkspaces(ctx context.Context, userID string) ([]Workspace, error) {
	if userID == "" {
		return nil, ErrForbidden
	}
	return s.repository.ListWorkspaces(ctx, userID)
}

func (s *Service) CreateProject(ctx context.Context, userID string, input CreateProjectInput) (Project, error) {
	input.Name = strings.TrimSpace(input.Name)
	input.Description = strings.TrimSpace(input.Description)
	if userID == "" || input.WorkspaceID == "" || input.Name == "" ||
		len(input.Name) > 160 || len(input.Description) > 4000 ||
		len(input.StoragePath) > 4096 {
		return Project{}, ErrInvalidInput
	}
	if err := s.repository.CanCreateProject(ctx, userID, input.WorkspaceID); err != nil {
		return Project{}, err
	}

	projectID, err := identity.NewUUID()
	if err != nil {
		return Project{}, fmt.Errorf("generate project ID: %w", err)
	}
	storageKey, err := identity.NewUUID()
	if err != nil {
		return Project{}, fmt.Errorf("generate project storage key: %w", err)
	}
	now := time.Now().UTC()
	createdAt := now.Format(time.RFC3339Nano)
	storage, err := s.storage.Create(projectID, input.Name, input.Description, input.StoragePath, createdAt)
	if err != nil {
		return Project{}, err
	}

	project := Project{
		ID: projectID, WorkspaceID: input.WorkspaceID, Name: input.Name,
		Description: input.Description, StorageKey: storageKey,
		Status: "ACTIVE", CreatedAt: now, UpdatedAt: now,
	}
	if err := s.repository.CreateProject(ctx, project, userID, storage); err != nil {
		if cleanupErr := s.storage.Remove(storage); cleanupErr != nil {
			return Project{}, fmt.Errorf("create project: %w; cleanup newly created project directory failed: %v", err, cleanupErr)
		}
		return Project{}, err
	}
	return project, nil
}

func (s *Service) ListProjects(ctx context.Context, userID, workspaceID string) ([]Project, error) {
	if userID == "" || workspaceID == "" {
		return nil, ErrInvalidInput
	}
	return s.repository.ListProjects(ctx, userID, workspaceID)
}

func (s *Service) GetProject(ctx context.Context, userID, projectID string) (Project, error) {
	if userID == "" || projectID == "" {
		return Project{}, ErrInvalidInput
	}
	return s.repository.GetProject(ctx, userID, projectID)
}

// RequireProjectPermission exposes the same workspace/project membership
// check used by project operations to other project-scoped services.
func (s *Service) RequireProjectPermission(ctx context.Context, userID, projectID string, permissionKeys ...string) error {
	if userID == "" || projectID == "" || len(permissionKeys) == 0 {
		return ErrInvalidInput
	}
	for _, key := range permissionKeys {
		if strings.TrimSpace(key) == "" {
			return ErrInvalidInput
		}
	}
	return s.repository.CheckProjectPermission(ctx, userID, projectID, permissionKeys...)
}

func (s *Service) UpdateProject(ctx context.Context, input UpdateProjectInput) (Project, error) {
	input.Name = strings.TrimSpace(input.Name)
	input.Description = strings.TrimSpace(input.Description)
	if input.UserID == "" || input.ProjectID == "" || input.Name == "" ||
		len(input.Name) > 160 || len(input.Description) > 4000 {
		return Project{}, ErrInvalidInput
	}
	return s.repository.UpdateProject(ctx, input)
}

func (s *Service) CreateEngagement(ctx context.Context, userID string, input CreateEngagementInput) (Engagement, error) {
	input.Name = strings.TrimSpace(input.Name)
	input.Description = strings.TrimSpace(input.Description)
	if userID == "" || input.ProjectID == "" || input.Name == "" ||
		len(input.Name) > 160 || len(input.Description) > 4000 ||
		len(input.Domains) == 0 || len(input.Domains) > 6 {
		return Engagement{}, ErrInvalidInput
	}
	return s.repository.CreateEngagement(ctx, userID, input)
}

func (s *Service) ListEngagements(ctx context.Context, userID, projectID string) ([]Engagement, error) {
	if userID == "" || projectID == "" {
		return nil, ErrInvalidInput
	}
	return s.repository.ListEngagements(ctx, userID, projectID)
}
