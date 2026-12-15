package reporting

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/identity"
	"github.com/shihao101/guiche/internal/project"
)

var (
	ErrNotFound = errors.New("report resource not found")
	ErrInvalidInput = errors.New("invalid report input")
	ErrUnsupportedFormat = errors.New("report format is not supported by this build")
	ErrArtifactNotReady = errors.New("report artifact is not ready")
	ErrArtifactIntegrity = errors.New("report artifact integrity check failed")
	ErrIdempotencyConflict = errors.New("idempotency key was already used for a different report request")
)

type PostgresRepository struct { pool *pgxpool.Pool }

func NewPostgresRepository(pool *pgxpool.Pool) (*PostgresRepository, error) {
	if pool == nil { return nil, errors.New("reporting PostgreSQL pool is required") }
	return &PostgresRepository{pool: pool}, nil
}

func (r *PostgresRepository) CreateReport(ctx context.Context, projectID, userID string, input CreateReportInput) (Report, error) {
	id, err := identity.NewUUID()
	if err != nil { return Report{}, err }
	language := strings.TrimSpace(input.Language)
	if language == "" { language = "zh-CN" }
	var engagementID any
	if input.EngagementID != nil && strings.TrimSpace(*input.EngagementID) != "" { engagementID = *input.EngagementID }
	_, err = r.pool.Exec(ctx, `
		INSERT INTO reports (id, project_id, engagement_id, report_type, title, description, language, status, created_by)
		SELECT $1, p.id, $4, $5, $6, $7, $8, 'ACTIVE', $3
		FROM projects p
		WHERE p.id = $2 AND p.status = 'ACTIVE'
		  AND ($4::uuid IS NULL OR EXISTS (
			SELECT 1 FROM engagements e
			WHERE e.id = $4 AND e.project_id = p.id
		  ))
	`, id, projectID, userID, engagementID, input.ReportType, strings.TrimSpace(input.Title), strings.TrimSpace(input.Description), language)
	if err != nil { return Report{}, fmt.Errorf("create report: %w", err) }
	return r.GetReport(ctx, projectID, id)
}

