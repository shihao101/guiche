package project

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresRepository(pool *pgxpool.Pool) (*PostgresRepository, error) {
	if pool == nil {
		return nil, errors.New("PostgreSQL pool is required")
	}
	return &PostgresRepository{pool: pool}, nil
}

func (r *PostgresRepository) ListWorkspaces(ctx context.Context, userID string) ([]Workspace, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT w.id::text, w.name, w.description, w.status, w.created_at
		FROM workspaces w
		JOIN workspace_members wm ON wm.workspace_id = w.id
		JOIN role_permissions rp ON rp.role_id = wm.role_id
		JOIN permissions permission ON permission.id = rp.permission_id
		WHERE wm.user_id = $1
		  AND wm.status = 'ACTIVE'
		  AND w.status = 'ACTIVE'
		  AND permission.permission_key = 'workspace.read'
		ORDER BY w.created_at, w.id
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("list user workspaces: %w", err)
	}
	defer rows.Close()

	workspaces := make([]Workspace, 0)
	for rows.Next() {
		var item Workspace
		if err := rows.Scan(&item.ID, &item.Name, &item.Description, &item.Status, &item.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan workspace: %w", err)
		}
		workspaces = append(workspaces, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate workspaces: %w", err)
	}
	return workspaces, nil
}

func (r *PostgresRepository) CanCreateProject(ctx context.Context, userID, workspaceID string) error {
	var allowed bool
	err := r.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM workspace_members wm
			JOIN role_permissions rp ON rp.role_id = wm.role_id
			JOIN permissions permission ON permission.id = rp.permission_id
			WHERE wm.user_id = $1
			  AND wm.workspace_id = $2
			  AND wm.status = 'ACTIVE'
			  AND permission.permission_key = 'project.create'
		)
	`, userID, workspaceID).Scan(&allowed)
	if err != nil {
		return fmt.Errorf("check project creation permission: %w", err)
	}
	if !allowed {
		return ErrForbidden
	}
	return nil
}

func (r *PostgresRepository) ListProjects(ctx context.Context, userID, workspaceID string) ([]Project, error) {
	rows, err := r.pool.Query(ctx, projectSelect+`
		WHERE p.workspace_id = $2
		  AND p.status <> 'DELETING'
		  AND (
			EXISTS (
				SELECT 1
				FROM workspace_members wm
				JOIN role_permissions rp ON rp.role_id = wm.role_id
				JOIN permissions permission ON permission.id = rp.permission_id
				WHERE wm.workspace_id = p.workspace_id
				  AND wm.user_id = $1
				  AND wm.status = 'ACTIVE'
				  AND permission.permission_key = 'project.read'
			)
			OR EXISTS (
				SELECT 1
				FROM project_members pm
				JOIN role_permissions rp ON rp.role_id = pm.role_id
				JOIN permissions permission ON permission.id = rp.permission_id
				WHERE pm.project_id = p.id
				  AND pm.user_id = $1
				  AND pm.status = 'ACTIVE'
				  AND permission.permission_key = 'project.read'
			)
		  )
		ORDER BY p.created_at DESC, p.id
	`, userID, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	defer rows.Close()

	projects := make([]Project, 0)
	for rows.Next() {
		item, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		projects = append(projects, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate projects: %w", err)
	}
	return projects, nil
}

func (r *PostgresRepository) GetProject(ctx context.Context, userID, projectID string) (Project, error) {
	item, err := scanProject(r.pool.QueryRow(ctx, projectSelect+`
		WHERE p.id = $2
		  AND p.status <> 'DELETING'
		  AND (
			EXISTS (
				SELECT 1
				FROM workspace_members wm
				JOIN role_permissions rp ON rp.role_id = wm.role_id
				JOIN permissions permission ON permission.id = rp.permission_id
				WHERE wm.workspace_id = p.workspace_id
				  AND wm.user_id = $1
				  AND wm.status = 'ACTIVE'
				  AND permission.permission_key = 'project.read'
			)
			OR EXISTS (
				SELECT 1
				FROM project_members pm
				JOIN role_permissions rp ON rp.role_id = pm.role_id
				JOIN permissions permission ON permission.id = rp.permission_id
				WHERE pm.project_id = p.id
				  AND pm.user_id = $1
				  AND pm.status = 'ACTIVE'
				  AND permission.permission_key = 'project.read'
			)
		  )
	`, userID, projectID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Project{}, ErrNotFound
	}
	if err != nil {
		return Project{}, fmt.Errorf("get project: %w", err)
	}
	return item, nil
}

func (r *PostgresRepository) UpdateProject(ctx context.Context, input UpdateProjectInput) (Project, error) {
	item, err := scanProject(r.pool.QueryRow(ctx, `
		UPDATE projects p
		SET name = $3,
		    description = $4,
		    updated_at = NOW()
		WHERE p.id = $2
		  AND p.status = 'ACTIVE'
		  AND (
			EXISTS (
				SELECT 1
				FROM workspace_members wm
				JOIN role_permissions rp ON rp.role_id = wm.role_id
				JOIN permissions permission ON permission.id = rp.permission_id
				WHERE wm.workspace_id = p.workspace_id
				  AND wm.user_id = $1
				  AND wm.status = 'ACTIVE'
				  AND permission.permission_key = 'project.manage'
			)
			OR EXISTS (
				SELECT 1
				FROM project_members pm
				JOIN role_permissions rp ON rp.role_id = pm.role_id
				JOIN permissions permission ON permission.id = rp.permission_id
				WHERE pm.project_id = p.id
				  AND pm.user_id = $1
				  AND pm.status = 'ACTIVE'
				  AND permission.permission_key = 'project.manage'
			)
		  )
		RETURNING p.id::text, p.workspace_id::text, p.name, p.description,
		          p.storage_key, p.status, p.created_at, p.updated_at
	`, input.UserID, input.ProjectID, input.Name, input.Description))
	if errors.Is(err, pgx.ErrNoRows) {
		return Project{}, ErrNotFound
	}
	if err != nil {
		return Project{}, fmt.Errorf("update project metadata: %w", err)
	}
	return item, nil
}

const projectSelect = `
	SELECT p.id::text, p.workspace_id::text, p.name, p.description,
	       p.storage_key, p.status, p.created_at, p.updated_at
	FROM projects p
`

func scanProject(row interface{ Scan(...any) error }) (Project, error) {
	var item Project
	err := row.Scan(
		&item.ID, &item.WorkspaceID, &item.Name, &item.Description,
		&item.StorageKey, &item.Status, &item.CreatedAt, &item.UpdatedAt,
	)
	return item, err
}

