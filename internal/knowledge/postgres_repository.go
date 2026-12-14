package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/identity"
)

type PostgresRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresRepository(pool *pgxpool.Pool) (*PostgresRepository, error) {
	if pool == nil {
		return nil, errors.New("Knowledge PostgreSQL pool is required")
	}
	return &PostgresRepository{pool: pool}, nil
}

func (r *PostgresRepository) Search(ctx context.Context, input SearchInput) ([]Snippet, error) {
	if input.ProjectID == "" || input.UserID == "" || strings.TrimSpace(input.Query) == "" {
		return nil, ErrInvalidInput
	}
	if input.Limit <= 0 || input.Limit > 20 {
		input.Limit = 8
	}
	rows, err := r.pool.Query(ctx, `
		SELECT chunk.id::text, document.id::text, source.id::text,
		       source.name, source.scope_type, document.domain, document.category,
		       document.title, chunk.content, chunk.content_hash,
		       COALESCE(source.version, document.document_version),
		       source.trust_level,
		       GREATEST(
		         ts_rank(chunk.search_vector, plainto_tsquery('simple', $4)),
		         CASE WHEN chunk.content ILIKE '%' || $4 || '%' THEN 0.15 ELSE 0 END
		       )::float8 AS relevance_score,
		       chunk.location, document.applicability, document.verified_at
		FROM knowledge_chunks chunk
		JOIN knowledge_documents document ON document.id = chunk.document_id
		JOIN knowledge_sources source ON source.id = chunk.source_id
		WHERE source.status = 'ACTIVE'
		  AND document.status = 'ACTIVE'
		  AND source.trust_level IN ('T1', 'T2', 'T3', 'T4', 'T5')
		  AND (
			(source.scope_type = 'GLOBAL' AND source.project_id IS NULL AND document.project_id IS NULL)
			OR (source.scope_type = 'USER' AND source.owner_user_id = $1
			    AND source.project_id IS NULL AND document.project_id IS NULL)
			OR (source.scope_type = 'PROJECT' AND source.project_id = $2
			    AND source.owner_user_id = $1 AND document.project_id = $2
			    AND chunk.project_id = $2)
		  )
		  AND (document.domain = $3 OR document.domain = 'GENERAL' OR $3 = '')
		  AND (
			chunk.search_vector @@ plainto_tsquery('simple', $4)
			OR chunk.content ILIKE '%' || $4 || '%'
			OR document.title ILIKE '%' || $4 || '%'
		  )
		ORDER BY relevance_score DESC,
		         CASE source.trust_level
		           WHEN 'T1' THEN 1 WHEN 'T2' THEN 2 WHEN 'T3' THEN 3
		           WHEN 'T4' THEN 4 ELSE 5
		         END,
		         document.verified_at DESC NULLS LAST,
		         document.document_version DESC,
		         chunk.chunk_index
		LIMIT $5
	`, input.UserID, input.ProjectID, input.Domain, input.Query, input.Limit)
	if err != nil {
		return nil, fmt.Errorf("query scope-filtered Knowledge chunks: %w", err)
	}
	defer rows.Close()
	items := make([]Snippet, 0)
	for rows.Next() {
		var item Snippet
		var location, applicability []byte
		err := rows.Scan(
			&item.ChunkID, &item.DocumentID, &item.SourceID,
			&item.SourceName, &item.SourceScope, &item.Domain, &item.Category,
			&item.Title, &item.Content, &item.ContentHash, &item.SourceVersion,
			&item.TrustLevel, &item.Relevance, &location, &applicability, &item.VerifiedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("scan Knowledge result: %w", err)
		}
		if err := json.Unmarshal(location, &item.Location); err != nil {
			return nil, fmt.Errorf("decode Knowledge chunk location: %w", err)
		}
		if err := json.Unmarshal(applicability, &item.Applicability); err != nil {
			return nil, fmt.Errorf("decode Knowledge applicability: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate Knowledge search results: %w", err)
	}
	return items, nil
}

func (r *PostgresRepository) RecordReferences(ctx context.Context, input SearchInput, snippets []Snippet) error {
	if len(snippets) == 0 {
		return nil
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin Knowledge reference transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	for _, snippet := range snippets {
		id, err := identity.NewUUID()
		if err != nil {
			return err
		}
		metadata, _ := json.Marshal(map[string]any{
			"title": snippet.Title,
			"source_name": snippet.SourceName,
			"source_scope": snippet.SourceScope,
			"location": snippet.Location,
			"applicability": snippet.Applicability,
		})
		_, err = tx.Exec(ctx, `
			INSERT INTO knowledge_references (
				id, project_id, engagement_id, runtime_run_id, task_id,
				agent_run_id, knowledge_chunk_id, relevance_score,
				trust_level, source_version, content_hash, citation_metadata
			) VALUES ($1, $2, NULLIF($3, '')::uuid, NULLIF($4, '')::uuid,
			          NULLIF($5, '')::uuid, NULLIF($6, '')::uuid, $7,
			          $8, $9, $10, $11, $12)
		`, id, input.ProjectID, input.EngagementID, input.RuntimeRunID,
			input.TaskID, input.AgentRunID, snippet.ChunkID, snippet.Relevance,
			snippet.TrustLevel, snippet.SourceVersion, snippet.ContentHash, metadata)
		if err != nil {
			return fmt.Errorf("persist Knowledge reference for Task: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit Knowledge retrieval references: %w", err)
	}
	return nil
}

var _ ReferenceRepository = (*PostgresRepository)(nil)
var _ = pgx.ErrNoRows
