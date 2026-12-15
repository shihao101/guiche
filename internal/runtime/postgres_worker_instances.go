package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var ErrWorkerInstanceNotFound = errors.New("worker instance not found")

type WorkerInstanceRegistration struct {
	WorkerID   string
	WorkerType string
	Hostname   string
	ProcessID  int
	LeaseSeconds int
	Metadata   json.RawMessage
}

type WorkerInstance struct {
	WorkerID string `json:"worker_id"`
	WorkerType string `json:"worker_type"`
	Hostname string `json:"hostname"`
	ProcessID int `json:"process_id"`
	Status string `json:"status"`
	StartedAt time.Time `json:"started_at"`
	HeartbeatAt time.Time `json:"heartbeat_at"`
	LeaseExpiresAt time.Time `json:"lease_expires_at"`
	StoppedAt *time.Time `json:"stopped_at,omitempty"`
	RestartCount int `json:"restart_count"`
	LastErrorCode string `json:"last_error_code,omitempty"`
	LastErrorSummary string `json:"last_error_summary,omitempty"`
	Metadata json.RawMessage `json:"metadata"`
}
// RegisterWorkerInstance creates a durable record for one independently supervised
// worker component. Every process instance must use a fresh worker ID.
func (r *PostgresRepository) RegisterWorkerInstance(ctx context.Context, input WorkerInstanceRegistration) error {
	if len(input.WorkerID) < 8 || len(input.WorkerID) > 160 ||
		len(input.WorkerType) < 2 || len(input.WorkerType) > 80 ||
		strings.TrimSpace(input.Hostname) == "" || len(input.Hostname) > 255 ||
		input.ProcessID <= 0 || input.LeaseSeconds < 5 || input.LeaseSeconds > 300 {
		return errors.New("worker instance registration is invalid")
	}
	metadata := input.Metadata
	if len(metadata) == 0 { metadata = json.RawMessage("{}") }
	if !json.Valid(metadata) || len(metadata) > 16384 {
		return errors.New("worker instance metadata must be valid JSON within 16 KiB")
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO worker_instances (
			worker_id,worker_type,hostname,process_id,status,heartbeat_at,lease_expires_at,metadata
		) VALUES ($1,$2,$3,$4,'STARTING',NOW(),NOW()+($5::int*INTERVAL '1 second'),$6::jsonb)
	`, input.WorkerID, input.WorkerType, input.Hostname, input.ProcessID, input.LeaseSeconds, []byte(metadata))
	if err != nil { return fmt.Errorf("register worker instance: %w", err) }
	return nil
}

func (r *PostgresRepository) HeartbeatWorkerInstance(ctx context.Context, workerID string, leaseSeconds int) error {
	if workerID == "" || leaseSeconds < 5 || leaseSeconds > 300 {
		return errors.New("worker heartbeat identity or lease is invalid")
	}
	command, err := r.pool.Exec(ctx, `
		UPDATE worker_instances
		SET heartbeat_at=NOW(),lease_expires_at=NOW()+($2::int*INTERVAL '1 second')
		WHERE worker_id=$1 AND status IN ('STARTING','HEALTHY','RESTARTING')
	`, workerID, leaseSeconds)
	if err != nil { return fmt.Errorf("heartbeat worker instance: %w", err) }
	if command.RowsAffected() != 1 { return ErrWorkerInstanceNotFound }
	return nil
}

func (r *PostgresRepository) SetWorkerInstanceStatus(ctx context.Context, workerID, status, errorCode, errorSummary string) error {
	switch status {
	case "HEALTHY","RESTARTING","STOPPING","STOPPED","FAILED":
	default:
		return errors.New("worker instance status is invalid")
	}
	errorSummary = safeSummary(errorSummary)
	if len(errorCode) > 120 || len(errorSummary) > 1200 {
		return errors.New("worker instance error details exceed limits")
	}
	command, err := r.pool.Exec(ctx, `
		UPDATE worker_instances
		SET status=$2,
		    restart_count=restart_count+CASE WHEN $2='RESTARTING' THEN 1 ELSE 0 END,
		    stopped_at=CASE WHEN $2 IN ('STOPPED','FAILED') THEN NOW() ELSE NULL END,
		    last_error_code=NULLIF($3,''),last_error_summary=NULLIF($4,'')
		WHERE worker_id=$1
	`, workerID, status, errorCode, safeSummary(errorSummary))
	if err != nil { return fmt.Errorf("update worker instance status: %w", err) }
	if command.RowsAffected() != 1 { return ErrWorkerInstanceNotFound }
	return nil
}

// ListWorkerInstances reports expired live leases as STALE without rewriting the
// last persisted lifecycle state; another heartbeat can make the instance healthy.
func (r *PostgresRepository) ListWorkerInstances(ctx context.Context, limit int) ([]WorkerInstance, error) {
	if limit <= 0 || limit > 200 { limit = 100 }
	rows, err := r.pool.Query(ctx, `
		SELECT worker_id,worker_type,hostname,process_id,
		       CASE WHEN status IN ('STARTING','HEALTHY','RESTARTING')
		                  AND lease_expires_at <= NOW() THEN 'STALE' ELSE status END,
		       started_at,heartbeat_at,lease_expires_at,stopped_at,restart_count,
		       COALESCE(last_error_code,''),COALESCE(last_error_summary,''),metadata
		FROM worker_instances
		ORDER BY heartbeat_at DESC,worker_id
		LIMIT $1
	`, limit)
	if err != nil { return nil, fmt.Errorf("list worker instances: %w", err) }
	defer rows.Close()
	items := make([]WorkerInstance, 0)
	for rows.Next() {
		var item WorkerInstance
		if err := rows.Scan(&item.WorkerID,&item.WorkerType,&item.Hostname,&item.ProcessID,
			&item.Status,&item.StartedAt,&item.HeartbeatAt,&item.LeaseExpiresAt,&item.StoppedAt,
			&item.RestartCount,&item.LastErrorCode,&item.LastErrorSummary,&item.Metadata); err != nil {
			return nil, fmt.Errorf("scan worker instance: %w", err)
		}
		items = append(items,item)
	}
	if err := rows.Err(); err != nil { return nil, fmt.Errorf("iterate worker instances: %w", err) }
	return items,nil
}
