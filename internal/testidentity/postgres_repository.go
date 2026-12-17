package testidentity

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
		return nil, errors.New("PostgreSQL pool is required for test identity storage")
	}
	return &PostgresRepository{pool: pool}, nil
}

func (r *PostgresRepository) List(ctx context.Context, projectID, engagementID string) ([]Identity, error) {
	rows, err := r.pool.Query(ctx, identitySelect+`
		WHERE item.project_id = $1
		  AND (
			NULLIF($2, '') IS NULL
			OR item.engagement_id IS NULL
			OR item.engagement_id = NULLIF($2, '')::uuid
		)
		  AND project.status = 'ACTIVE'
		ORDER BY item.created_at DESC, item.id
	`, projectID, engagementID)
	if err != nil {
		return nil, fmt.Errorf("list project test identities: %w", err)
	}
	defer rows.Close()
	items := make([]Identity, 0)
	for rows.Next() {
		item, err := scanIdentity(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate project test identities: %w", err)
	}
	return items, nil
}

func (r *PostgresRepository) Create(ctx context.Context, userID, id string, input CreateInput, keyVersion string, ciphertext []byte) (Identity, error) {
	roles, err := json.Marshal(input.Roles)
	if err != nil {
		return Identity{}, fmt.Errorf("encode test identity roles: %w", err)
	}
	metadata, err := json.Marshal(map[string]string{
		"http_auth_scheme": input.HTTPAuthScheme,
		"target_origin": input.TargetOrigin,
		"notes": input.Notes,
	})
	if err != nil {
		return Identity{}, fmt.Errorf("encode test identity metadata: %w", err)
	}
	auditID, err := identity.NewUUID()
	if err != nil {
		return Identity{}, err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Identity{}, fmt.Errorf("begin test identity creation: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if err := requireProjectPermission(ctx, tx, userID, input.ProjectID, "assessment.manage"); err != nil {
		return Identity{}, err
	}
	if input.EngagementID != "" {
		var exists bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM engagements
				WHERE id = $1 AND project_id = $2 AND status <> 'CANCELLED'
			)
		`, input.EngagementID, input.ProjectID).Scan(&exists); err != nil {
			return Identity{}, fmt.Errorf("validate test identity Engagement: %w", err)
		}
		if !exists {
			return Identity{}, ErrNotFound
		}
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO test_identities (
			id, project_id, engagement_id, name, identity_type, username,
			secret_ciphertext, encryption_key_version, roles, metadata, status
		) VALUES ($1, $2, NULLIF($3, '')::uuid, $4, $5, NULLIF($6, ''),
		        $7, $8, $9, $10, 'ACTIVE')
	`, id, input.ProjectID, input.EngagementID, input.Name, input.IdentityType,
		input.Username, ciphertext, keyVersion, roles, metadata)
	if err != nil {
		return Identity{}, fmt.Errorf("insert encrypted test identity: %w", err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO system_audit_events (
			id, actor_type, actor_id, action, subject_type, subject_id,
			project_id_snapshot, outcome, reason_code, metadata
		) VALUES (
			$1, 'USER', $2, 'TEST_IDENTITY_CREATED', 'TEST_IDENTITY', $3,
			$4, 'SUCCESS', 'SECRET_ENCRYPTED', jsonb_build_object(
				'identity_type', $5::text, 'engagement_scoped', $6::boolean,
				'http_auth_scheme', $7::text
			)
		)
	`, auditID, userID, id, input.ProjectID, input.IdentityType,
		input.EngagementID != "", input.HTTPAuthScheme)
	if err != nil {
		return Identity{}, fmt.Errorf("audit test identity creation: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Identity{}, fmt.Errorf("commit test identity creation: %w", err)
	}
	return r.get(ctx, input.ProjectID, id)
}

func (r *PostgresRepository) Disable(ctx context.Context, userID, projectID, identityID string) error {
	auditID, err := identity.NewUUID()
	if err != nil {
		return err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin test identity disable: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if err := requireProjectPermission(ctx, tx, userID, projectID, "assessment.manage"); err != nil {
		return err
	}
	command, err := tx.Exec(ctx, `
		UPDATE test_identities SET status = 'DISABLED', updated_at = NOW()
		WHERE id = $1 AND project_id = $2 AND status = 'ACTIVE'
	`, identityID, projectID)
	if err != nil {
		return fmt.Errorf("disable test identity: %w", err)
	}
	if command.RowsAffected() == 0 {
		return ErrNotFound
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO system_audit_events (
			id, actor_type, actor_id, action, subject_type, subject_id,
			project_id_snapshot, outcome, reason_code
		) VALUES ($1, 'USER', $2, 'TEST_IDENTITY_DISABLED', 'TEST_IDENTITY', $3,
		          $4, 'SUCCESS', 'OPERATOR_DISABLED')
	`, auditID, userID, identityID, projectID)
	if err != nil {
		return fmt.Errorf("audit test identity disable: %w", err)
	}
	return tx.Commit(ctx)
}

func (r *PostgresRepository) ResolveHTTPAuth(ctx context.Context, projectID, engagementID, identityID string) (HTTPAuthCredential, error) {
	var result HTTPAuthCredential
	var ciphertext []byte
	var keyVersion string
	err := r.pool.QueryRow(ctx, `
		SELECT COALESCE(item.metadata->>'http_auth_scheme', ''),
		       COALESCE(item.username, ''),
		       item.secret_ciphertext,
		       COALESCE(item.encryption_key_version, ''),
		       COALESCE(item.metadata->>'target_origin', '')
		FROM test_identities item
		JOIN projects project ON project.id = item.project_id
		WHERE item.id = $1 AND item.project_id = $2
		  AND item.status = 'ACTIVE'
		  AND item.secret_ciphertext IS NOT NULL
		  AND project.status = 'ACTIVE'
		  AND (item.engagement_id IS NULL OR item.engagement_id = $3::uuid)
		  AND (
			(item.metadata->>'http_auth_scheme' = 'BASIC' AND item.identity_type = 'USERNAME_PASSWORD')
			OR (item.metadata->>'http_auth_scheme' = 'BEARER' AND item.identity_type = 'TOKEN')
		  )
	`, identityID, projectID, engagementID).Scan(
		&result.Scheme, &result.Username, &ciphertext, &keyVersion, &result.TargetOrigin,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return HTTPAuthCredential{}, ErrCredentialUnavailable
	}
	if err != nil {
		return HTTPAuthCredential{}, fmt.Errorf("resolve authorized test identity: %w", err)
	}
	if keyVersion != credentialKeyVersion {
		return HTTPAuthCredential{}, ErrCredentialUnavailable
	}
	result.Ciphertext = ciphertext
	return result, nil
}

func (r *PostgresRepository) get(ctx context.Context, projectID, identityID string) (Identity, error) {
	item, err := scanIdentity(r.pool.QueryRow(ctx, identitySelect+`
		WHERE item.project_id = $1 AND item.id = $2
	`, projectID, identityID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Identity{}, ErrNotFound
	}
	return item, err
}

func requireProjectPermission(ctx context.Context, tx pgx.Tx, userID, projectID, permission string) error {
	var allowed bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM projects p
			WHERE p.id = $2 AND p.status = 'ACTIVE'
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
	`, userID, projectID, permission).Scan(&allowed)
	if err != nil {
		return fmt.Errorf("check test identity project permission: %w", err)
	}
	if !allowed {
		return ErrNotFound
	}
	return nil
}

const identitySelect = `
	SELECT item.id::text, item.project_id::text, COALESCE(item.engagement_id::text, ''),
	       item.name, item.identity_type, COALESCE(item.username, ''),
	       item.roles, item.metadata, item.secret_ciphertext IS NOT NULL,
	       item.status, item.created_at, item.updated_at
	FROM test_identities item
	JOIN projects project ON project.id = item.project_id
`

func scanIdentity(row interface{ Scan(...any) error }) (Identity, error) {
	var item Identity
	var roles, metadata []byte
	var engagementID string
	err := row.Scan(
		&item.ID, &item.ProjectID, &engagementID, &item.Name, &item.IdentityType,
		&item.Username, &roles, &metadata, &item.SecretConfigured, &item.Status,
		&item.CreatedAt, &item.UpdatedAt,
	)
	if err != nil {
		return Identity{}, err
	}
	if engagementID != "" {
		item.EngagementID = &engagementID
	}
	if err := json.Unmarshal(roles, &item.Roles); err != nil {
		return Identity{}, fmt.Errorf("decode test identity roles: %w", err)
	}
	var projected map[string]json.RawMessage
	if err := json.Unmarshal(metadata, &projected); err != nil {
		return Identity{}, fmt.Errorf("decode test identity metadata: %w", err)
	}
	decodeString := func(key string) string {
		var value string
		if err := json.Unmarshal(projected[key], &value); err != nil { return "" }
		return value
	}
	item.HTTPAuthScheme = decodeString("http_auth_scheme")
	item.TargetOrigin = decodeString("target_origin")
	item.Notes = decodeString("notes")
	return item, nil
}
