package runtime

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"
)

type WorkerLifecycleRepository interface {
	RegisterWorkerInstance(context.Context, WorkerInstanceRegistration) error
	HeartbeatWorkerInstance(context.Context, string, int) error
	SetWorkerInstanceStatus(context.Context, string, string, string, string) error
}

type WorkerSupervisorConfig struct {
	WorkerID string
	WorkerType string
	Hostname string
	ProcessID int
	LeaseSeconds int
	HeartbeatInterval time.Duration
	RestartMinDelay time.Duration
	RestartMaxDelay time.Duration
	Logger *slog.Logger
}

// RunSupervisedWorker registers one process-scoped worker, renews its instance
// lease, and restarts a crashed or unexpectedly returned worker with bounded
// exponential backoff. A lost registry heartbeat is fatal so the process manager
// can replace an instance whose ownership can no longer be proven.
func RunSupervisedWorker(ctx context.Context, repository WorkerLifecycleRepository, config WorkerSupervisorConfig, run func(context.Context) error) error {
	if repository == nil || run == nil || config.WorkerID == "" || config.WorkerType == "" ||
		config.Hostname == "" || config.ProcessID <= 0 {
		return errors.New("worker supervisor requires repository, identity, host, process and run function")
	}
	if config.LeaseSeconds == 0 { config.LeaseSeconds = 30 }
	if config.LeaseSeconds < 1 { return errors.New("worker supervisor lease must be positive") }
	if config.HeartbeatInterval <= 0 { config.HeartbeatInterval = time.Duration(config.LeaseSeconds)*time.Second/3 }
	if config.HeartbeatInterval <= 0 { return errors.New("worker supervisor heartbeat interval must be positive") }
	if config.RestartMinDelay <= 0 { config.RestartMinDelay = time.Second }
	if config.RestartMaxDelay <= 0 { config.RestartMaxDelay = 30*time.Second }
	if config.RestartMaxDelay < config.RestartMinDelay { return errors.New("worker restart maximum delay must not be less than its minimum delay") }
	if config.Logger == nil { config.Logger = slog.Default() }

	registration := WorkerInstanceRegistration{
		WorkerID: config.WorkerID, WorkerType: config.WorkerType,
		Hostname: config.Hostname, ProcessID: config.ProcessID,
		LeaseSeconds: config.LeaseSeconds,
	}
	if err := repository.RegisterWorkerInstance(ctx, registration); err != nil {
		return fmt.Errorf("register worker instance: %w", err)
	}
	if err := repository.SetWorkerInstanceStatus(ctx, config.WorkerID, "HEALTHY", "", ""); err != nil {
		return fmt.Errorf("mark worker instance healthy: %w", err)
	}

	heartbeatCtx, stopHeartbeat := context.WithCancel(ctx)
	defer stopHeartbeat()
	heartbeatErrors := make(chan error, 1)
	go func() {
		ticker := time.NewTicker(config.HeartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-heartbeatCtx.Done():
				return
			case <-ticker.C:
				callCtx, cancel := context.WithTimeout(heartbeatCtx, config.HeartbeatInterval)
				err := repository.HeartbeatWorkerInstance(callCtx, config.WorkerID, config.LeaseSeconds)
				cancel()
				if err != nil {
					if heartbeatCtx.Err() != nil { return }
					select { case heartbeatErrors <- err: default: }
					return
				}
			}
		}
	}()

	delay := config.RestartMinDelay
	for {
		if err := ctx.Err(); err != nil {
			setWorkerStatusDetached(repository, config.WorkerID, "STOPPED", "", "")
			return err
		}
		if err := repository.SetWorkerInstanceStatus(ctx, config.WorkerID, "HEALTHY", "", ""); err != nil {
			return fmt.Errorf("mark worker instance healthy before execution: %w", err)
		}
		runCtx, cancelRun := context.WithCancel(ctx)
		runResult := make(chan error, 1)
		go func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					config.Logger.Error("worker panic recovered by supervisor",
						slog.String("worker_id", config.WorkerID),
					slog.Any("panic", recovered),
					slog.String("stack", string(debug.Stack())))
					runResult <- fmt.Errorf("worker panic: %v", recovered)
				}
			}()
			runResult <- run(runCtx)
		}()

		select {
		case <-ctx.Done():
			setWorkerStatusDetached(repository, config.WorkerID, "STOPPING", "", "")
			cancelRun()
			<-runResult
			setWorkerStatusDetached(repository, config.WorkerID, "STOPPED", "", "")
			return ctx.Err()
		case heartbeatErr := <-heartbeatErrors:
			cancelRun()
			<-runResult
			setWorkerStatusDetached(repository, config.WorkerID, "FAILED", "WORKER_HEARTBEAT_FAILED", heartbeatErr.Error())
			return fmt.Errorf("worker instance heartbeat lost: %w", heartbeatErr)
		case runErr := <-runResult:
			cancelRun()
			if ctx.Err() != nil {
				setWorkerStatusDetached(repository, config.WorkerID, "STOPPED", "", "")
				return ctx.Err()
			}
			if runErr == nil { runErr = errors.New("worker loop exited unexpectedly") }
			if heartbeatErr := takeWorkerHeartbeatError(heartbeatErrors); heartbeatErr != nil {
				setWorkerStatusDetached(repository, config.WorkerID, "FAILED", "WORKER_HEARTBEAT_FAILED", heartbeatErr.Error())
				return fmt.Errorf("worker instance heartbeat lost: %w", heartbeatErr)
			}
			config.Logger.ErrorContext(ctx, "worker loop exited; restarting",
				slog.String("worker_id", config.WorkerID), slog.Any("error", runErr), slog.Duration("restart_delay", delay))
			if err := repository.SetWorkerInstanceStatus(ctx, config.WorkerID, "RESTARTING", "WORKER_RESTART", runErr.Error()); err != nil {
				return fmt.Errorf("record worker restart: %w", err)
			}
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				setWorkerStatusDetached(repository, config.WorkerID, "STOPPED", "", "")
				return ctx.Err()
			case heartbeatErr := <-heartbeatErrors:
				timer.Stop()
				setWorkerStatusDetached(repository, config.WorkerID, "FAILED", "WORKER_HEARTBEAT_FAILED", heartbeatErr.Error())
				return fmt.Errorf("worker instance heartbeat lost: %w", heartbeatErr)
			case <-timer.C:
			}
			if delay < config.RestartMaxDelay {
				if delay > config.RestartMaxDelay/2 {
					delay = config.RestartMaxDelay
				} else {
					delay *= 2
				}
			}
		}
	}
}

func setWorkerStatusDetached(repository WorkerLifecycleRepository, workerID, status, errorCode, errorSummary string) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = repository.SetWorkerInstanceStatus(ctx, workerID, status, errorCode, errorSummary)
}

func takeWorkerHeartbeatError(errors <-chan error) error {
	select { case err := <-errors: return err; default: return nil }
}