func (r *PostgresRepository) ListReports(ctx context.Context, projectID string) ([]Report, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id::text, project_id::text, engagement_id::text, report_type, title, description,
		       language, status, current_version_id::text, created_by::text, created_at, updated_at
		FROM reports
		WHERE project_id=$1 AND deleted_at IS NULL
		ORDER BY updated_at DESC, id
		LIMIT 200
	`, projectID)
	if err != nil { return nil, fmt.Errorf("list project reports: %w", err) }
	defer rows.Close()
	items := make([]Report, 0)
	for rows.Next() {
		item, scanErr := scanReport(rows)
		if scanErr != nil { return nil, scanErr }
		items = append(items, item)
	}
	if err := rows.Err(); err != nil { return nil, fmt.Errorf("iterate project reports: %w", err) }
	return items, nil
}

func (r *PostgresRepository) GetReport(ctx context.Context, projectID, reportID string) (Report, error) {
	item, err := scanReport(r.pool.QueryRow(ctx, `
		SELECT id::text, project_id::text, engagement_id::text, report_type, title, description,
		       language, status, current_version_id::text, created_by::text, created_at, updated_at
		FROM reports
		WHERE project_id=$1 AND id=$2 AND deleted_at IS NULL
	`, projectID, reportID))
	if errors.Is(err, pgx.ErrNoRows) { return Report{}, ErrNotFound }
	if err != nil { return Report{}, fmt.Errorf("get project report: %w", err) }
	return item, nil
}

func scanReport(row interface{ Scan(...any) error }) (Report, error) {
	var item Report
	var engagementID, currentVersionID *string
	if err := row.Scan(&item.ID, &item.ProjectID, &engagementID, &item.ReportType, &item.Title,
		&item.Description, &item.Language, &item.Status, &currentVersionID, &item.CreatedBy,
		&item.CreatedAt, &item.UpdatedAt); err != nil { return Report{}, err }
	item.EngagementID, item.CurrentVersionID = engagementID, currentVersionID
	return item, nil
}

func (r *PostgresRepository) CreateGenerationJob(ctx context.Context, projectID, reportID, userID string, input GenerateInput) (GenerationJob, error) {
	formatsJSON, err := json.Marshal(input.Formats)
	if err != nil { return GenerationJob{}, err }
	tx, err := r.pool.Begin(ctx)
	if err != nil { return GenerationJob{}, fmt.Errorf("begin report generation request: %w", err) }
	defer func() { _ = tx.Rollback(context.Background()) }()
	// Serialize duplicate submissions for this project/key before checking the
	// idempotency record. Concurrent requests therefore cannot create two versions.
	if _, err := tx.Exec(ctx, `
		SELECT pg_advisory_xact_lock(hashtextextended($1 || ':' || $2, 0))
	`, projectID, input.IdempotencyKey); err != nil {
		return GenerationJob{}, fmt.Errorf("lock report generation idempotency key: %w", err)
	}
	var existingID, existingReportID, existingUserID, existingChangeSummary string
	var existingFormatsJSON []byte
	err = tx.QueryRow(ctx, `
		SELECT job.id::text, job.report_id::text, job.created_by::text,
		       job.formats, version.change_summary
		FROM report_generation_jobs job
		JOIN report_versions version
		  ON version.id=job.report_version_id AND version.project_id=job.project_id
		WHERE job.project_id=$1 AND job.idempotency_key=$2
	`, projectID, input.IdempotencyKey).Scan(
		&existingID, &existingReportID, &existingUserID, &existingFormatsJSON, &existingChangeSummary,
	)
	if err == nil {
		var existingFormats []Format
		if err := json.Unmarshal(existingFormatsJSON, &existingFormats); err != nil {
			return GenerationJob{}, fmt.Errorf("decode existing idempotency formats: %w", err)
		}
		if existingReportID != reportID || existingUserID != userID ||
			!sameFormats(existingFormats, input.Formats) ||
			strings.TrimSpace(existingChangeSummary) != strings.TrimSpace(input.ChangeSummary) {
			return GenerationJob{}, ErrIdempotencyConflict
		}
		if err := tx.Commit(ctx); err != nil { return GenerationJob{}, err }
		return r.GetGenerationJob(ctx, projectID, existingID)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return GenerationJob{}, fmt.Errorf("check report generation idempotency: %w", err)
	}
	var reportStatus string
	if err := tx.QueryRow(ctx, `
		SELECT status FROM reports WHERE id=$1 AND project_id=$2 AND deleted_at IS NULL FOR UPDATE
	`, reportID, projectID).Scan(&reportStatus); errors.Is(err, pgx.ErrNoRows) {
		return GenerationJob{}, ErrNotFound
	} else if err != nil { return GenerationJob{}, fmt.Errorf("lock report for generation: %w", err) }
	if reportStatus != "ACTIVE" { return GenerationJob{}, ErrInvalidInput }
	var versionNumber int
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(MAX(version_number),0)+1 FROM report_versions
		WHERE report_id=$1 AND project_id=$2
	`, reportID, projectID).Scan(&versionNumber); err != nil {
		return GenerationJob{}, fmt.Errorf("allocate report version: %w", err)
	}
	versionID, err := identity.NewUUID()
	if err != nil { return GenerationJob{}, err }
	jobID, err := identity.NewUUID()
	if err != nil { return GenerationJob{}, err }
	_, err = tx.Exec(ctx, `
		INSERT INTO report_versions (id,project_id,report_id,version_number,status,created_by,change_summary)
		VALUES ($1,$2,$3,$4,'QUEUED',$5,$6)
	`, versionID, projectID, reportID, versionNumber, userID, strings.TrimSpace(input.ChangeSummary))
	if err != nil { return GenerationJob{}, fmt.Errorf("create report version: %w", err) }
	_, err = tx.Exec(ctx, `
		INSERT INTO report_generation_jobs (
			id,project_id,report_id,report_version_id,status,stage,progress,formats,idempotency_key,created_by
		) VALUES ($1,$2,$3,$4,'QUEUED','QUEUED',0,$5::jsonb,$6,$7)
	`, jobID, projectID, reportID, versionID, formatsJSON, input.IdempotencyKey, userID)
	if err != nil { return GenerationJob{}, fmt.Errorf("queue report generation: %w", err) }
	if err := appendReportEvent(ctx, tx, projectID, nil, "REPORT_GENERATION_QUEUED",
		"报告生成任务已排队。", map[string]any{"report_id":reportID,"report_version_id":versionID,"job_id":jobID,"formats":input.Formats}); err != nil {
		return GenerationJob{}, err
	}
	if err := tx.Commit(ctx); err != nil { return GenerationJob{}, fmt.Errorf("commit report generation request: %w", err) }
	return r.GetGenerationJob(ctx, projectID, jobID)
}


