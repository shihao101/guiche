package project

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/shihao101/guiche/internal/identity"
)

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
		          'SUCCESS', 'DRAFT_ONLY', jsonb_build_object('name', $5::text))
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
			WHERE visible.resource_workspace_id = p.workspace_id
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
	JOIN projects p ON p.id = e.project_id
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
