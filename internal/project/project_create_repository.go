package project

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/shihao101/guiche/internal/identity"
)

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

