package project

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shihao101/guiche/internal/identity"
)

func (r *PostgresRepository) CreateAuthorization(
	ctx context.Context,
	userID string,
	input CreateAuthorizationInput,
	scopes []AuthorizationScope,
) (Authorization, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Authorization{}, fmt.Errorf("begin authorization creation: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	if err := checkProjectPermission(ctx, tx, userID, input.ProjectID, "assessment.manage"); err != nil {
		return Authorization{}, err
	}
	var projectStatus string
	if err := tx.QueryRow(ctx, "SELECT status FROM projects WHERE id = $1 FOR UPDATE", input.ProjectID).Scan(&projectStatus); err != nil {
		return Authorization{}, fmt.Errorf("load authorization project: %w", err)
	}
	if projectStatus != "ACTIVE" {
		return Authorization{}, ErrNotFound
	}

	authorizationID, err := identity.NewUUID()
	if err != nil {
		return Authorization{}, err
	}
	auditID, err := identity.NewUUID()
	if err != nil {
		return Authorization{}, err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO authorizations (
			id, project_id, name, authority_name, authorization_reference,
			valid_from, valid_until, status, policy_profile,
			authorization_source, authorization_note
		) VALUES ($1, $2, $3, $4, $5, $6, $7, 'DRAFT',
		          'standard-assessment', $8, $9)
	`, authorizationID, input.ProjectID, input.Name, input.AuthorityName,
		input.AuthorizationReference, input.ValidFrom, input.ValidUntil,
		input.AuthorizationSource, input.AuthorizationNote)
	if err != nil {
		return Authorization{}, fmt.Errorf("insert draft authorization: %w", err)
	}

	scopeItems := make([]AuthorizationScope, 0, len(scopes))
	for _, scope := range scopes {
		scopeID, err := identity.NewUUID()
		if err != nil {
			return Authorization{}, err
		}
		constraints, err := json.Marshal(scope.Constraints)
		if err != nil {
			return Authorization{}, fmt.Errorf("encode authorization scope constraints: %w", err)
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO authorization_scopes (
				id, project_id, authorization_id, target_type, target_value,
				normalized_value, scope_action, constraints
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		`, scopeID, input.ProjectID, authorizationID, scope.TargetType,
			scope.TargetValue, scope.NormalizedValue, scope.Action, constraints)
		if err != nil {
			return Authorization{}, fmt.Errorf("persist authorization scope: %w", err)
		}
		scope.ID = scopeID
		scopeItems = append(scopeItems, scope)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO system_audit_events (
			id, actor_type, actor_id, action, subject_type, subject_id,
			project_id_snapshot, outcome, reason_code, metadata
		) VALUES (
			$1, 'USER', $2, 'AUTHORIZATION_DRAFT_CREATED', 'AUTHORIZATION', $3,
			$4, 'SUCCESS', 'USER_ATTESTATION_RECORDED',
			jsonb_build_object('scope_count', $5::integer, 'source', $6::text)
		)
	`, auditID, userID, authorizationID, input.ProjectID, len(scopeItems), input.AuthorizationSource)
	if err != nil {
		return Authorization{}, fmt.Errorf("audit authorization draft creation: %w", err)
	}
	if err := appendProjectEvent(ctx, tx, input.ProjectID, "AUTHORIZATION_DRAFT_CREATED",
		"用户创建了待确认的项目授权草稿。", map[string]any{
			"authorization_id": authorizationID, "scope_count": len(scopeItems),
			"source": input.AuthorizationSource,
		}); err != nil {
		return Authorization{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Authorization{}, fmt.Errorf("commit authorization draft: %w", err)
	}
	return r.getAuthorization(ctx, userID, input.ProjectID, authorizationID)
}

func (r *PostgresRepository) ListAuthorizations(ctx context.Context, userID, projectID string) ([]Authorization, error) {
	if err := r.checkProjectPermission(ctx, userID, projectID, "assessment.read", "assessment.manage"); err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id::text, project_id::text, name, authority_name,
		       authorization_reference, authorization_source, authorization_note,
		       status, valid_from, valid_until, confirmed_at, created_at
		FROM authorizations
		WHERE project_id = $1
		ORDER BY created_at DESC, id
	`, projectID)
	if err != nil {
		return nil, fmt.Errorf("list project authorizations: %w", err)
	}
	defer rows.Close()
	items := make([]Authorization, 0)
	for rows.Next() {
		item, err := scanAuthorization(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate project authorizations: %w", err)
	}
	for index := range items {
		items[index].Scopes, err = r.loadAuthorizationScopes(ctx, projectID, items[index].ID)
		if err != nil {
			return nil, err
		}
	}
	return items, nil
}

