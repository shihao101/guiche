package asset

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresRepository struct { pool *pgxpool.Pool }

func NewPostgresRepository(pool *pgxpool.Pool) (*PostgresRepository, error) {
	if pool == nil { return nil, errors.New("asset PostgreSQL pool is required") }
	return &PostgresRepository{pool: pool}, nil
}

func (r *PostgresRepository) Create(ctx context.Context, item Asset) (Asset, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil { return Asset{}, fmt.Errorf("begin asset creation: %w", err) }
	defer func(){ _ = tx.Rollback(context.Background()) }()
	// Serialize project-local duplicate checks without trusting a prior list read.
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", item.ProjectID); err != nil {
		return Asset{}, fmt.Errorf("lock project asset inventory: %w", err)
	}
	var existing string
	err = tx.QueryRow(ctx, "SELECT id::text FROM assets WHERE project_id = $1 AND normalized_identifier = $2 LIMIT 1", item.ProjectID, item.NormalizedIdentifier).Scan(&existing)
	if err == nil { return Asset{}, ErrDuplicate }
	if !errors.Is(err, pgx.ErrNoRows) { return Asset{}, fmt.Errorf("check duplicate project asset: %w", err) }
	if item.EngagementID != nil {
		var exists bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM engagements WHERE id=$1 AND project_id=$2)", *item.EngagementID, item.ProjectID).Scan(&exists); err != nil {
			return Asset{}, fmt.Errorf("verify asset engagement: %w", err)
		}
		if !exists { return Asset{}, ErrNotFound }
	}
	metadata, err := json.Marshal(item.Metadata)
	if err != nil { return Asset{}, fmt.Errorf("encode asset metadata: %w", err) }
	err = tx.QueryRow(ctx, `INSERT INTO assets (
		id, project_id, engagement_id, asset_type, domain, name, identifier,
		normalized_identifier, source_type, authorization_status, criticality,
		risk_priority, status, metadata, discovered_at
	) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'USER_INPUT','UNKNOWN',$9,$10,'ACTIVE',$11::jsonb,NOW())
	RETURNING created_at, updated_at`,
		item.ID, item.ProjectID, item.EngagementID, item.AssetType, item.Domain,
		item.Name, item.Identifier, item.NormalizedIdentifier, item.Criticality,
		item.RiskPriority, string(metadata),
	).Scan(&item.CreatedAt, &item.UpdatedAt)
	if err != nil { return Asset{}, fmt.Errorf("insert project asset: %w", err) }
	if err := tx.Commit(ctx); err != nil { return Asset{}, fmt.Errorf("commit project asset: %w", err) }
	return item, nil
}

func (r *PostgresRepository) List(ctx context.Context, projectID string, filter Filter) ([]Asset, error) {
	rows, err := r.pool.Query(ctx, `SELECT
		id::text, project_id::text, engagement_id::text, asset_type, domain, name,
		identifier, normalized_identifier, source_type, authorization_status,
		criticality, risk_priority, status, metadata, discovered_at, created_at, updated_at
	FROM assets
	WHERE project_id=$1
	  AND ($2='' OR COALESCE(engagement_id::text,'')=$2)
	  AND ($3='' OR asset_type=$3)
	  AND ($4='' OR domain=$4)
	  AND ($5='' OR authorization_status=$5)
	ORDER BY risk_priority DESC, criticality, created_at DESC, id
	LIMIT $6`, projectID, filter.EngagementID, filter.AssetType, filter.Domain,
		filter.AuthorizationStatus, filter.Limit)
	if err != nil { return nil, fmt.Errorf("query project asset inventory: %w", err) }
	defer rows.Close()
	items := make([]Asset, 0)
	for rows.Next() {
		var item Asset
		var engagementID *string
		var metadata []byte
		if err := rows.Scan(&item.ID, &item.ProjectID, &engagementID, &item.AssetType,
			&item.Domain, &item.Name, &item.Identifier, &item.NormalizedIdentifier,
			&item.SourceType, &item.AuthorizationStatus, &item.Criticality, &item.RiskPriority,
			&item.Status, &metadata, &item.DiscoveredAt, &item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan project asset: %w", err)
		}
		item.EngagementID = engagementID
		if len(metadata) > 0 {
			if err := json.Unmarshal(metadata, &item.Metadata); err != nil { return nil, fmt.Errorf("decode asset metadata: %w", err) }
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil { return nil, fmt.Errorf("iterate project asset inventory: %w", err) }
	return items, nil
}

func (r *PostgresRepository) CreateRelation(ctx context.Context, item Relation) (Relation, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil { return Relation{}, fmt.Errorf("begin asset relation creation: %w", err) }
	defer func(){ _ = tx.Rollback(context.Background()) }()
	var count int
	if err := tx.QueryRow(ctx, "SELECT COUNT(*) FROM assets WHERE project_id=$1 AND id IN ($2,$3)", item.ProjectID, item.SourceID, item.TargetID).Scan(&count); err != nil {
		return Relation{}, fmt.Errorf("validate asset relation endpoints: %w", err)
	}
	if count != 2 { return Relation{}, ErrNotFound }
	err = tx.QueryRow(ctx, `INSERT INTO asset_relations (
		id, project_id, source_asset_id, target_asset_id, relation_type,
		confidence, source_ref
	) VALUES ($1,$2,$3,$4,$5,$6,$7)
	RETURNING created_at`, item.ID, item.ProjectID, item.SourceID, item.TargetID,
		item.Relation, item.Confidence, item.SourceRef).Scan(&item.CreatedAt)
	if err != nil { return Relation{}, fmt.Errorf("insert asset relation: %w", err) }
	if err := tx.Commit(ctx); err != nil { return Relation{}, fmt.Errorf("commit asset relation: %w", err) }
	return item, nil
}

func (r *PostgresRepository) ListRelations(ctx context.Context, projectID, assetID string) ([]Relation, error) {
	rows, err := r.pool.Query(ctx, `SELECT id::text, project_id::text, source_asset_id::text,
		target_asset_id::text, relation_type, confidence, source_ref, created_at
	FROM asset_relations WHERE project_id=$1 AND (source_asset_id=$2 OR target_asset_id=$2)
	ORDER BY created_at, id`, projectID, assetID)
	if err != nil { return nil, fmt.Errorf("query asset relations: %w", err) }
	defer rows.Close()
	items := make([]Relation, 0)
	for rows.Next() {
		var item Relation
		if err := rows.Scan(&item.ID,&item.ProjectID,&item.SourceID,&item.TargetID,&item.Relation,&item.Confidence,&item.SourceRef,&item.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan asset relation: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil { return nil, fmt.Errorf("iterate asset relations: %w", err) }
	return items, nil
}
