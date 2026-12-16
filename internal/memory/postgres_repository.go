package memory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/identity"
)

type PostgresRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresRepository(pool *pgxpool.Pool) (*PostgresRepository, error) {
	if pool == nil {
		return nil, errors.New("Memory PostgreSQL pool is required")
	}
	return &PostgresRepository{pool: pool}, nil
}

func (r *PostgresRepository) Retrieve(ctx context.Context, input SearchInput) ([]Record, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id::text, scope_type, COALESCE(scope_id::text, ''),
		       COALESCE(project_id::text, ''), COALESCE(runtime_run_id::text, ''),
		       COALESCE(task_id::text, ''), COALESCE(runtime_turn_id::text, ''),
		       memory_type, title, content, source_type, source_reference,
		       confidence::float8, trust_level, status, version, metadata,
		       created_at, updated_at, valid_until
		FROM memory_records
		WHERE status = 'ACTIVE'
		  AND valid_from <= NOW()
		  AND (valid_until IS NULL OR valid_until > NOW())
		  AND (
			(scope_type = 'GLOBAL' AND (owner_user_id IS NULL OR owner_user_id = $1))
			OR (scope_type = 'PROJECT' AND project_id = $2)
			OR (scope_type = 'RUN' AND project_id = $2 AND runtime_run_id = $3)
			OR (scope_type = 'TASK' AND project_id = $2 AND runtime_run_id = $3 AND task_id = NULLIF($4, '')::uuid)
			OR (scope_type = 'TURN' AND project_id = $2 AND runtime_run_id = $3
			    AND task_id = NULLIF($4, '')::uuid AND runtime_turn_id = NULLIF($5, '')::uuid)
		  )
		  AND (
			search_vector @@ plainto_tsquery('simple', $6)
			OR content ILIKE '%' || $6 || '%'
			OR title ILIKE '%' || $6 || '%'
		  )
		ORDER BY
		  GREATEST(ts_rank(search_vector, plainto_tsquery('simple', $6)),
		           CASE WHEN content ILIKE '%' || $6 || '%' THEN 0.1 ELSE 0 END) DESC,
		  CASE trust_level WHEN 'T1' THEN 1 WHEN 'T2' THEN 2 WHEN 'T3' THEN 3
		                   WHEN 'T4' THEN 4 ELSE 5 END,
		  updated_at DESC
		LIMIT NULLIF($7, 0)
	`, input.UserID, input.ProjectID, input.RuntimeRunID, input.TaskID, input.RuntimeTurnID,
		input.Query, input.Limit)
	if err != nil {
		return nil, fmt.Errorf("retrieve scoped Memory records: %w", err)
	}
	defer rows.Close()
	items := make([]Record, 0)
	ids := make([]string, 0)
	for rows.Next() {
		var item Record
		var metadata []byte
		if err := rows.Scan(
			&item.ID, &item.ScopeType, &item.ScopeID, &item.ProjectID,
			&item.RuntimeRunID, &item.TaskID, &item.RuntimeTurnID,
			&item.MemoryType, &item.Title, &item.Content, &item.SourceType, &item.SourceReference,
			&item.Confidence, &item.TrustLevel, &item.Status, &item.Version, &metadata,
			&item.CreatedAt, &item.UpdatedAt, &item.ValidUntil,
		); err != nil {
			return nil, fmt.Errorf("scan Memory record: %w", err)
		}
		if err := json.Unmarshal(metadata, &item.Metadata); err != nil {
			return nil, fmt.Errorf("decode Memory metadata: %w", err)
		}
		items = append(items, item)
		ids = append(ids, item.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate Memory records: %w", err)
	}
	if len(ids) > 0 {
		if err := r.recordRetrieval(ctx, input, ids); err != nil {
			return nil, err
		}
	}
	return items, nil
}

func (r *PostgresRepository) recordRetrieval(ctx context.Context, input SearchInput, ids []string) error {
	encoded, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	logID, err := identity.NewUUID()
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO memory_retrieval_logs (
			id, project_id, runtime_run_id, task_id, query_text,
			retrieved_memory_ids, retrieval_metadata
		) VALUES ($1, $2, $3, NULLIF($4, '')::uuid, $5, $6, $7)
	`, logID, input.ProjectID, input.RuntimeRunID, input.TaskID, input.Query, encoded,
		[]byte(`{"source":"agent-context-retrieval","scope_filtered":true}`))
	if err != nil {
		return fmt.Errorf("persist Memory retrieval log: %w", err)
	}
	for _, id := range ids {
		accessID, err := identity.NewUUID()
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO memory_access_logs (
				id, memory_id, actor_type, actor_id, action,
				project_id, runtime_run_id, task_id
			) VALUES ($1, $2, 'AGENT', $3, 'READ', $4, $5, NULLIF($6, '')::uuid)
		`, accessID, id, input.UserID, input.ProjectID, input.RuntimeRunID, input.TaskID)
		if err != nil {
			return fmt.Errorf("persist Memory access log: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit Memory retrieval audit: %w", err)
	}
	_, err = r.pool.Exec(ctx, `
		UPDATE memory_records
		SET last_accessed_at = NOW(), updated_at = updated_at
		WHERE id = ANY($1::uuid[])
	`, ids)
	if err != nil {
		return fmt.Errorf("update Memory access timestamp: %w", err)
	}
	return nil
}

func (r *PostgresRepository) ListProjectRecords(ctx context.Context, projectID, status string) ([]Record, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id::text, scope_type, COALESCE(scope_id::text, ''),
		       COALESCE(project_id::text, ''), COALESCE(runtime_run_id::text, ''),
		       COALESCE(task_id::text, ''), COALESCE(runtime_turn_id::text, ''),
		       memory_type, title, content, source_type, source_reference,
		       confidence::float8, trust_level, status, version, metadata,
		       created_at, updated_at, valid_until
		FROM memory_records
		WHERE project_id = $1
		  AND CASE WHEN $2 = '' THEN status <> 'CANDIDATE' ELSE status = $2 END
		ORDER BY updated_at DESC, created_at DESC, id
	`, projectID, status)
	if err != nil {
		return nil, fmt.Errorf("list Project Memory records: %w", err)
	}
	defer rows.Close()
	items := make([]Record, 0)
	for rows.Next() {
		var item Record
		var metadata []byte
		if err := rows.Scan(
			&item.ID, &item.ScopeType, &item.ScopeID, &item.ProjectID,
			&item.RuntimeRunID, &item.TaskID, &item.RuntimeTurnID,
			&item.MemoryType, &item.Title, &item.Content, &item.SourceType,
			&item.SourceReference, &item.Confidence, &item.TrustLevel,
			&item.Status, &item.Version, &metadata, &item.CreatedAt, &item.UpdatedAt, &item.ValidUntil,
		); err != nil {
			return nil, fmt.Errorf("scan Project Memory record: %w", err)
		}
		if err := json.Unmarshal(metadata, &item.Metadata); err != nil {
			return nil, fmt.Errorf("decode Project Memory metadata: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate Project Memory records: %w", err)
	}
	return items, nil
}