func (r *PostgresRepository) ActivateAuthorization(ctx context.Context, userID, projectID, authorizationID string) (Authorization, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Authorization{}, fmt.Errorf("begin authorization activation: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	if err := checkProjectPermission(ctx, tx, userID, projectID, "assessment.manage"); err != nil {
		return Authorization{}, err
	}
	var status string
	var validFrom time.Time
	var validUntil *time.Time
	var scopeCount, includeCount int
	err = tx.QueryRow(ctx, `
		SELECT status, valid_from, valid_until
		FROM authorizations
		WHERE id = $1 AND project_id = $2
		FOR UPDATE
	`, authorizationID, projectID).Scan(&status, &validFrom, &validUntil)
	if err == nil {
		if err := tx.QueryRow(ctx, `
			SELECT COUNT(*), COUNT(*) FILTER (WHERE scope_action = 'INCLUDE')
			FROM authorization_scopes
			WHERE authorization_id = $1 AND project_id = $2
		`, authorizationID, projectID).Scan(&scopeCount, &includeCount); err != nil {
			return Authorization{}, fmt.Errorf("count authorization scopes: %w", err)
		}
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return Authorization{}, ErrAuthorizationNotFound
	}
	if err != nil {
		return Authorization{}, fmt.Errorf("load authorization before activation: %w", err)
	}
	now := time.Now().UTC()
	if status != "DRAFT" || now.Before(validFrom) || (validUntil != nil && !now.Before(*validUntil)) || scopeCount == 0 || includeCount == 0 {
		return Authorization{}, ErrAuthorizationNotReady
	}
	command, err := tx.Exec(ctx, `
		UPDATE authorizations
		SET status = 'ACTIVE', approved_at = NOW(),
		    confirmed_by_user_id = $3, confirmed_at = NOW(), updated_at = NOW()
		WHERE id = $1 AND project_id = $2 AND status = 'DRAFT'
	`, authorizationID, projectID, userID)
	if err != nil || command.RowsAffected() != 1 {
		return Authorization{}, fmt.Errorf("activate authorization: %w", err)
	}
	auditID, err := identity.NewUUID()
	if err != nil {
		return Authorization{}, err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO system_audit_events (
			id, actor_type, actor_id, action, subject_type, subject_id,
			project_id_snapshot, outcome, reason_code, metadata
		) VALUES ($1, 'USER', $2, 'AUTHORIZATION_ACTIVATED', 'AUTHORIZATION', $3,
		          $4, 'SUCCESS', 'EXPLICIT_USER_CONFIRMATION',
		          jsonb_build_object('scope_count', $5::integer))
	`, auditID, userID, authorizationID, projectID, scopeCount)
	if err != nil {
		return Authorization{}, fmt.Errorf("audit authorization activation: %w", err)
	}
	if err := appendProjectEvent(ctx, tx, projectID, "AUTHORIZATION_ACTIVATED",
		"用户明确确认并激活了项目授权。", map[string]any{
			"authorization_id": authorizationID, "confirmed_by": userID,
			"include_scope_count": includeCount, "exclude_scope_count": scopeCount - includeCount,
		}); err != nil {
		return Authorization{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Authorization{}, fmt.Errorf("commit authorization activation: %w", err)
	}
	return r.getAuthorization(ctx, userID, projectID, authorizationID)
}

func (r *PostgresRepository) SetEngagementReady(ctx context.Context, userID, projectID, engagementID, authorizationID string) (Engagement, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Engagement{}, fmt.Errorf("begin Engagement readiness transition: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	if err := checkProjectPermission(ctx, tx, userID, projectID, "assessment.manage"); err != nil {
		return Engagement{}, err
	}
	var currentStatus string
	err = tx.QueryRow(ctx, `
		SELECT status FROM engagements
		WHERE id = $1 AND project_id = $2
		FOR UPDATE
	`, engagementID, projectID).Scan(&currentStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return Engagement{}, ErrNotFound
	}
	if err != nil {
		return Engagement{}, fmt.Errorf("load Engagement before readiness transition: %w", err)
	}
	if currentStatus != "DRAFT" {
		return Engagement{}, ErrEngagementNotReady
	}

	var authorized bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM authorizations authz
			WHERE authz.id = $1
			  AND authz.project_id = $2
			  AND authz.status = 'ACTIVE'
			  AND authz.valid_from <= NOW()
			  AND (authz.valid_until IS NULL OR authz.valid_until > NOW())
			  AND authz.confirmed_by_user_id IS NOT NULL
			  AND EXISTS (
				SELECT 1 FROM authorization_scopes scope
				WHERE scope.authorization_id = authz.id
				  AND scope.project_id = authz.project_id
				  AND scope.scope_action = 'INCLUDE'
			  )
		)
	`, authorizationID, projectID).Scan(&authorized); err != nil {
		return Engagement{}, fmt.Errorf("validate authorization for Engagement: %w", err)
	}
	if !authorized {
		return Engagement{}, ErrAuthorizationNotReady
	}
	command, err := tx.Exec(ctx, `
		UPDATE engagements
		SET authorization_id = $3, status = 'READY', updated_at = NOW()
		WHERE id = $1 AND project_id = $2 AND status = 'DRAFT'
	`, engagementID, projectID, authorizationID)
	if err != nil || command.RowsAffected() != 1 {
		return Engagement{}, fmt.Errorf("mark Engagement ready: %w", err)
	}
	auditID, err := identity.NewUUID()
	if err != nil {
		return Engagement{}, err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO system_audit_events (
			id, actor_type, actor_id, action, subject_type, subject_id,
			project_id_snapshot, outcome, reason_code, metadata
		) VALUES ($1, 'USER', $2, 'ENGAGEMENT_MARKED_READY', 'ENGAGEMENT', $3,
		          $4, 'SUCCESS', 'ACTIVE_AUTHORIZATION_BOUND',
		          jsonb_build_object('authorization_id', $5::text))
	`, auditID, userID, engagementID, projectID, authorizationID)
	if err != nil {
		return Engagement{}, fmt.Errorf("audit Engagement readiness: %w", err)
	}
	if err := appendProjectEvent(ctx, tx, projectID, "ENGAGEMENT_READY",
		"测试活动已绑定有效授权，进入可启动状态。", map[string]any{
			"engagement_id": engagementID, "authorization_id": authorizationID,
		}); err != nil {
		return Engagement{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Engagement{}, fmt.Errorf("commit Engagement readiness: %w", err)
	}
	return r.getEngagement(ctx, engagementID)
}

func (r *PostgresRepository) getAuthorization(ctx context.Context, userID, projectID, authorizationID string) (Authorization, error) {
	if err := r.checkProjectPermission(ctx, userID, projectID, "assessment.read", "assessment.manage"); err != nil {
		return Authorization{}, err
	}
	item, err := scanAuthorization(r.pool.QueryRow(ctx, `
		SELECT id::text, project_id::text, name, authority_name,
		       authorization_reference, authorization_source, authorization_note,
		       status, valid_from, valid_until, confirmed_at, created_at
		FROM authorizations WHERE id = $1 AND project_id = $2
	`, authorizationID, projectID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Authorization{}, ErrAuthorizationNotFound
	}
	if err != nil {
		return Authorization{}, fmt.Errorf("get project authorization: %w", err)
	}
	item.Scopes, err = r.loadAuthorizationScopes(ctx, projectID, authorizationID)
	return item, err
}

func (r *PostgresRepository) loadAuthorizationScopes(ctx context.Context, projectID, authorizationID string) ([]AuthorizationScope, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id::text, target_type, target_value, normalized_value,
		       scope_action, constraints
		FROM authorization_scopes
		WHERE project_id = $1 AND authorization_id = $2
		ORDER BY scope_action DESC, target_type, normalized_value
	`, projectID, authorizationID)
	if err != nil {
		return nil, fmt.Errorf("load authorization scopes: %w", err)
	}
	defer rows.Close()
	items := make([]AuthorizationScope, 0)
	for rows.Next() {
		var item AuthorizationScope
		var constraints []byte
		if err := rows.Scan(&item.ID, &item.TargetType, &item.TargetValue, &item.NormalizedValue, &item.Action, &constraints); err != nil {
			return nil, fmt.Errorf("scan authorization scope: %w", err)
		}
		if err := json.Unmarshal(constraints, &item.Constraints); err != nil {
			return nil, fmt.Errorf("decode authorization scope constraints: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate authorization scopes: %w", err)
	}
	return items, nil
}

func (r *PostgresRepository) CheckProjectPermission(ctx context.Context, userID, projectID string, permissionKeys ...string) error {
	return r.checkProjectPermission(ctx, userID, projectID, permissionKeys...)
}

func (r *PostgresRepository) checkProjectPermission(ctx context.Context, userID, projectID string, permissions ...string) error {
	var allowed bool
	err := r.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM projects p
			WHERE p.id = $2
			  AND (
				EXISTS (
					SELECT 1
					FROM workspace_members wm
					JOIN role_permissions rp ON rp.role_id = wm.role_id
					JOIN permissions permission ON permission.id = rp.permission_id
					WHERE wm.workspace_id = p.workspace_id
					  AND wm.user_id = $1
					  AND wm.status = 'ACTIVE'
					  AND permission.permission_key = ANY($3::text[])
				)
				OR EXISTS (
					SELECT 1
					FROM project_members pm
					JOIN role_permissions rp ON rp.role_id = pm.role_id
					JOIN permissions permission ON permission.id = rp.permission_id
					WHERE pm.project_id = p.id
					  AND pm.user_id = $1
					  AND pm.status = 'ACTIVE'
					  AND permission.permission_key = ANY($3::text[])
				)
			  )
		)
	`, userID, projectID, permissions).Scan(&allowed)
	if err != nil {
		return fmt.Errorf("check project permission: %w", err)
	}
	if !allowed {
		return ErrForbidden
	}
	return nil
}

func checkProjectPermission(ctx context.Context, tx pgx.Tx, userID, projectID, permissionKey string) error {
	var allowed bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM projects p
			WHERE p.id = $2
			  AND (
				EXISTS (
					SELECT 1 FROM workspace_members wm
					JOIN role_permissions rp ON rp.role_id = wm.role_id
					JOIN permissions permission ON permission.id = rp.permission_id
					WHERE wm.workspace_id = p.workspace_id AND wm.user_id = $1
					  AND wm.status = 'ACTIVE' AND permission.permission_key = $3
				)
				OR EXISTS (
					SELECT 1 FROM project_members pm
					JOIN role_permissions rp ON rp.role_id = pm.role_id
					JOIN permissions permission ON permission.id = rp.permission_id
					WHERE pm.project_id = p.id AND pm.user_id = $1
					  AND pm.status = 'ACTIVE' AND permission.permission_key = $3
				)
			  )
		)
	`, userID, projectID, permissionKey).Scan(&allowed)
	if err != nil {
		return fmt.Errorf("check project permission in transaction: %w", err)
	}
	if !allowed {
		return ErrForbidden
	}
	return nil
}

