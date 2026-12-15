package runtime

import (
	"context"
	"fmt"
)

// ListRuns returns the most recent Runtime Runs visible to the user in a project.
func (r *PostgresRepository) ListRuns(ctx context.Context, userID, projectID string) ([]RuntimeRun, error) {
	if userID == "" || projectID == "" {
		return nil, ErrRunNotFound
	}
	rows, err := r.pool.Query(ctx, runtimeRunSelect+`
		WHERE rr.project_id = $1
		  AND (
			rr.owner_user_id = $2
			OR EXISTS (
				SELECT 1 FROM workspace_members wm
				JOIN role_permissions rp ON rp.role_id = wm.role_id
				JOIN permissions permission ON permission.id = rp.permission_id
				WHERE wm.workspace_id = p.workspace_id
				  AND wm.user_id = $2
				  AND wm.status = 'ACTIVE'
				  AND permission.permission_key = 'project.read'
			)
			OR EXISTS (
				SELECT 1 FROM project_members pm
				JOIN role_permissions rp ON rp.role_id = pm.role_id
				JOIN permissions permission ON permission.id = rp.permission_id
				WHERE pm.project_id = rr.project_id
				  AND pm.user_id = $2
				  AND pm.status = 'ACTIVE'
				  AND permission.permission_key = 'project.read'
			)
		  )
		ORDER BY rr.created_at DESC, rr.id DESC
		LIMIT 100
	`, projectID, userID)
	if err != nil {
		return nil, fmt.Errorf("list visible Runtime Runs: %w", err)
	}
	defer rows.Close()
	items := make([]RuntimeRun, 0)
	for rows.Next() {
		item, scanErr := scanRuntimeRun(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("scan Runtime Run: %w", scanErr)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate Runtime Runs: %w", err)
	}
	return items, nil
}