func (r *PostgresRepository) ListPendingCandidates(ctx context.Context, projectID string) ([]Candidate, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT candidate.id::text, candidate.candidate_reason, candidate.review_status,
		       candidate.created_at,
		       memory.id::text, memory.scope_type, COALESCE(memory.scope_id::text, ''),
		       COALESCE(memory.project_id::text, ''), COALESCE(memory.runtime_run_id::text, ''),
		       COALESCE(memory.task_id::text, ''), COALESCE(memory.runtime_turn_id::text, ''),
		       memory.memory_type, memory.title, memory.content, memory.source_type,
		       memory.source_reference, memory.confidence::float8, memory.trust_level,
		       memory.status, memory.version, memory.metadata, memory.created_at, memory.updated_at
		FROM memory_candidates candidate
		JOIN memory_records memory ON memory.id = candidate.memory_id
		WHERE memory.project_id = $1
		  AND memory.scope_type <> 'GLOBAL'
		  AND candidate.review_status = 'PENDING'
		ORDER BY candidate.created_at DESC, candidate.id
	`, projectID)
	if err != nil {
		return nil, fmt.Errorf("list pending Project Memory candidates: %w", err)
	}
	defer rows.Close()
	items := make([]Candidate, 0)
	for rows.Next() {
		var item Candidate
		var metadata []byte
		if err := rows.Scan(
			&item.ID, &item.Reason, &item.ReviewStatus, &item.CreatedAt,
			&item.Memory.ID, &item.Memory.ScopeType, &item.Memory.ScopeID,
			&item.Memory.ProjectID, &item.Memory.RuntimeRunID, &item.Memory.TaskID,
			&item.Memory.RuntimeTurnID, &item.Memory.MemoryType, &item.Memory.Title,
			&item.Memory.Content, &item.Memory.SourceType, &item.Memory.SourceReference,
			&item.Memory.Confidence, &item.Memory.TrustLevel, &item.Memory.Status,
			&item.Memory.Version, &metadata, &item.Memory.CreatedAt, &item.Memory.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan pending Project Memory candidate: %w", err)
		}
		if err := json.Unmarshal(metadata, &item.Memory.Metadata); err != nil {
			return nil, fmt.Errorf("decode pending Project Memory metadata: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate pending Project Memory candidates: %w", err)
	}
	return items, nil
}

func (r *PostgresRepository) RecordProjectAccess(ctx context.Context, userID, projectID string, memoryIDs []string) error {
	if len(memoryIDs) == 0 {
		return nil
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin Project Memory access audit: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	for _, memoryID := range memoryIDs {
		accessID, idErr := identity.NewUUID()
		if idErr != nil {
			return idErr
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO memory_access_logs (
				id, memory_id, actor_type, actor_id, action, project_id
			) VALUES ($1, $2, 'USER', $3, 'READ', $4)
		`, accessID, memoryID, userID, projectID); err != nil {
			return fmt.Errorf("persist Project Memory access audit: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit Project Memory access audit: %w", err)
	}
	return nil
}