func scanAuthorization(row interface{ Scan(...any) error }) (Authorization, error) {
	var item Authorization
	err := row.Scan(
		&item.ID, &item.ProjectID, &item.Name, &item.AuthorityName,
		&item.AuthorizationReference, &item.AuthorizationSource, &item.AuthorizationNote,
		&item.Status, &item.ValidFrom, &item.ValidUntil, &item.ConfirmedAt, &item.CreatedAt,
	)
	if err == nil {
		item.Scopes = make([]AuthorizationScope, 0)
	}
	return item, err
}

func appendProjectEvent(ctx context.Context, tx pgx.Tx, projectID, eventType, summary string, detail map[string]any) error {
	encoded, err := json.Marshal(detail)
	if err != nil {
		return fmt.Errorf("encode project activity event: %w", err)
	}
	eventID, err := identity.NewUUID()
	if err != nil {
		return err
	}
	outboxID, err := identity.NewUUID()
	if err != nil {
		return err
	}
	var sequence int64
	if err := tx.QueryRow(ctx, `
		UPDATE projects SET event_sequence = event_sequence + 1
		WHERE id = $1 AND status = 'ACTIVE'
		RETURNING event_sequence
	`, projectID).Scan(&sequence); err != nil {
		return fmt.Errorf("allocate project event sequence: %w", err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO activity_events (
			id, project_id, sequence_no, event_type, severity, summary, detail, occurred_at
		) VALUES ($1, $2, $3, $4, 'NOTICE', $5, $6, NOW())
	`, eventID, projectID, sequence, eventType, summary, encoded)
	if err != nil {
		return fmt.Errorf("persist project activity event: %w", err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO event_outbox (id, project_id, event_id, status)
		VALUES ($1, $2, $3, 'PENDING')
	`, outboxID, projectID, eventID)
	if err != nil {
		return fmt.Errorf("persist project event outbox: %w", err)
	}
	return nil
}

var _ AuthorizationRepository = (*PostgresRepository)(nil)
