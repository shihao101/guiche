package reporting

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
)

type Worker struct {
	repository *PostgresRepository
	service *Service
	workerID string
	pollInterval time.Duration
	leaseDuration time.Duration
	logger *slog.Logger
	narrativeGateway NarrativeModelGateway
}

func NewWorker(service *Service, workerID string, pollInterval time.Duration, logger *slog.Logger) (*Worker, error) {
	if service == nil || service.repository == nil || workerID == "" { return nil, errors.New("report service and worker identity are required") }
	if pollInterval <= 0 { pollInterval = time.Second }
	if logger == nil { logger = slog.Default() }
	return &Worker{repository:service.repository, service:service, workerID:workerID, pollInterval:pollInterval, leaseDuration:15*time.Minute, logger:logger}, nil
}

func (w *Worker) SetNarrativeGateway(gateway NarrativeModelGateway) {
	w.narrativeGateway = gateway
}
func (w *Worker) Run(ctx context.Context) error {
	ticker:=time.NewTicker(w.pollInterval); defer ticker.Stop()
	for {
		worked,err:=w.RunOnce(ctx)
		if err!=nil && !errors.Is(err,context.Canceled) {
			w.logger.ErrorContext(ctx,"report generation iteration failed",slog.String("worker_id",w.workerID),slog.Any("error",err))
		}
		if worked { continue }
		select { case <-ctx.Done(): return ctx.Err(); case <-ticker.C: }
	}
}

func (w *Worker) RunOnce(ctx context.Context)(bool,error) {
	job,err:=w.repository.claimNextGenerationJob(ctx,w.workerID,w.leaseDuration)
	if err!=nil{return false,err}
	if job==nil{return false,nil}
	w.logger.InfoContext(ctx,"report generation job claimed",slog.String("job_id",job.ID),slog.String("report_id",job.ReportID))
	if err:=w.process(ctx,*job);err!=nil{
		_ = w.repository.failGenerationJob(context.Background(),*job,"REPORT_GENERATION_FAILED",err.Error())
		return true,err
	}
	return true,nil
}

func (w *Worker) process(ctx context.Context,job GenerationJob)error {
	document,snapshotID,err:=w.repository.captureReportSnapshot(ctx,job)
	if err!=nil{return err}
	narrative, narrativeErr := generateReportNarrative(ctx, w.narrativeGateway, job.ProjectID, document)
	if narrativeErr != nil {
		w.logger.WarnContext(ctx, "AI report narrative unavailable; keeping source-grounded static report",
			slog.String("report_id", job.ReportID), slog.Any("error", narrativeErr))
		document.Narrative = ReportNarrative{Status: "UNAVAILABLE", StatusMessage: "AI 叙述未完成；报告保留静态快照与来源索引。"}
	} else {
		document.Narrative = narrative
		if narrative.Status != "GENERATED" {
			w.logger.InfoContext(ctx, "report generated without AI narrative",
				slog.String("report_id", job.ReportID), slog.String("narrative_status", narrative.Status))
		} else {
			w.logger.InfoContext(ctx, "evidence-constrained AI report narrative generated",
				slog.String("report_id", job.ReportID), slog.String("model_id", narrative.ModelID),
				slog.String("invocation_id", narrative.InvocationID))
		}
	}
	statuses:=make(map[Format]string,len(job.Formats))
	var firstError error
	for _,format:=range job.Formats {
		rendered,renderErr:=Render(document,format)
		if renderErr!=nil { statuses[format]="FAILED"; if firstError==nil{firstError=renderErr}; continue }
		if _,storeErr:=w.persistRenderedArtifact(ctx,job,snapshotID,rendered);storeErr!=nil{
			statuses[format]="FAILED";if firstError==nil{firstError=storeErr};continue
		}
		statuses[format]="COMPLETED"
	}
	completed:=0;for _,status:=range statuses{if status=="COMPLETED"{completed++}}
	if completed==0 { if firstError==nil{firstError=errors.New("no report format could be rendered")};return firstError }
	return w.repository.completeGenerationJob(ctx,job,statuses,firstError)
}

func (r *PostgresRepository) claimNextGenerationJob(ctx context.Context,workerID string,lease time.Duration)(*GenerationJob,error) {
	tx,err:=r.pool.Begin(ctx);if err!=nil{return nil,fmt.Errorf("begin report job claim: %w",err)}
	defer func(){_ = tx.Rollback(context.Background())}()
	var id string
	err=tx.QueryRow(ctx,`
		SELECT id::text FROM report_generation_jobs
		WHERE status='QUEUED'
		   OR (status IN ('SNAPSHOTTING','COMPOSING','VALIDATING','RENDERING','STORING')
		       AND (lease_expires_at IS NULL OR lease_expires_at<NOW()))
		ORDER BY created_at,id
		LIMIT 1
		FOR UPDATE SKIP LOCKED
	`).Scan(&id)
	if errors.Is(err,pgx.ErrNoRows){return nil,nil}
	if err!=nil{return nil,fmt.Errorf("select report generation job: %w",err)}
	_,err=tx.Exec(ctx,`
		UPDATE report_generation_jobs
		SET status='SNAPSHOTTING',stage='SNAPSHOTTING',worker_id=$2,
		    attempt_count=attempt_count+1,started_at=COALESCE(started_at,NOW()),
		    lease_expires_at=NOW()+($3::bigint*INTERVAL '1 second'),updated_at=NOW()
		WHERE id=$1
	`,id,workerID,int64(lease.Seconds()))
	if err!=nil{return nil,fmt.Errorf("lease report generation job: %w",err)}
	job,err:=scanGenerationJob(tx.QueryRow(ctx,`
		SELECT id::text,project_id::text,report_id::text,report_version_id::text,status,stage,progress,
		       formats,attempt_count,last_error_code,last_error_message,created_at,started_at,completed_at
		FROM report_generation_jobs WHERE id=$1
	`,id))
	if err!=nil{return nil,err}
	if err:=tx.Commit(ctx);err!=nil{return nil,fmt.Errorf("commit report job lease: %w",err)}
	return &job,nil
}