func (r *PostgresRepository) ListMemoryVersions(ctx context.Context, projectID, memoryID string) ([]MemoryVersion, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT version.id::text, version.version, version.content,
		       version.source_type, version.source_reference, version.confidence::float8,
		       version.trust_level, version.change_reason, version.changed_by_type, version.created_at,
		       version.valid_until
		FROM memory_versions version
		JOIN memory_records memory ON memory.id=version.memory_id
		WHERE memory.project_id=$1 AND memory.id=$2
		ORDER BY version.version DESC, version.created_at DESC, version.id
	`, projectID, memoryID)
	if err != nil {
		return nil, fmt.Errorf("list Project Memory versions: %w", err)
	}
	defer rows.Close()
	items := make([]MemoryVersion, 0)
	for rows.Next() {
		var item MemoryVersion
		if err := rows.Scan(
			&item.ID, &item.Version, &item.Content, &item.SourceType,
			&item.SourceReference, &item.Confidence, &item.TrustLevel,
			&item.ChangeReason, &item.ChangedByType, &item.CreatedAt, &item.ValidUntil,
		); err != nil {
			return nil, fmt.Errorf("scan Project Memory version: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate Project Memory versions: %w", err)
	}
	return items, nil
}

func (r *PostgresRepository) UpdateMemoryStatus(ctx context.Context, userID, projectID, memoryID, status, reason string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin Project Memory status transition: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var item MemoryVersion
	var currentStatus string
	err = tx.QueryRow(ctx, `
		SELECT memory.id::text, memory.version, memory.content,
		       memory.source_type, memory.source_reference, memory.confidence::float8,
		       memory.trust_level, memory.status
		FROM memory_records memory
		WHERE memory.id=$1 AND memory.project_id=$2
		FOR UPDATE
	`, memoryID, projectID).Scan(
		&item.ID, &item.Version, &item.Content, &item.SourceType,
		&item.SourceReference, &item.Confidence, &item.TrustLevel, &currentStatus,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("lock Project Memory record for lifecycle transition: %w", err)
	}
	if currentStatus != "ACTIVE" {
		return ErrInvalidInput
	}

	versionID, err := identity.NewUUID()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE memory_records
		SET status=$3, version=version+1, updated_at=NOW()
		WHERE id=$1 AND project_id=$2 AND status='ACTIVE'
	`, memoryID, projectID, status); err != nil {
		return fmt.Errorf("update Project Memory lifecycle state: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO memory_versions (
			id, memory_id, version, content, source_type, source_reference,
			confidence, trust_level, change_reason, changed_by_type
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 'USER')
	`, versionID, memoryID, item.Version+1, item.Content, item.SourceType,
		item.SourceReference, item.Confidence, item.TrustLevel, reason); err != nil {
		return fmt.Errorf("persist Project Memory lifecycle version: %w", err)
	}
	accessID, err := identity.NewUUID()
	if err != nil {
		return err
	}
	action := "ARCHIVE"
	if status == "INVALIDATED" {
		action = "INVALIDATE"
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO memory_access_logs (
			id, memory_id, actor_type, actor_id, action, project_id
		) VALUES ($1, $2, 'USER', $3, $4, $5)
	`, accessID, memoryID, userID, action, projectID); err != nil {
		return fmt.Errorf("persist Project Memory lifecycle audit: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit Project Memory lifecycle transition: %w", err)
	}
	return nil
}