func sameFormats(left, right []Format) bool {
	if len(left) != len(right) { return false }
	for index := range left {
		if left[index] != right[index] { return false }
	}
	return true
}

func (r *PostgresRepository) GetGenerationJob(ctx context.Context, projectID, jobID string) (GenerationJob, error) {
	var item GenerationJob
	var formatsJSON []byte
	var startedAt, completedAt *time.Time
	var lastErrorCode, lastErrorMessage *string
	err := r.pool.QueryRow(ctx, `
		SELECT id::text,project_id::text,report_id::text,report_version_id::text,status,stage,progress,
		       formats,attempt_count,last_error_code,last_error_message,created_at,started_at,completed_at
		FROM report_generation_jobs WHERE project_id=$1 AND id=$2
	`, projectID, jobID).Scan(&item.ID,&item.ProjectID,&item.ReportID,&item.ReportVersionID,&item.Status,&item.Stage,
		&item.Progress,&formatsJSON,&item.AttemptCount,&lastErrorCode,&lastErrorMessage,&item.CreatedAt,&startedAt,&completedAt)
	if errors.Is(err,pgx.ErrNoRows) { return GenerationJob{},ErrNotFound }
	if err != nil { return GenerationJob{},fmt.Errorf("get report generation job: %w",err) }
	if err:=json.Unmarshal(formatsJSON,&item.Formats);err!=nil{return GenerationJob{},fmt.Errorf("decode report formats: %w",err)}
	item.StartedAt, item.CompletedAt = startedAt, completedAt
	if lastErrorCode!=nil{item.LastErrorCode=*lastErrorCode}
	if lastErrorMessage!=nil{item.LastError=*lastErrorMessage}
	return item,nil
}

func (r *PostgresRepository) ListVersions(ctx context.Context, projectID, reportID string) ([]ReportVersion,error) {
	rows,err:=r.pool.Query(ctx,`
		SELECT id::text,report_id::text,project_id::text,version_number,snapshot_id::text,status,
		       COALESCE(content_hash,''),COALESCE(source_manifest_hash,''),format_status,
		       created_at,completed_at,change_summary
		FROM report_versions WHERE project_id=$1 AND report_id=$2
		ORDER BY version_number DESC
		LIMIT 100
	`,projectID,reportID)
	if err!=nil{return nil,fmt.Errorf("list report versions: %w",err)}
	defer rows.Close()
	items:=make([]ReportVersion,0)
	for rows.Next(){
		var item ReportVersion
		var snapshotID *string
		var formatJSON []byte
		if err:=rows.Scan(&item.ID,&item.ReportID,&item.ProjectID,&item.VersionNumber,&snapshotID,&item.Status,&item.ContentHash,
			&item.SourceManifestHash,&formatJSON,&item.CreatedAt,&item.CompletedAt,&item.ChangeSummary);err!=nil{return nil,err}
			item.SnapshotID=snapshotID
			item.FormatStatus=make(map[Format]string)
			if err:=json.Unmarshal(formatJSON,&item.FormatStatus);err!=nil{return nil,fmt.Errorf("decode report version format states: %w",err)}
		items=append(items,item)
	}
	if err:=rows.Err();err!=nil{return nil,err}
	return items,nil
}

func (r *PostgresRepository) ListArtifacts(ctx context.Context, projectID string, reportVersionID string) ([]Artifact,error) {
	rows,err:=r.pool.Query(ctx,`
		SELECT id::text,project_id::text,COALESCE(report_id::text,''),COALESCE(report_version_id::text,''),
		       COALESCE(generation_job_id::text,''),COALESCE(snapshot_id::text,''),COALESCE(file_format,''),
		       filename,mime_type,size_bytes,content_hash,generation_status,created_at,generated_at
		FROM artifacts
		WHERE project_id=$1 AND artifact_type='REPORT'
		  AND ($2='' OR report_version_id=$2::uuid)
		ORDER BY created_at DESC,id
		LIMIT 500
	`,projectID,reportVersionID)
	if err!=nil{return nil,fmt.Errorf("list report artifacts: %w",err)}
	defer rows.Close()
	items:=make([]Artifact,0)
	for rows.Next(){
		item,scanErr:=scanArtifact(rows)
		if scanErr!=nil{return nil,scanErr}
		items=append(items,item)
	}
	if err:=rows.Err();err!=nil{return nil,err}
	return items,nil
}