func scanGenerationJob(row interface{Scan(...any)error})(GenerationJob,error) {
	var item GenerationJob
	var raw []byte
	var started,completed *time.Time
	var code,message *string
	if err:=row.Scan(&item.ID,&item.ProjectID,&item.ReportID,&item.ReportVersionID,&item.Status,&item.Stage,
		&item.Progress,&raw,&item.AttemptCount,&code,&message,&item.CreatedAt,&started,&completed);err!=nil{return GenerationJob{},err}
	if err:=json.Unmarshal(raw,&item.Formats);err!=nil{return GenerationJob{},err}
	item.StartedAt,item.CompletedAt=started,completed
	if code!=nil{item.LastErrorCode=*code};if message!=nil{item.LastError=*message}
	return item,nil
}

func (r *PostgresRepository) completeGenerationJob(ctx context.Context,job GenerationJob,statuses map[Format]string,firstError error)error {
	formatJSON,err:=json.Marshal(statuses);if err!=nil{return err}
	completed:=0;for _,status:=range statuses{if status=="COMPLETED"{completed++}}
	versionStatus:="COMPLETED";errorMessage:=""
	if completed<len(statuses){versionStatus="PARTIAL";if firstError!=nil{errorMessage=firstError.Error()}}
	tx,err:=r.pool.Begin(ctx);if err!=nil{return err}
	defer func(){_ = tx.Rollback(context.Background())}()
	_,err=tx.Exec(ctx,`
		UPDATE report_versions SET status=$3,format_status=$4::jsonb,completed_at=NOW()
		WHERE id=$1 AND project_id=$2
	`,job.ReportVersionID,job.ProjectID,versionStatus,formatJSON)
	if err!=nil{return fmt.Errorf("finalize report version: %w",err)}
	_,err=tx.Exec(ctx,`
		UPDATE reports SET current_version_id=$3,updated_at=NOW()
		WHERE id=$1 AND project_id=$2
	`,job.ReportID,job.ProjectID,job.ReportVersionID)
	if err!=nil{return fmt.Errorf("set current report version: %w",err)}
	_,err=tx.Exec(ctx,`
		UPDATE report_generation_jobs
		SET status='COMPLETED',stage='COMPLETED',progress=100,completed_at=NOW(),
		    lease_expires_at=NULL,
		    last_error_code=CASE WHEN $3='' THEN NULL ELSE 'PARTIAL_FORMAT_FAILURE' END,
		    last_error_message=NULLIF($3,''),updated_at=NOW()
		WHERE id=$1 AND project_id=$2
	`,job.ID,job.ProjectID,errorMessage)
	if err!=nil{return fmt.Errorf("complete report generation job: %w",err)}
	var engagementID *string
	_ = tx.QueryRow(ctx,"SELECT engagement_id::text FROM reports WHERE id=$1 AND project_id=$2",job.ReportID,job.ProjectID).Scan(&engagementID)
	if err:=appendReportEvent(ctx,tx,job.ProjectID,engagementID,"REPORT_GENERATION_COMPLETED",
		"报告文件已生成并完成完整性登记。",map[string]any{"report_id":job.ReportID,"report_version_id":job.ReportVersionID,
			"job_id":job.ID,"version_status":versionStatus,"formats":statuses});err!=nil{return err}
	if err:=tx.Commit(ctx);err!=nil{return fmt.Errorf("commit report generation completion: %w",err)}
	return nil
}

func (r *PostgresRepository) failGenerationJob(ctx context.Context,job GenerationJob,code,message string)error {
	if len(message)>2000{message=message[:2000]}
	tx,err:=r.pool.Begin(ctx);if err!=nil{return err}
	defer func(){_ = tx.Rollback(context.Background())}()
	_,err=tx.Exec(ctx,`
		UPDATE report_generation_jobs SET status='FAILED',stage='FAILED',last_error_code=$3,
		    last_error_message=$4,completed_at=NOW(),lease_expires_at=NULL,updated_at=NOW()
		WHERE id=$1 AND project_id=$2
	`,job.ID,job.ProjectID,code,message)
	if err!=nil{return err}
	_,err=tx.Exec(ctx,`
		UPDATE report_versions SET status='FAILED',completed_at=NOW()
		WHERE id=$1 AND project_id=$2 AND status<>'COMPLETED'
	`,job.ReportVersionID,job.ProjectID)
	if err!=nil{return err}
	if err:=appendReportEvent(ctx,tx,job.ProjectID,nil,"REPORT_GENERATION_FAILED",
		"报告生成失败，请检查任务错误详情。",map[string]any{"report_id":job.ReportID,"job_id":job.ID,"error_code":code});err!=nil{return err}
	return tx.Commit(ctx)
}