func (r *PostgresRepository) SetMemoryExpiration(ctx context.Context, userID, projectID, memoryID string, validUntil *time.Time, reason string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil { return fmt.Errorf("begin Memory expiration update: %w", err) }
	defer func() { _ = tx.Rollback(context.Background()) }()
	var snapshot MemoryVersion
	err = tx.QueryRow(ctx, `
		SELECT version, content, source_type, source_reference, confidence::float8,
		       trust_level, valid_until
		FROM memory_records WHERE id=$1 AND project_id=$2 AND status='ACTIVE' FOR UPDATE
	`, memoryID, projectID).Scan(&snapshot.Version, &snapshot.Content, &snapshot.SourceType,
		&snapshot.SourceReference, &snapshot.Confidence, &snapshot.TrustLevel, &snapshot.ValidUntil)
	if errors.Is(err, pgx.ErrNoRows) { return ErrNotFound }
	if err != nil { return fmt.Errorf("lock active Memory for expiration update: %w", err) }
	versionID, err := identity.NewUUID()
	if err != nil { return err }
	if _, err := tx.Exec(ctx, `
		UPDATE memory_records SET valid_until=$3, version=version+1, updated_at=NOW()
		WHERE id=$1 AND project_id=$2 AND status='ACTIVE'
	`, memoryID, projectID, validUntil); err != nil { return fmt.Errorf("update Memory expiration: %w", err) }
	if _, err := tx.Exec(ctx, `
		INSERT INTO memory_versions(id,memory_id,version,content,source_type,source_reference,
			confidence,trust_level,change_reason,changed_by_type,valid_until)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,'USER',$10)
	`, versionID, memoryID, snapshot.Version+1, snapshot.Content, snapshot.SourceType,
		snapshot.SourceReference, snapshot.Confidence, snapshot.TrustLevel, reason, validUntil); err != nil {
		return fmt.Errorf("persist Memory expiration version: %w", err)
	}
	accessID, err := identity.NewUUID()
	if err != nil { return err }
	if _, err := tx.Exec(ctx, `
		INSERT INTO memory_access_logs(id,memory_id,actor_type,actor_id,action,project_id)
		VALUES($1,$2,'USER',$3,'UPDATE',$4)
	`, accessID, memoryID, userID, projectID); err != nil { return fmt.Errorf("persist Memory expiration audit: %w", err) }
	if err := tx.Commit(ctx); err != nil { return fmt.Errorf("commit Memory expiration update: %w", err) }
	return nil
}

