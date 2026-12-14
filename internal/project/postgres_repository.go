package project

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/identity"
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

func (r *PostgresRepository) CreateProject(
	ctx context.Context,
	item Project,
	userID string,
	storage StorageIdentity,
) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin project creation: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var workspaceMemberID string
	err = tx.QueryRow(ctx, `
		SELECT wm.id::text
		FROM workspace_members wm
		JOIN role_permissions rp ON rp.role_id = wm.role_id
		JOIN permissions permission ON permission.id = rp.permission_id
		WHERE wm.user_id = $1
		  AND wm.workspace_id = $2
		  AND wm.status = 'ACTIVE'
		  AND permission.permission_key = 'project.create'
		FOR UPDATE OF wm
	`, userID, item.WorkspaceID).Scan(&workspaceMemberID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrForbidden
	}
	if err != nil {
		return fmt.Errorf("lock workspace membership for project creation: %w", err)
	}

	var ownerRoleID string
	if err := tx.QueryRow(ctx, `
		SELECT id::text FROM roles
		WHERE role_key = 'PROJECT_OWNER'
		  AND scope = 'PROJECT'
		  AND status = 'ACTIVE'
	`).Scan(&ownerRoleID); err != nil {
		return fmt.Errorf("load project owner role: %w", err)
	}
	projectMemberID, err := identity.NewUUID()
	if err != nil {
		return err
	}
	auditID, err := identity.NewUUID()
	if err != nil {
		return err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO projects (id, workspace_id, name, description, storage_key, status)
		VALUES ($1, $2, $3, $4, $5, 'ACTIVE')
	`, item.ID, item.WorkspaceID, item.Name, item.Description, item.StorageKey)
	if err != nil {
		return fmt.Errorf("insert project: %w", err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO project_storage_locations (project_id, root_path, root_device, root_inode)
		VALUES ($1, $2, $3, $4)
	`, item.ID, storage.RootPath, int64(storage.Device), int64(storage.Inode))
	if err != nil {
		return fmt.Errorf("persist project storage identity: %w", err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO project_members (
			id, project_id, workspace_id, user_id, workspace_member_id,
			role_id, status, added_by
		) VALUES ($1, $2, $3, $4, $5, $6, 'ACTIVE', $4)
	`, projectMemberID, item.ID, item.WorkspaceID, userID, workspaceMemberID, ownerRoleID)
	if err != nil {
		return fmt.Errorf("assign project owner membership: %w", err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO system_audit_events (
			id, actor_type, actor_id, action, subject_type, subject_id,
			project_id_snapshot, outcome, reason_code, metadata
		) VALUES (
			$1, 'USER', $2, 'PROJECT_CREATED', 'PROJECT', $3,
			$3, 'SUCCESS', 'PROJECT_INITIALIZED',
			jsonb_build_object('workspace_id', $4::text, 'storage_key', $5::text)
		)
	`, auditID, userID, item.ID, item.WorkspaceID, item.StorageKey)
	if err != nil {
		return fmt.Errorf("audit project creation: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit project creation: %w", err)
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

func (r *PostgresRepository) CreateEngagement(ctx context.Context, userID string, input CreateEngagementInput) (Engagement, error) {
	if len(input.Domains) == 0 || len(input.Domains) > 6 {
		return Engagement{}, ErrInvalidInput
	}
	for _, domain := range input.Domains {
		switch domain {
		case "WEB", "API", "CLOUD", "MOBILE_APP", "MINI_PROGRAM", "LLM":
		default:
			return Engagement{}, ErrInvalidInput
		}
	}
	domains, err := json.Marshal(input.Domains)
	if err != nil {
		return Engagement{}, fmt.Errorf("encode engagement domains: %w", err)
	}
	id, err := identity.NewUUID()
	if err != nil {
		return Engagement{}, err
	}
	auditID, err := identity.NewUUID()
	if err != nil {
		return Engagement{}, err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Engagement{}, fmt.Errorf("begin engagement creation: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var projectName string
	err = tx.QueryRow(ctx, `
		SELECT p.name FROM projects p
		WHERE p.id = $1 AND p.status = 'ACTIVE'
		  AND (
			EXISTS (
				SELECT 1 FROM workspace_members wm
				JOIN role_permissions rp ON rp.role_id = wm.role_id
				JOIN permissions permission ON permission.id = rp.permission_id
				WHERE wm.workspace_id = p.workspace_id AND wm.user_id = $2
				  AND wm.status = 'ACTIVE' AND permission.permission_key = 'assessment.manage'
			)
			OR EXISTS (
				SELECT 1 FROM project_members pm
				JOIN role_permissions rp ON rp.role_id = pm.role_id
				JOIN permissions permission ON permission.id = rp.permission_id
				WHERE pm.project_id = p.id AND pm.user_id = $2
				  AND pm.status = 'ACTIVE' AND permission.permission_key = 'assessment.manage'
			)
		  )
		FOR UPDATE OF p
	`, input.ProjectID, userID).Scan(&projectName)
	if errors.Is(err, pgx.ErrNoRows) {
		return Engagement{}, ErrNotFound
	}
	if err != nil {
		return Engagement{}, fmt.Errorf("check engagement project access: %w", err)
	}

	if input.AuthorizationID != "" {
		var valid bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM authorizations
				WHERE id = $1 AND project_id = $2 AND status = 'ACTIVE'
				  AND valid_from <= NOW() AND (valid_until IS NULL OR valid_until > NOW())
			)
		`, input.AuthorizationID, input.ProjectID).Scan(&valid); err != nil {
			return Engagement{}, fmt.Errorf("validate engagement authorization: %w", err)
		}
		if !valid {
			return Engagement{}, ErrInvalidInput
		}
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO engagements (id, project_id, authorization_id, name, description, domains, status)
		VALUES ($1, $2, NULLIF($3, '')::uuid, $4, $5, $6, 'DRAFT')
	`, id, input.ProjectID, input.AuthorizationID, input.Name, input.Description, domains)
	if err != nil {
		return Engagement{}, fmt.Errorf("insert engagement: %w", err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO system_audit_events (
			id, actor_type, actor_id, action, subject_type, subject_id,
			project_id_snapshot, outcome, reason_code, metadata
		) VALUES ($1, 'USER', $2, 'ENGAGEMENT_CREATED', 'ENGAGEMENT', $3, $4,
		          'SUCCESS', 'DRAFT_ONLY', jsonb_build_object('name', $5))
	`, auditID, userID, id, input.ProjectID, input.Name)
	if err != nil {
		return Engagement{}, fmt.Errorf("audit engagement creation: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Engagement{}, fmt.Errorf("commit engagement creation: %w", err)
	}
	return r.getEngagement(ctx, id)
}

func (r *PostgresRepository) ListEngagements(ctx context.Context, userID, projectID string) ([]Engagement, error) {
	rows, err := r.pool.Query(ctx, engagementSelect+`
		WHERE e.project_id = $2
		  AND EXISTS (
			SELECT 1 FROM (
				SELECT wm.workspace_id AS resource_workspace_id
				FROM workspace_members wm
				JOIN role_permissions rp ON rp.role_id = wm.role_id
				JOIN permissions permission ON permission.id = rp.permission_id
				WHERE wm.user_id = $1 AND wm.status = 'ACTIVE'
				  AND permission.permission_key = 'project.read'
				UNION
				SELECT pm.workspace_id
				FROM project_members pm
				JOIN role_permissions rp ON rp.role_id = pm.role_id
				JOIN permissions permission ON permission.id = rp.permission_id
				WHERE pm.project_id = e.project_id AND pm.user_id = $1 AND pm.status = 'ACTIVE'
				  AND permission.permission_key = 'project.read'
			) visible
			WHERE visible.resource_workspace_id = e.workspace_id
		  )
		ORDER BY e.created_at DESC, e.id
	`, userID, projectID)
	if err != nil {
		return nil, fmt.Errorf("list engagements: %w", err)
	}
	defer rows.Close()

	items := make([]Engagement, 0)
	for rows.Next() {
		item, err := scanEngagement(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate engagements: %w", err)
	}
	return items, nil
}

func (r *PostgresRepository) getEngagement(ctx context.Context, id string) (Engagement, error) {
	return scanEngagement(r.pool.QueryRow(ctx, engagementSelect+" WHERE e.id = $1", id))
}

const engagementSelect = `
	SELECT e.id::text, e.project_id::text, COALESCE(e.authorization_id::text, ''),
	       e.name, e.description, e.domains, e.status, e.created_at, e.updated_at
	FROM engagements e
`

func scanEngagement(row interface{ Scan(...any) error }) (Engagement, error) {
	var item Engagement
	var domains []byte
	err := row.Scan(
		&item.ID, &item.ProjectID, &item.AuthorizationID, &item.Name,
		&item.Description, &domains, &item.Status, &item.CreatedAt, &item.UpdatedAt,
	)
	if err != nil {
		return Engagement{}, err
	}
	if err := json.Unmarshal(domains, &item.Domains); err != nil {
		return Engagement{}, fmt.Errorf("decode engagement domains: %w", err)
	}
	return item, nil
}
