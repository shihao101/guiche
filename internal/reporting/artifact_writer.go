package reporting

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shihao101/guiche/internal/identity"
	"github.com/shihao101/guiche/internal/project"
)

// persistRenderedArtifact publishes an immutable report file and then records
// its project-scoped metadata. A retry reuses an existing matching file rather
// than overwriting it, so a worker crash between filesystem and DB commits is safe.
func (w *Worker) persistRenderedArtifact(ctx context.Context, job GenerationJob, snapshotID string, rendered RenderedArtifact) (Artifact, error) {
	if rendered.Format == "" || rendered.Filename == "" || len(rendered.Content) == 0 {
		return Artifact{}, errors.New("rendered report artifact is incomplete")
	}
	sum := sha256.Sum256(rendered.Content)
	contentHash := hex.EncodeToString(sum[:])
	if rendered.SHA256 != "" && rendered.SHA256 != contentHash {
		return Artifact{}, ErrArtifactIntegrity
	}

	storageIdentity, err := w.repository.projectStorageIdentity(ctx, job.ProjectID)
	if err != nil {
		return Artifact{}, err
	}
	fileKey := path.Join("reports", job.ReportID, job.ReportVersionID, rendered.Filename)

	// A previous attempt may have committed the metadata already.
	existing, existingKey, lookupErr := w.repository.GetReportArtifactByJobFormat(ctx, job.ProjectID, job.ID, rendered.Format)
	if lookupErr == nil {
		if existing.ContentHash != contentHash || existing.SizeBytes != int64(len(rendered.Content)) {
			return Artifact{}, ErrArtifactIntegrity
		}
		stored, readErr := w.service.storage.ReadFile(storageIdentity, existingKey, maxDownloadBytes)
		if readErr != nil {
			return Artifact{}, fmt.Errorf("verify existing report artifact: %w", readErr)
		}
		if sha256.Sum256(stored) != sum {
			return Artifact{}, ErrArtifactIntegrity
		}
		return existing, nil
	}
	if !errors.Is(lookupErr, ErrNotFound) {
		return Artifact{}, lookupErr
	}

	createdFile := true
	if err := w.service.storage.WriteAtomic(storageIdentity, fileKey, rendered.Content); err != nil {
		if !errors.Is(err, project.ErrStorageFileExists) {
			return Artifact{}, fmt.Errorf("publish report artifact: %w", err)
		}
		createdFile = false
		stored, readErr := w.service.storage.ReadFile(storageIdentity, fileKey, maxDownloadBytes)
		if readErr != nil {
			return Artifact{}, fmt.Errorf("read pre-existing report artifact: %w", readErr)
		}
		if sha256.Sum256(stored) != sum {
			return Artifact{}, ErrArtifactIntegrity
		}
	}

	artifactID, err := identity.NewUUID()
	if err != nil {
		if createdFile { _ = w.service.storage.RemoveFile(storageIdentity, fileKey) }
		return Artifact{}, err
	}
	tx, err := w.repository.pool.Begin(ctx)
	if err != nil {
		if createdFile { _ = w.service.storage.RemoveFile(storageIdentity, fileKey) }
		return Artifact{}, fmt.Errorf("begin report artifact metadata transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var engagementID *string
	if err := tx.QueryRow(ctx, `
		SELECT engagement_id::text FROM reports
		WHERE id=$1 AND project_id=$2 AND status='ACTIVE' AND deleted_at IS NULL
	`, job.ReportID, job.ProjectID).Scan(&engagementID); err != nil {
		if createdFile { _ = w.service.storage.RemoveFile(storageIdentity, fileKey) }
		return Artifact{}, fmt.Errorf("verify report ownership for artifact: %w", err)
	}

	now := time.Now().UTC()
	_, err = tx.Exec(ctx, `
		INSERT INTO artifacts (
			id,project_id,engagement_id,artifact_type,filename,file_key,mime_type,
			size_bytes,content_hash,generation_status,generated_by,generated_at,
			report_id,report_version_id,generation_job_id,snapshot_id,file_format
		) VALUES (
			$1,$2,$3,'REPORT',$4,$5,$6,$7,$8,'COMPLETED',$9,$10,
			$11,$12,$13,$14,$15
		)
	`, artifactID, job.ProjectID, engagementID, rendered.Filename, fileKey, rendered.MIMEType,
		int64(len(rendered.Content)), contentHash, "report-worker:"+w.workerID, now,
		job.ReportID, job.ReportVersionID, job.ID, snapshotID, rendered.Format)
	if err != nil {
		if createdFile { _ = w.service.storage.RemoveFile(storageIdentity, fileKey) }
		return Artifact{}, fmt.Errorf("persist report artifact metadata: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		// The commit outcome can be ambiguous. Keep the file; the next attempt
		// resolves this by querying the unique job/format metadata key.
		return Artifact{}, fmt.Errorf("commit report artifact metadata: %w", err)
	}

	return Artifact{
		ID: artifactID, ProjectID: job.ProjectID, ReportID: job.ReportID,
		ReportVersionID: job.ReportVersionID, GenerationJobID: job.ID,
		SnapshotID: snapshotID, Format: rendered.Format, Filename: rendered.Filename,
		MIMEType: rendered.MIMEType, SizeBytes: int64(len(rendered.Content)),
		ContentHash: contentHash, Status: "COMPLETED", CreatedAt: now, GeneratedAt: &now,
	}, nil
}

// GetReportArtifactByJobFormat returns the artifact already persisted for one
// report job and format. The project predicate is required for tenant isolation.
func (r *PostgresRepository) GetReportArtifactByJobFormat(ctx context.Context, projectID, jobID string, format Format) (Artifact, string, error) {
	var item Artifact
	var fileKey string
	var reportID, versionID, storedJobID, snapshotID, storedFormat *string
	err := r.pool.QueryRow(ctx, `
		SELECT id::text,project_id::text,report_id::text,report_version_id::text,
		       generation_job_id::text,snapshot_id::text,file_format,filename,mime_type,
		       size_bytes,content_hash,generation_status,created_at,generated_at,file_key
		FROM artifacts
		WHERE project_id=$1 AND generation_job_id=$2 AND file_format=$3
	`, projectID, jobID, format).Scan(
		&item.ID, &item.ProjectID, &reportID, &versionID, &storedJobID, &snapshotID,
		&storedFormat, &item.Filename, &item.MIMEType, &item.SizeBytes,
		&item.ContentHash, &item.Status, &item.CreatedAt, &item.GeneratedAt, &fileKey,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Artifact{}, "", ErrNotFound
	}
	if err != nil {
		return Artifact{}, "", fmt.Errorf("get report artifact by job and format: %w", err)
	}
	if reportID != nil { item.ReportID = *reportID }
	if versionID != nil { item.ReportVersionID = *versionID }
	if storedJobID != nil { item.GenerationJobID = *storedJobID }
	if snapshotID != nil { item.SnapshotID = *snapshotID }
	if storedFormat != nil { item.Format = Format(*storedFormat) }
	return item, fileKey, nil
}