func (r *PostgresRepository) CreateCandidate(ctx context.Context, input CandidateInput) (Record, error) {
	id, err := identity.NewUUID()
	if err != nil {
		return Record{}, err
	}
	candidateID, err := identity.NewUUID()
	if err != nil {
		return Record{}, err
	}
	metadata, err := json.Marshal(input.Metadata)
	if err != nil {
		return Record{}, fmt.Errorf("encode Memory candidate metadata: %w", err)
	}
	var scopeID any
	if input.ScopeID != "" {
		scopeID = input.ScopeID
	}
	var projectID any
	if input.ProjectID != "" {
		projectID = input.ProjectID
	}
	var runID, taskID, turnID any
	if input.RuntimeRunID != "" { runID = input.RuntimeRunID }
	if input.TaskID != "" { taskID = input.TaskID }
	if input.RuntimeTurnID != "" { turnID = input.RuntimeTurnID }
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Record{}, fmt.Errorf("begin Memory candidate insert: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	_, err = tx.Exec(ctx, `
		INSERT INTO memory_records (
			id, scope_type, scope_id, owner_user_id, project_id,
			runtime_run_id, task_id, runtime_turn_id, memory_type,
			title, content, source_type, source_reference,
			confidence, trust_level, status, version, metadata
		) VALUES (
			$1, $2, $3::uuid, $4, $5, $6, $7, $8, $9,
			$10, $11, $12, $13, $14, $15, 'CANDIDATE', 1, $16
		)
	`, id, input.ScopeType, scopeID, input.UserID, projectID,
		runID, taskID, turnID, input.MemoryType, input.Title, input.Content,
		input.SourceType, input.SourceReference, input.Confidence, input.TrustLevel, metadata)
	if err != nil {
		return Record{}, fmt.Errorf("persist Memory candidate record: %w", err)
	}
	versionID, err := identity.NewUUID()
	if err != nil {
		return Record{}, err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO memory_versions (
			id, memory_id, version, content, source_type, source_reference,
			confidence, trust_level, change_reason, changed_by_type
		) VALUES ($1, $2, 1, $3, $4, $5, $6, $7, $8, 'AI')
	`, versionID, id, input.Content, input.SourceType, input.SourceReference,
		input.Confidence, input.TrustLevel, input.Reason)
	if err != nil {
		return Record{}, fmt.Errorf("persist Memory initial version: %w", err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO memory_candidates (
			id, memory_id, candidate_reason, review_status
		) VALUES ($1, $2, $3, 'PENDING')
	`, candidateID, id, input.Reason)
	if err != nil {
		return Record{}, fmt.Errorf("persist Memory review candidate: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Record{}, fmt.Errorf("commit Memory candidate: %w", err)
	}
	return Record{
		ID: id, ScopeType: input.ScopeType, ScopeID: input.ScopeID,
		ProjectID: input.ProjectID, RuntimeRunID: input.RuntimeRunID, TaskID: input.TaskID,
		RuntimeTurnID: input.RuntimeTurnID, MemoryType: input.MemoryType, Title: input.Title,
		Content: input.Content, SourceType: input.SourceType, SourceReference: input.SourceReference,
		Confidence: input.Confidence, TrustLevel: input.TrustLevel, Status: "CANDIDATE",
		Version: 1, Metadata: input.Metadata,
	}, nil
}

func (r *PostgresRepository) ReviewCandidate(
	ctx context.Context,
	reviewerUserID, projectID, candidateID, decision, reason string,
) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var memoryID string
	err = tx.QueryRow(ctx, `
		SELECT memory_id::text FROM memory_candidates
		WHERE id = $1 AND review_status = 'PENDING'
		  AND EXISTS (
			SELECT 1 FROM memory_records memory
			WHERE memory.id = memory_candidates.memory_id
			  AND memory.project_id = $2
		  AND memory.scope_type <> 'GLOBAL'
		)
		FOR UPDATE
	`, candidateID, projectID).Scan(&memoryID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("load Memory candidate review: %w", err)
	}
	var memory Record
	var metadata []byte
	err = tx.QueryRow(ctx, `
		SELECT id::text, scope_type, COALESCE(scope_id::text, ''),
		       COALESCE(project_id::text, ''), COALESCE(runtime_run_id::text, ''),
		       COALESCE(task_id::text, ''), COALESCE(runtime_turn_id::text, ''),
		       memory_type, title, content, source_type, source_reference,
		       confidence::float8, trust_level, status, version, metadata
		FROM memory_records
		WHERE id = $1
		FOR UPDATE
	`, memoryID).Scan(
		&memory.ID, &memory.ScopeType, &memory.ScopeID, &memory.ProjectID,
		&memory.RuntimeRunID, &memory.TaskID, &memory.RuntimeTurnID,
		&memory.MemoryType, &memory.Title, &memory.Content, &memory.SourceType,
		&memory.SourceReference, &memory.Confidence, &memory.TrustLevel,
		&memory.Status, &memory.Version, &metadata,
	)
	if err != nil {
		return fmt.Errorf("lock Memory record for review: %w", err)
	}
	if err := json.Unmarshal(metadata, &memory.Metadata); err != nil {
		return err
	}
	nextStatus := "ACTIVE"
	if decision == "REJECTED" {
		nextStatus = "INVALIDATED"
	}
	versionID, err := identity.NewUUID()
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		UPDATE memory_records
		SET status = $2, version = version + 1, updated_at = NOW()
		WHERE id = $1
	`, memory.ID, nextStatus)
	if err != nil {
		return fmt.Errorf("apply Memory candidate decision: %w", err)
	}
	_, err = tx.Exec(ctx, `
		UPDATE memory_candidates
		SET review_status = $2, reviewer_user_id = $3, reviewed_at = NOW()
		WHERE id = $1 AND review_status = 'PENDING'
	`, candidateID, decision, reviewerUserID)
	if err != nil {
		return fmt.Errorf("persist Memory candidate review: %w", err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO memory_versions (
			id, memory_id, version, content, source_type, source_reference,
			confidence, trust_level, change_reason, changed_by_type
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 'USER')
	`, versionID, memory.ID, memory.Version+1, memory.Content, memory.SourceType,
		memory.SourceReference, memory.Confidence, memory.TrustLevel, reason)
	if err != nil {
		return fmt.Errorf("persist reviewed Memory version: %w", err)
	}
	accessID, err := identity.NewUUID()
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO memory_access_logs (
			id, memory_id, actor_type, actor_id, action, project_id
		) VALUES ($1, $2, 'USER', $3, 'UPDATE', NULLIF($4, '')::uuid)
	`, accessID, memory.ID, reviewerUserID, memory.ProjectID)
	if err != nil {
		return fmt.Errorf("persist Memory review audit: %w", err)
	}
	return tx.Commit(ctx)
}

var _ Repository = (*PostgresRepository)(nil)

func (r *PostgresRepository) ListRelationships(ctx context.Context, projectID, memoryID string) ([]Relationship, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT relationship.id::text, relationship.project_id::text,
		       relationship.source_memory_id::text, source.title,
		       relationship.target_memory_id::text, target.title,
		       relationship.relationship_type, relationship.reason, relationship.status,
		       relationship.created_by::text, relationship.created_at,
		       COALESCE(relationship.updated_by::text,''), relationship.change_reason,
		       relationship.updated_at
		FROM memory_relationship_edges relationship
		JOIN memory_records source ON source.id=relationship.source_memory_id
		JOIN memory_records target ON target.id=relationship.target_memory_id
		WHERE relationship.project_id=$1
		  AND (relationship.source_memory_id=$2 OR relationship.target_memory_id=$2)
		ORDER BY relationship.updated_at DESC, relationship.id
	`, projectID, memoryID)
	if err != nil {
		return nil, fmt.Errorf("list Project Memory relationships: %w", err)
	}
	defer rows.Close()
	items := make([]Relationship, 0)
	for rows.Next() {
		var item Relationship
		if err := rows.Scan(
			&item.ID, &item.ProjectID, &item.SourceMemoryID, &item.SourceTitle,
			&item.TargetMemoryID, &item.TargetTitle, &item.RelationshipType,
			&item.Reason, &item.Status, &item.CreatedBy, &item.CreatedAt,
			&item.UpdatedBy, &item.ChangeReason, &item.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan Project Memory relationship: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate Project Memory relationships: %w", err)
	}
	return items, nil
}

func (r *PostgresRepository) CreateRelationship(ctx context.Context, input RelationshipInput) (Relationship, error) {
	if input.SourceMemoryID == input.TargetMemoryID {
		return Relationship{}, ErrInvalidInput
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Relationship{}, fmt.Errorf("begin Project Memory relationship: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	endpointRows, err := tx.Query(ctx, `
		SELECT id::text
		FROM memory_records
		WHERE project_id=$1
		  AND id=ANY($2::uuid[])
		  AND status='ACTIVE'
		ORDER BY id
		FOR UPDATE
	`, input.ProjectID, []string{input.SourceMemoryID,input.TargetMemoryID})
	if err != nil {
		return Relationship{}, fmt.Errorf("lock Project Memory relationship endpoints: %w", err)
	}
	eligible := 0
	for endpointRows.Next() {
		var memoryID string
		if err := endpointRows.Scan(&memoryID); err != nil {
			endpointRows.Close()
			return Relationship{}, fmt.Errorf("scan Project Memory relationship endpoint: %w", err)
		}
		eligible++
	}
	if err := endpointRows.Err(); err != nil {
		endpointRows.Close()
		return Relationship{}, fmt.Errorf("iterate Project Memory relationship endpoints: %w", err)
	}
	endpointRows.Close()
	if eligible != 2 {
		return Relationship{}, ErrNotFound
	}
	id, err := identity.NewUUID()
	if err != nil {
		return Relationship{}, err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO memory_relationship_edges(
			id,project_id,source_memory_id,target_memory_id,relationship_type,
			reason,status,created_by
		) VALUES($1,$2,$3,$4,$5,$6,'ACTIVE',$7)
		ON CONFLICT(project_id,source_memory_id,target_memory_id,relationship_type)
		DO UPDATE SET status='ACTIVE',reason=EXCLUDED.reason,updated_by=EXCLUDED.created_by,
			change_reason='Reactivated by an authorized Project manager.',updated_at=NOW()
	`, id,input.ProjectID,input.SourceMemoryID,input.TargetMemoryID,input.RelationshipType,input.Reason,input.UserID)
	if err != nil {
		return Relationship{}, fmt.Errorf("persist Project Memory relationship: %w", err)
	}
	for _, memoryID := range []string{input.SourceMemoryID, input.TargetMemoryID} {
		auditID, auditErr := identity.NewUUID()
		if auditErr != nil {
			return Relationship{}, auditErr
		}
		if _, auditErr = tx.Exec(ctx, `
			INSERT INTO memory_access_logs(id,memory_id,actor_type,actor_id,action,project_id)
			VALUES($1,$2,'USER',$3,'WRITE',$4)
		`, auditID, memoryID, input.UserID, input.ProjectID); auditErr != nil {
			return Relationship{}, fmt.Errorf("audit Project Memory relationship creation: %w", auditErr)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Relationship{}, fmt.Errorf("commit Project Memory relationship: %w", err)
	}
	rows, err := r.ListRelationships(ctx,input.ProjectID,input.SourceMemoryID)
	if err != nil { return Relationship{},err }
	for _, item := range rows {
		if item.SourceMemoryID==input.SourceMemoryID && item.TargetMemoryID==input.TargetMemoryID &&
			item.RelationshipType==input.RelationshipType {
			return item,nil
		}
	}
	return Relationship{}, ErrNotFound
}

func (r *PostgresRepository) SetRelationshipStatus(
	ctx context.Context, userID, projectID, relationshipID, status, reason string,
) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin Project Memory relationship update: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var sourceMemoryID, targetMemoryID string
	err = tx.QueryRow(ctx, `
		UPDATE memory_relationship_edges
		SET status=$3,updated_by=$4,change_reason=$5,updated_at=NOW()
		WHERE id=$1 AND project_id=$2
		RETURNING source_memory_id::text,target_memory_id::text
	`, relationshipID, projectID, status, userID, reason).Scan(&sourceMemoryID, &targetMemoryID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("update Project Memory relationship state: %w", err)
	}
	for _, memoryID := range []string{sourceMemoryID, targetMemoryID} {
		auditID, auditErr := identity.NewUUID()
		if auditErr != nil {
			return auditErr
		}
		if _, auditErr = tx.Exec(ctx, `
			INSERT INTO memory_access_logs(id,memory_id,actor_type,actor_id,action,project_id)
			VALUES($1,$2,'USER',$3,'UPDATE',$4)
		`, auditID, memoryID, userID, projectID); auditErr != nil {
			return fmt.Errorf("audit Project Memory relationship update: %w", auditErr)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit Project Memory relationship update: %w", err)
	}
	return nil
}

