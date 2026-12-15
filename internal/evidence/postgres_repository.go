package evidence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/identity"
)

var (
	ErrRepositoryRequired = errors.New("evidence repository is required")
	ErrInvalidEvidence    = errors.New("evidence metadata or content is invalid")
	ErrEvidenceNotFound   = errors.New("evidence not found")
	ErrEvidenceIntegrity  = errors.New("evidence file failed integrity verification")
)

const MaxEvidenceBytes = 16 << 20

var evidenceFilePattern = regexp.MustCompile(`^evidence/[0-9a-f-]{36}\.blob$`)

type PostgresRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresRepository(pool *pgxpool.Pool) (*PostgresRepository, error) {
	if pool == nil {
		return nil, errors.New("evidence PostgreSQL pool is required")
	}
	return &PostgresRepository{pool: pool}, nil
}

func (r *PostgresRepository) Save(ctx context.Context, input SaveInput) (Record, error) {
	input.Title = strings.TrimSpace(input.Title)
	input.Summary = strings.TrimSpace(input.Summary)
	input.SourceType = strings.ToUpper(strings.TrimSpace(input.SourceType))
	if input.ProjectID == "" || input.Title == "" || len(input.Title) > 240 ||
		len(input.Summary) > 5000 || len(input.Content) == 0 || len(input.Content) > MaxEvidenceBytes {
		return Record{}, ErrInvalidEvidence
	}
	if input.SourceType == "" {
		input.SourceType = "AGENT_OUTPUT"
	}
	mediaType, _, err := mime.ParseMediaType(input.ContentType)
	if err != nil || mediaType == "" {
		return Record{}, fmt.Errorf("%w: content type must be a valid MIME type", ErrInvalidEvidence)
	}
	switch input.SourceType {
	case "AGENT_OUTPUT", "TOOL_OUTPUT", "USER_UPLOAD", "HTTP_RESPONSE", "STATIC_ANALYSIS", "MODEL_ANALYSIS":
	default:
		return Record{}, fmt.Errorf("%w: unsupported evidence source type", ErrInvalidEvidence)
	}

	var rootPath string
	var rootDevice, rootInode int64
	err = r.pool.QueryRow(ctx, `
		SELECT root_path, root_device, root_inode
		FROM project_storage_locations
		WHERE project_id = $1
	`, input.ProjectID).Scan(&rootPath, &rootDevice, &rootInode)
	if errors.Is(err, pgx.ErrNoRows) {
		return Record{}, fmt.Errorf("%w: project storage location not found", ErrInvalidEvidence)
	}
	if err != nil {
		return Record{}, fmt.Errorf("load project evidence storage location: %w", err)
	}
	if err := verifyStorageRoot(rootPath, rootDevice, rootInode); err != nil {
		return Record{}, err
	}

	id, err := identity.NewUUID()
	if err != nil {
		return Record{}, err
	}
	fileKey := filepath.ToSlash(filepath.Join("evidence", id+".blob"))
	targetPath := filepath.Join(rootPath, filepath.FromSlash(fileKey))
	evidenceDir := filepath.Dir(targetPath)
	dirInfo, err := os.Lstat(evidenceDir)
	if err != nil || !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 {
		return Record{}, fmt.Errorf("%w: evidence directory is missing or unsafe", ErrInvalidEvidence)
	}
	contentHash := sha256.Sum256(input.Content)
	hashText := hex.EncodeToString(contentHash[:])
	file, err := os.OpenFile(targetPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return Record{}, fmt.Errorf("create immutable evidence file: %w", err)
	}
	writeOK := false
	defer func() {
		_ = file.Close()
		if !writeOK {
			_ = os.Remove(targetPath)
		}
	}()
	written, err := file.Write(input.Content)
	if err != nil || written != len(input.Content) {
		if err == nil {
			err = errors.New("short evidence write")
		}
		return Record{}, fmt.Errorf("write evidence content: %w", err)
	}
	if err := file.Sync(); err != nil {
		return Record{}, fmt.Errorf("sync evidence content: %w", err)
	}
	if err := file.Close(); err != nil {
		return Record{}, fmt.Errorf("close evidence file: %w", err)
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Record{}, fmt.Errorf("begin evidence metadata transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	_, err = tx.Exec(ctx, `
		INSERT INTO evidence (
			id, project_id, engagement_id, task_id, asset_id,
			source_type, source_ref, title, summary, file_key,
			content_hash, content_type, size_bytes, redaction_state,
			integrity_state, collected_at
		) VALUES (
			$1, $2, NULLIF($3, '')::uuid, NULLIF($4, '')::uuid, NULLIF($5, '')::uuid,
			$6, $7, $8, $9, $10, $11, $12, $13, 'NOT_REQUIRED', 'VALID', NOW()
		)
	`, id, input.ProjectID, input.EngagementID, input.TaskID, input.AssetID,
		input.SourceType, input.SourceRef, input.Title, input.Summary,
		fileKey, hashText, mediaType, int64(len(input.Content)))
	if err != nil {
		return Record{}, fmt.Errorf("persist evidence metadata: %w", err)
	}
	if err := appendEvidenceActivityEventInTx(ctx, tx, input, id, hashText); err != nil {
		return Record{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Record{}, fmt.Errorf("commit evidence metadata: %w", err)
	}
	writeOK = true
	return Record{
		ID: id, ProjectID: input.ProjectID, EngagementID: input.EngagementID,
		TaskID: input.TaskID, AssetID: input.AssetID, SourceType: input.SourceType,
		SourceRef: input.SourceRef, Title: input.Title, Summary: input.Summary,
		ContentHash: hashText, ContentType: mediaType, SizeBytes: int64(len(input.Content)),
		RedactionState: "NOT_REQUIRED", IntegrityState: "VALID",
		CollectedAt: time.Now().UTC(), CreatedAt: time.Now().UTC(), FileKey: fileKey,
	}, nil
}

func appendEvidenceActivityEventInTx(ctx context.Context, tx pgx.Tx, input SaveInput, evidenceID, contentHash string) error {
	detail, err := json.Marshal(map[string]any{
		"evidence_id": evidenceID,
		"source_type": input.SourceType,
		"content_hash": contentHash,
		"content_type": input.ContentType,
		"size_bytes": len(input.Content),
	})
	if err != nil {
		return fmt.Errorf("encode Evidence activity detail: %w", err)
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
		UPDATE projects
		SET event_sequence = event_sequence + 1, updated_at = NOW()
		WHERE id = $1 AND status = 'ACTIVE'
		RETURNING event_sequence
	`, input.ProjectID).Scan(&sequence); err != nil {
		return fmt.Errorf("allocate Evidence activity sequence: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO activity_events (
			id, project_id, engagement_id, task_id, sequence_no,
			event_type, severity, summary, detail, occurred_at
		) VALUES ($1, $2, NULLIF($3, '')::uuid, NULLIF($4, '')::uuid,
		          $5, 'EVIDENCE_CREATED', 'NOTICE', $6, $7, NOW())
	`, eventID, input.ProjectID, input.EngagementID, input.TaskID,
		sequence, "新证据已保存："+input.Title, detail); err != nil {
		return fmt.Errorf("persist Evidence activity event: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO event_outbox (id, project_id, event_id, status)
		VALUES ($1, $2, $3, 'PENDING')
	`, outboxID, input.ProjectID, eventID); err != nil {
		return fmt.Errorf("create Evidence activity outbox record: %w", err)
	}
	return nil
}

func (r *PostgresRepository) ListForTask(ctx context.Context, projectID, taskID string, limit int) ([]Record, error) {
	if projectID == "" || taskID == "" {
		return nil, ErrInvalidEvidence
	}
	if limit <= 0 || limit > 100 {
		limit = 40
	}
	rows, err := r.pool.Query(ctx, evidenceSelect+`
		WHERE evidence.project_id = $1 AND evidence.task_id = $2
		ORDER BY evidence.created_at DESC, evidence.id
		LIMIT $3
	`, projectID, taskID, limit)
	if err != nil {
		return nil, fmt.Errorf("list task evidence: %w", err)
	}
	defer rows.Close()
	items := make([]Record, 0)
	for rows.Next() {
		item, err := scanRecord(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate task evidence: %w", err)
	}
	return items, nil
}

func (r *PostgresRepository) ListForEngagement(ctx context.Context, projectID, engagementID string, limit int) ([]Record, error) {
	if projectID == "" || engagementID == "" {
		return nil, ErrInvalidEvidence
	}
	if limit <= 0 || limit > 100 {
		limit = 60
	}
	rows, err := r.pool.Query(ctx, evidenceSelect+`
		WHERE evidence.project_id = $1
		  AND evidence.engagement_id = $2
		  AND evidence.integrity_state = 'VALID'
		  AND evidence.redaction_state IN ('NOT_REQUIRED', 'REDACTED')
		ORDER BY evidence.created_at DESC, evidence.id
		LIMIT $3
	`, projectID, engagementID, limit)
	if err != nil {
		return nil, fmt.Errorf("list Engagement evidence: %w", err)
	}
	defer rows.Close()
	items := make([]Record, 0)
	for rows.Next() {
		item, err := scanRecord(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate Engagement evidence: %w", err)
	}
	return items, nil
}

func (r *PostgresRepository) Read(ctx context.Context, projectID, evidenceID string) (Record, []byte, error) {
	item, err := scanRecord(r.pool.QueryRow(ctx, evidenceSelect+`
		WHERE evidence.project_id = $1 AND evidence.id = $2
	`, projectID, evidenceID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Record{}, nil, ErrEvidenceNotFound
	}
	if err != nil {
		return Record{}, nil, fmt.Errorf("load evidence metadata: %w", err)
	}
	if !evidenceFilePattern.MatchString(item.FileKey) {
		return Record{}, nil, ErrEvidenceIntegrity
	}

	var rootPath string
	var rootDevice, rootInode int64
	if err := r.pool.QueryRow(ctx, `
		SELECT root_path, root_device, root_inode
		FROM project_storage_locations WHERE project_id = $1
	`, projectID).Scan(&rootPath, &rootDevice, &rootInode); err != nil {
		return Record{}, nil, fmt.Errorf("load evidence project root: %w", err)
	}
	if err := verifyStorageRoot(rootPath, rootDevice, rootInode); err != nil {
		return Record{}, nil, err
	}
	target := filepath.Join(rootPath, filepath.FromSlash(item.FileKey))
	info, err := os.Lstat(target)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() != item.SizeBytes {
		return Record{}, nil, ErrEvidenceIntegrity
	}
	content, err := os.ReadFile(target)
	if err != nil {
		return Record{}, nil, fmt.Errorf("read evidence content: %w", err)
	}
	hash := sha256.Sum256(content)
	if hex.EncodeToString(hash[:]) != item.ContentHash {
		return Record{}, nil, ErrEvidenceIntegrity
	}
	return item, content, nil
}

const evidenceSelect = `
	SELECT evidence.id::text, evidence.project_id::text,
	       COALESCE(evidence.engagement_id::text, ''),
	       COALESCE(evidence.task_id::text, ''),
	       COALESCE(evidence.asset_id::text, ''),
	       evidence.source_type, evidence.source_ref, evidence.title,
	       evidence.summary, evidence.file_key, evidence.content_hash,
	       evidence.content_type, evidence.size_bytes, evidence.redaction_state,
	       evidence.integrity_state, evidence.collected_at, evidence.created_at
	FROM evidence
`

func scanRecord(row interface{ Scan(...any) error }) (Record, error) {
	var item Record
	err := row.Scan(
		&item.ID, &item.ProjectID, &item.EngagementID, &item.TaskID, &item.AssetID,
		&item.SourceType, &item.SourceRef, &item.Title, &item.Summary,
		&item.FileKey, &item.ContentHash, &item.ContentType, &item.SizeBytes,
		&item.RedactionState, &item.IntegrityState, &item.CollectedAt, &item.CreatedAt,
	)
	return item, err
}

func verifyStorageRoot(rootPath string, device, inode int64) error {
	if rootPath == "" || !filepath.IsAbs(rootPath) {
		return ErrEvidenceIntegrity
	}
	canonical, err := filepath.EvalSymlinks(rootPath)
	if err != nil || canonical != filepath.Clean(rootPath) {
		return ErrEvidenceIntegrity
	}
	info, err := os.Lstat(canonical)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return ErrEvidenceIntegrity
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int64(stat.Dev) != device || int64(stat.Ino) != inode {
		return ErrEvidenceIntegrity
	}
	return nil
}
