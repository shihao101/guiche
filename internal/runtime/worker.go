package runtime

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

type OrchestratorWorker struct {
	repository   Repository
	planner      *PlannerService
	workerID     string
	leaseSeconds int
	pollInterval time.Duration
	logger       *slog.Logger
}

type WorkerConfig struct {
	WorkerID     string
	LeaseSeconds int
	PollInterval time.Duration
	Logger       *slog.Logger
}

func NewOrchestratorWorker(repository Repository, planner *PlannerService, config WorkerConfig) (*OrchestratorWorker, error) {
	if repository == nil || planner == nil || config.WorkerID == "" {
		return nil, errors.New("runtime repository, planner and worker ID are required")
	}
	if config.LeaseSeconds == 0 {
		config.LeaseSeconds = 30
	}
	if config.LeaseSeconds < 5 || config.LeaseSeconds > 300 {
		return nil, errors.New("worker lease must be between 5 and 300 seconds")
	}
	if config.PollInterval <= 0 {
		config.PollInterval = time.Second
	}
	if config.Logger == nil {
		config.Logger = slog.Default()
	}
	return &OrchestratorWorker{
		repository: repository, planner: planner, workerID: config.WorkerID,
		leaseSeconds: config.LeaseSeconds, pollInterval: config.PollInterval,
		logger: config.Logger,
	}, nil
}

func (w *OrchestratorWorker) Run(ctx context.Context) error {
	ticker := time.NewTicker(w.pollInterval)
	defer ticker.Stop()
	for {
		worked, err := w.runOnce(ctx)
		if err != nil && !errors.Is(err, context.Canceled) {
			w.logger.ErrorContext(ctx, "orchestrator worker iteration failed",
				slog.String("worker_id", w.workerID),
				slog.Any("error", err),
			)
		}
		if worked {
			continue
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (w *OrchestratorWorker) RunOnce(ctx context.Context) (bool, error) {
	return w.runOnce(ctx)
}

func (w *OrchestratorWorker) runOnce(ctx context.Context) (bool, error) {
	lease, err := w.repository.ClaimNextRun(ctx, w.workerID, w.leaseSeconds)
	if err != nil {
		return false, err
	}
	if lease == nil {
		return false, nil
	}
	w.logger.InfoContext(ctx, "runtime run claimed",
		slog.String("worker_id", w.workerID),
		slog.String("run_id", lease.Run.ID),
		slog.Int64("lease_generation", lease.Generation),
	)
	planErr := w.planWithHeartbeat(ctx, *lease)
	if planErr != nil {
		w.logger.WarnContext(ctx, "runtime planning failed",
			slog.String("worker_id", w.workerID),
			slog.String("run_id", lease.Run.ID),
			slog.Any("error", planErr),
		)
		return true, planErr
	}
	w.logger.InfoContext(ctx, "runtime plan persisted",
		slog.String("worker_id", w.workerID),
		slog.String("run_id", lease.Run.ID),
	)
	return true, nil
}

func (w *OrchestratorWorker) planWithHeartbeat(parent context.Context, lease RunLease) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()

	heartbeatInterval := time.Duration(w.leaseSeconds/3) * time.Second
	if heartbeatInterval < time.Second {
		heartbeatInterval = time.Second
	}
	heartbeatDone := make(chan error, 1)
	go func() {
		ticker := time.NewTicker(heartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				heartbeatDone <- nil
				return
			case <-ticker.C:
				if _, err := w.repository.HeartbeatRun(ctx, lease, w.leaseSeconds); err != nil {
					heartbeatDone <- err
					cancel()
					return
				}
			}
		}
	}()

	_, _, planErr := w.planner.Plan(ctx, lease)
	cancel()
	heartbeatErr := <-heartbeatDone
	if planErr != nil {
		return planErr
	}
	// SavePlan releases the lease atomically when the plan is committed.
	if heartbeatErr != nil && !errors.Is(heartbeatErr, ErrRunLeaseLost) {
		return heartbeatErr
	}
	return nil
}
