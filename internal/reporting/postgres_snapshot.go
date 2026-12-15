package reporting

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shihao101/guiche/internal/identity"
)

type reportSnapshotManifest struct {
	SchemaVersion    int       `json:"schema_version"`
	ProjectID        string    `json:"project_id"`
	EngagementID     *string   `json:"engagement_id,omitempty"`
	SourceProjectSeq int64     `json:"source_project_seq"`
	GeneratedAt      time.Time `json:"generated_at"`
	AssetIDs         []string  `json:"asset_ids"`
	FindingIDs       []string  `json:"finding_ids"`
	EvidenceIDs      []string  `json:"evidence_ids"`
	CoverageIDs      []string  `json:"coverage_ids"`
}

// captureReportSnapshot freezes all report inputs in one REPEATABLE READ
// transaction. Once inserted, the snapshot row is immutable by database trigger.
func (r *PostgresRepository) captureReportSnapshot(ctx context.Context, job GenerationJob) (ReportDocument, string, error) {
	var existingSnapshotID *string
	var existingDocument []byte
	err := r.pool.QueryRow(ctx, `
		SELECT snapshot_id::text, document_model
		FROM report_versions
		WHERE id=$1 AND project_id=$2
	`, job.ReportVersionID, job.ProjectID).Scan(&existingSnapshotID, &existingDocument)
	if err != nil {
		return ReportDocument{}, "", fmt.Errorf("load report version for snapshot: %w", err)
	}
	if existingSnapshotID != nil && len(existingDocument) > 0 {
		var document ReportDocument
		if err := json.Unmarshal(existingDocument, &document); err != nil {
			return ReportDocument{}, "", fmt.Errorf("decode committed report document: %w", err)
		}
		_, err := r.pool.Exec(ctx, `
			UPDATE report_generation_jobs
			SET status='RENDERING',stage='RENDERING',progress=65,
			    lease_expires_at=NOW()+INTERVAL '15 minutes',updated_at=NOW()
			WHERE id=$1 AND project_id=$2
		`, job.ID, job.ProjectID)
		return document, *existingSnapshotID, err
	}

	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return ReportDocument{}, "", fmt.Errorf("begin consistent report snapshot: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var snapshot ReportSnapshot
	var reportEngagementID *string
	var engagementName, engagementDescription, engagementStatus *string
	var authorizationID *string
	var domainsJSON []byte
	var engagementCreatedAt *time.Time
	err = tx.QueryRow(ctx, `
		SELECT
		    r.id::text,r.project_id::text,r.engagement_id::text,r.report_type,r.title,r.description,
		    r.language,r.status,r.current_version_id::text,r.created_by::text,r.created_at,r.updated_at,
		    p.id::text,p.name,p.description,p.status,p.created_at,p.event_sequence,
		    e.name,e.description,e.status,e.domains,e.authorization_id::text,e.created_at
		FROM report_generation_jobs j
		JOIN reports r ON r.id=j.report_id AND r.project_id=j.project_id
		JOIN projects p ON p.id=r.project_id
		LEFT JOIN engagements e ON e.id=r.engagement_id AND e.project_id=r.project_id
		WHERE j.id=$1 AND j.project_id=$2 AND p.status='ACTIVE' AND r.status='ACTIVE' AND r.deleted_at IS NULL
	`, job.ID, job.ProjectID).Scan(
		&snapshot.Report.ID, &snapshot.Report.ProjectID, &reportEngagementID, &snapshot.Report.ReportType,
		&snapshot.Report.Title, &snapshot.Report.Description, &snapshot.Report.Language, &snapshot.Report.Status,
		&snapshot.Report.CurrentVersionID, &snapshot.Report.CreatedBy, &snapshot.Report.CreatedAt, &snapshot.Report.UpdatedAt,
		&snapshot.Project.ID, &snapshot.Project.Name, &snapshot.Project.Description, &snapshot.Project.Status,
		&snapshot.Project.CreatedAt, &snapshot.SourceProjectSeq,
		&engagementName, &engagementDescription, &engagementStatus, &domainsJSON,
		&authorizationID, &engagementCreatedAt,
	)
	if err != nil {
		return ReportDocument{}, "", fmt.Errorf("load report and project snapshot metadata: %w", err)
	}
	snapshot.ID, err = identity.NewUUID()
	if err != nil {
		return ReportDocument{}, "", err
	}
	snapshot.GeneratedAt = time.Now().UTC()
	snapshot.ProjectID = job.ProjectID
	snapshot.EngagementID = reportEngagementID
	snapshot.Report.ProjectID = job.ProjectID
	snapshot.Report.EngagementID = reportEngagementID
	if reportEngagementID != nil {
		engagement := &EngagementSnapshot{ID: *reportEngagementID}
		if engagementName != nil { engagement.Name = *engagementName }
		if engagementDescription != nil { engagement.Description = *engagementDescription }
		if engagementStatus != nil { engagement.Status = *engagementStatus }
		if authorizationID != nil { engagement.AuthorizationID = *authorizationID }
		if engagementCreatedAt != nil { engagement.CreatedAt = *engagementCreatedAt }
		if len(domainsJSON) > 0 {
			if err := json.Unmarshal(domainsJSON, &engagement.Domains); err != nil {
				return ReportDocument{}, "", fmt.Errorf("decode engagement domains: %w", err)
			}
		}
		if engagement.Domains == nil { engagement.Domains = []string{} }
		snapshot.Engagement = engagement
	}

	snapshot.AuthorizationScope = make([]AuthorizationScopeSnapshot, 0)
	snapshot.Assets = make([]AssetSnapshot, 0)
	snapshot.Findings = make([]FindingSnapshot, 0)
	snapshot.Evidence = make([]EvidenceSnapshot, 0)
	snapshot.Coverage = make([]CoverageSnapshot, 0)
	snapshot.TaskSummary = make([]TaskStatusCount, 0)

	if authorizationID != nil {
		rows, queryErr := tx.Query(ctx, `
			SELECT target_type,target_value,scope_action
			FROM authorization_scopes
			WHERE project_id=$1 AND authorization_id=$2
			ORDER BY target_type,target_value,scope_action
		`, job.ProjectID, *authorizationID)
		if queryErr != nil { return ReportDocument{}, "", queryErr }
		for rows.Next() {
			var item AuthorizationScopeSnapshot
			if err := rows.Scan(&item.TargetType, &item.TargetValue, &item.Action); err != nil {
				rows.Close(); return ReportDocument{}, "", err
			}
			snapshot.AuthorizationScope = append(snapshot.AuthorizationScope, item)
		}
		rows.Close()
		if err := rows.Err(); err != nil { return ReportDocument{}, "", err }
	}

	assetRows, err := tx.Query(ctx, `
		SELECT id::text,asset_type,domain,name,identifier,authorization_status,criticality,status
		FROM assets
		WHERE project_id=$1 AND ($2::uuid IS NULL OR engagement_id IS NULL OR engagement_id=$2)
		ORDER BY id
	`, job.ProjectID, reportEngagementID)
	if err != nil { return ReportDocument{}, "", fmt.Errorf("snapshot assets: %w", err) }
	for assetRows.Next() {
		var item AssetSnapshot
		if err := assetRows.Scan(&item.ID,&item.AssetType,&item.Domain,&item.Name,&item.Identifier,
			&item.AuthorizationStatus,&item.Criticality,&item.Status); err != nil {
			assetRows.Close(); return ReportDocument{}, "", err
		}
		snapshot.Assets = append(snapshot.Assets,item)
	}
	assetRows.Close()
	if err := assetRows.Err(); err != nil { return ReportDocument{}, "", err }

	findingRows, err := tx.Query(ctx, `
		SELECT id::text,title,description,domain,vulnerability_category,COALESCE(cwe_id,''),
		       severity,confidence,status,affected_assets,reasoning,impact,remediation,created_at
		FROM findings
		WHERE project_id=$1 AND ($2::uuid IS NULL OR engagement_id IS NULL OR engagement_id=$2)
		ORDER BY id
	`, job.ProjectID, reportEngagementID)
	if err != nil { return ReportDocument{}, "", fmt.Errorf("snapshot findings: %w", err) }
	findingIndex := make(map[string]int)
	for findingRows.Next() {
		var item FindingSnapshot
		var affected []byte
		if err := findingRows.Scan(&item.ID,&item.Title,&item.Description,&item.Domain,&item.Category,&item.CWEID,
			&item.Severity,&item.Confidence,&item.Status,&affected,&item.Reasoning,&item.Impact,&item.Remediation,&item.CreatedAt); err != nil {
			findingRows.Close(); return ReportDocument{}, "", err
		}
		if err := json.Unmarshal(affected,&item.AffectedAssets); err != nil {
			findingRows.Close(); return ReportDocument{}, "", err
		}
		if item.AffectedAssets == nil { item.AffectedAssets = []string{} }
		item.Evidence = make([]EvidenceSnapshot,0)
		findingIndex[item.ID] = len(snapshot.Findings)
		snapshot.Findings = append(snapshot.Findings,item)
	}
	findingRows.Close()
	if err := findingRows.Err(); err != nil { return ReportDocument{}, "", err }

	evidenceRows, err := tx.Query(ctx, `
		SELECT id::text,title,source_type,content_type,content_hash,size_bytes,integrity_state,redaction_state,collected_at
		FROM evidence
		WHERE project_id=$1 AND ($2::uuid IS NULL OR engagement_id IS NULL OR engagement_id=$2)
		ORDER BY id
	`, job.ProjectID, reportEngagementID)
	if err != nil { return ReportDocument{}, "", fmt.Errorf("snapshot Evidence index: %w", err) }
	for evidenceRows.Next() {
		var item EvidenceSnapshot
		if err := evidenceRows.Scan(&item.ID,&item.Title,&item.SourceType,&item.ContentType,&item.ContentHash,
			&item.SizeBytes,&item.IntegrityState,&item.RedactionState,&item.CollectedAt); err != nil {
			evidenceRows.Close(); return ReportDocument{}, "", err
		}
		snapshot.Evidence = append(snapshot.Evidence,item)
	}
	evidenceRows.Close()
	if err := evidenceRows.Err(); err != nil { return ReportDocument{}, "", err }

	linkedRows, err := tx.Query(ctx, `
		SELECT f.id::text,e.id::text,e.title,e.source_type,e.content_type,e.content_hash,e.size_bytes,
		       e.integrity_state,e.redaction_state,e.collected_at
		FROM finding_evidence link
		JOIN findings f ON f.id=link.finding_id AND f.project_id=link.project_id
		JOIN evidence e ON e.id=link.evidence_id AND e.project_id=link.project_id
		WHERE link.project_id=$1 AND ($2::uuid IS NULL OR f.engagement_id IS NULL OR f.engagement_id=$2)
		ORDER BY f.id,e.id
	`, job.ProjectID, reportEngagementID)
	if err != nil { return ReportDocument{}, "", fmt.Errorf("snapshot Finding Evidence relations: %w", err) }
	for linkedRows.Next() {
		var findingID string
		var item EvidenceSnapshot
		if err := linkedRows.Scan(&findingID,&item.ID,&item.Title,&item.SourceType,&item.ContentType,&item.ContentHash,
			&item.SizeBytes,&item.IntegrityState,&item.RedactionState,&item.CollectedAt); err != nil {
			linkedRows.Close(); return ReportDocument{}, "", err
		}
		if index, ok := findingIndex[findingID]; ok {
			snapshot.Findings[index].Evidence = append(snapshot.Findings[index].Evidence,item)
		}
	}
	linkedRows.Close()
	if err := linkedRows.Err(); err != nil { return ReportDocument{}, "", err }

	coverageRows, err := tx.Query(ctx, `
		SELECT id::text,domain,category,test_dimension,description,priority,status,
		       COALESCE(applicability_reason,''),COALESCE(blocker_reason,''),last_assessed_at
		FROM coverage_items
		WHERE project_id=$1 AND ($2::uuid IS NULL OR engagement_id=$2)
		ORDER BY id
	`, job.ProjectID, reportEngagementID)
	if err != nil { return ReportDocument{}, "", fmt.Errorf("snapshot Coverage: %w", err) }
	for coverageRows.Next() {
		var item CoverageSnapshot
		if err := coverageRows.Scan(&item.ID,&item.Domain,&item.Category,&item.TestDimension,&item.Description,
			&item.Priority,&item.Status,&item.ApplicabilityReason,&item.BlockerReason,&item.LastAssessedAt); err != nil {
			coverageRows.Close(); return ReportDocument{}, "", err
		}
		snapshot.Coverage = append(snapshot.Coverage,item)
	}
	coverageRows.Close()
	if err := coverageRows.Err(); err != nil { return ReportDocument{}, "", err }

	taskRows, err := tx.Query(ctx, `
		SELECT status,COUNT(*)
		FROM tasks
		WHERE project_id=$1 AND ($2::uuid IS NULL OR engagement_id=$2)
		GROUP BY status ORDER BY status
	`, job.ProjectID, reportEngagementID)
	if err != nil { return ReportDocument{}, "", fmt.Errorf("snapshot Task summary: %w", err) }
	for taskRows.Next() {
		var item TaskStatusCount
		if err := taskRows.Scan(&item.Status,&item.Count); err != nil {
			taskRows.Close(); return ReportDocument{}, "", err
		}
		snapshot.TaskSummary = append(snapshot.TaskSummary,item)
	}
	taskRows.Close()
	if err := taskRows.Err(); err != nil { return ReportDocument{}, "", err }

	sortSnapshot(&snapshot)
	manifest := reportSnapshotManifest{
		SchemaVersion:1,ProjectID:job.ProjectID,EngagementID:reportEngagementID,
		SourceProjectSeq:snapshot.SourceProjectSeq,GeneratedAt:snapshot.GeneratedAt,
		AssetIDs:make([]string,0,len(snapshot.Assets)),FindingIDs:make([]string,0,len(snapshot.Findings)),
		EvidenceIDs:make([]string,0,len(snapshot.Evidence)),CoverageIDs:make([]string,0,len(snapshot.Coverage)),
	}
	for _, item := range snapshot.Assets { manifest.AssetIDs=append(manifest.AssetIDs,item.ID) }
	for _, item := range snapshot.Findings { manifest.FindingIDs=append(manifest.FindingIDs,item.ID) }
	for _, item := range snapshot.Evidence { manifest.EvidenceIDs=append(manifest.EvidenceIDs,item.ID) }
	for _, item := range snapshot.Coverage { manifest.CoverageIDs=append(manifest.CoverageIDs,item.ID) }
	payload,err:=json.Marshal(snapshot);if err!=nil{return ReportDocument{},"",err}
	manifestJSON,err:=json.Marshal(manifest);if err!=nil{return ReportDocument{},"",err}
	payloadHash:=sha256.Sum256(payload);manifestHash:=sha256.Sum256(manifestJSON)
	_,err=tx.Exec(ctx,`
		INSERT INTO report_snapshots(id,project_id,engagement_id,snapshot_type,schema_version,source_project_seq,
			source_manifest,snapshot_payload,content_hash)
		VALUES($1,$2,$3,$4,1,$5,$6::jsonb,$7::jsonb,$8)
	`,snapshot.ID,job.ProjectID,reportEngagementID,string(snapshot.Report.ReportType),snapshot.SourceProjectSeq,
		manifestJSON,payload,hex.EncodeToString(payloadHash[:]))
	if err!=nil{return ReportDocument{},"",fmt.Errorf("persist immutable report snapshot: %w",err)}
	document:=BuildDocument(snapshot)
	documentJSON,err:=json.Marshal(document);if err!=nil{return ReportDocument{},"",err}
	documentHash:=sha256.Sum256(documentJSON)
	_,err=tx.Exec(ctx,`
		UPDATE report_versions
		SET snapshot_id=$3,document_model=$4::jsonb,content_hash=$5,source_manifest_hash=$6,status='GENERATING'
		WHERE id=$1 AND project_id=$2 AND status IN ('QUEUED','GENERATING')
	`,job.ReportVersionID,job.ProjectID,snapshot.ID,documentJSON,hex.EncodeToString(documentHash[:]),hex.EncodeToString(manifestHash[:]))
	if err!=nil{return ReportDocument{},"",fmt.Errorf("attach immutable snapshot to report version: %w",err)}
	_,err=tx.Exec(ctx,`
		UPDATE report_generation_jobs SET status='RENDERING',stage='RENDERING',progress=65,
			lease_expires_at=NOW()+INTERVAL '15 minutes',updated_at=NOW()
		WHERE id=$1 AND project_id=$2 AND worker_id IS NOT NULL
	`,job.ID,job.ProjectID)
	if err!=nil{return ReportDocument{},"",fmt.Errorf("advance report generation stage: %w",err)}
	if err:=tx.Commit(ctx);err!=nil{return ReportDocument{},"",fmt.Errorf("commit report snapshot: %w",err)}
	return document,snapshot.ID,nil
}