func (r *PostgresRepository) GetArtifact(ctx context.Context, projectID, artifactID string) (Artifact,string,error) {
	var item Artifact
	var reportID,versionID,jobID,snapshotID,format *string
	var fileKey string
	err:=r.pool.QueryRow(ctx,`
		SELECT id::text,project_id::text,report_id::text,report_version_id::text,generation_job_id::text,
		       snapshot_id::text,file_format,filename,mime_type,size_bytes,content_hash,generation_status,
		       created_at,generated_at,file_key
		FROM artifacts WHERE project_id=$1 AND id=$2
	`,projectID,artifactID).Scan(&item.ID,&item.ProjectID,&reportID,&versionID,&jobID,&snapshotID,&format,&item.Filename,
		&item.MIMEType,&item.SizeBytes,&item.ContentHash,&item.Status,&item.CreatedAt,&item.GeneratedAt,&fileKey)
	if errors.Is(err,pgx.ErrNoRows){return Artifact{},"",ErrNotFound}
	if err!=nil{return Artifact{},"",fmt.Errorf("get report artifact: %w",err)}
	if reportID!=nil{item.ReportID=*reportID};if versionID!=nil{item.ReportVersionID=*versionID}
	if jobID!=nil{item.GenerationJobID=*jobID};if snapshotID!=nil{item.SnapshotID=*snapshotID}
	if format!=nil{item.Format=Format(*format)}
	return item,fileKey,nil
}

func scanArtifact(row interface{Scan(...any)error})(Artifact,error){
	var item Artifact
	var reportID,versionID,jobID,snapshotID,format *string
	if err:=row.Scan(&item.ID,&item.ProjectID,&reportID,&versionID,&jobID,&snapshotID,&format,&item.Filename,
		&item.MIMEType,&item.SizeBytes,&item.ContentHash,&item.Status,&item.CreatedAt,&item.GeneratedAt);err!=nil{return Artifact{},err}
	if reportID!=nil{item.ReportID=*reportID};if versionID!=nil{item.ReportVersionID=*versionID}
	if jobID!=nil{item.GenerationJobID=*jobID};if snapshotID!=nil{item.SnapshotID=*snapshotID}
	if format!=nil{item.Format=Format(*format)}
	return item,nil
}

func (r *PostgresRepository) projectStorageIdentity(ctx context.Context,projectID string)(project.StorageIdentity,error){
	var item project.StorageIdentity
	var device,inode int64
	err:=r.pool.QueryRow(ctx,`
		SELECT location.root_path,location.root_device,location.root_inode
		FROM project_storage_locations location
		JOIN projects p ON p.id=location.project_id
		WHERE location.project_id=$1 AND p.status='ACTIVE'
	`,projectID).Scan(&item.RootPath,&device,&inode)
	if errors.Is(err,pgx.ErrNoRows){return project.StorageIdentity{},ErrNotFound}
	if err!=nil{return project.StorageIdentity{},fmt.Errorf("load project storage identity: %w",err)}
	if device<0||inode<=0{return project.StorageIdentity{},project.ErrInvalidStoragePath}
	item.Device,item.Inode=uint64(device),uint64(inode)
	return item,nil
}

func appendReportEvent(ctx context.Context,tx pgx.Tx,projectID string,engagementID *string,eventType,summary string,detail map[string]any)error{
	sequence,err:=identity.NewUUID();if err!=nil{return err}
	var next int64
	if err:=tx.QueryRow(ctx,`UPDATE projects SET event_sequence=event_sequence+1,updated_at=NOW() WHERE id=$1 AND status='ACTIVE' RETURNING event_sequence`,projectID).Scan(&next);err!=nil{return fmt.Errorf("allocate report activity sequence: %w",err)}
	payload,err:=json.Marshal(detail);if err!=nil{return err}
	_,err=tx.Exec(ctx,`
		INSERT INTO activity_events(id,project_id,engagement_id,sequence_no,event_type,severity,summary,detail,occurred_at)
		VALUES($1,$2,$3,$4,$5,'INFO',$6,$7::jsonb,NOW())
	`,sequence,projectID,engagementID,next,eventType,summary,payload)
	if err!=nil{return fmt.Errorf("append report activity event: %w",err)}
	return nil
}
