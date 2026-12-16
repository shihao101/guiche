package runtime

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"strings"
	"testing"
	"time"
)

type fakeWorkerLifecycleRepository struct {
	mu sync.Mutex
	registered int
	heartbeats int
	restarts int
	statuses []string
	heartbeatErr error
}

func (f *fakeWorkerLifecycleRepository) RegisterWorkerInstance(context.Context, WorkerInstanceRegistration) error {
	f.mu.Lock(); defer f.mu.Unlock()
	f.registered++
	return nil
}
func (f *fakeWorkerLifecycleRepository) HeartbeatWorkerInstance(context.Context, string, int) error {
	f.mu.Lock(); defer f.mu.Unlock()
	f.heartbeats++
	return f.heartbeatErr
}
func (f *fakeWorkerLifecycleRepository) SetWorkerInstanceStatus(_ context.Context, _ string, status, _, _ string) error {
	f.mu.Lock(); defer f.mu.Unlock()
	f.statuses = append(f.statuses,status)
	if status == "RESTARTING" { f.restarts++ }
	return nil
}
func (f *fakeWorkerLifecycleRepository) snapshot() (int,int,[]string) {
	f.mu.Lock(); defer f.mu.Unlock()
	return f.registered,f.restarts,append([]string(nil),f.statuses...)
}

func testWorkerSupervisorConfig() WorkerSupervisorConfig {
	return WorkerSupervisorConfig{
		WorkerID:"worker-instance-test-0001",WorkerType:"AGENT",Hostname:"test-host",ProcessID:123,
		LeaseSeconds:6,HeartbeatInterval:10*time.Millisecond,
		RestartMinDelay:time.Millisecond,RestartMaxDelay:4*time.Millisecond,
	}
}

func TestRunSupervisedWorkerRestartsUnexpectedExitAndStopsGracefully(t *testing.T) {
	repository:=&fakeWorkerLifecycleRepository{}
	ctx,cancel:=context.WithCancel(context.Background())
	started:=make(chan struct{})
	var attempts atomic.Int32
	finished:=make(chan error,1)
	go func(){ finished<-RunSupervisedWorker(ctx,repository,testWorkerSupervisorConfig(),func(runCtx context.Context)error{
		if attempts.Add(1)==1 { return errors.New("injected transient worker failure") }
		close(started)
		<-runCtx.Done()
		return runCtx.Err()
	}) }()
	select { case <-started: case <-time.After(2*time.Second): t.Fatal("worker did not restart after transient failure") }
	cancel()
	select { case err:=<-finished: if !errors.Is(err,context.Canceled){t.Fatalf("supervisor error=%v, want context cancellation",err)}; case <-time.After(2*time.Second): t.Fatal("supervisor did not stop after cancellation") }
	registered,restarts,statuses:=repository.snapshot()
	if registered!=1 || restarts!=1 { t.Fatalf("registered=%d restarts=%d, want 1 and 1",registered,restarts) }
	if len(statuses)==0 || statuses[len(statuses)-1]!="STOPPED" { t.Fatalf("final worker state=%v, want STOPPED",statuses) }
	if attempts.Load()!=2 { t.Fatalf("worker attempts=%d, want 2",attempts.Load()) }
}

func TestRunSupervisedWorkerRecoversFromPanic(t *testing.T) {
	repository:=&fakeWorkerLifecycleRepository{}
	ctx,cancel:=context.WithCancel(context.Background())
	defer cancel()
	started:=make(chan struct{})
	var attempts atomic.Int32
	finished:=make(chan error,1)
	go func(){ finished<-RunSupervisedWorker(ctx,repository,testWorkerSupervisorConfig(),func(runCtx context.Context)error{
		if attempts.Add(1)==1 { panic("injected panic") }
		close(started)
		<-runCtx.Done()
		return runCtx.Err()
	}) }()
	select { case <-started: case <-time.After(2*time.Second): t.Fatal("worker did not restart after panic") }
	cancel()
	<-finished
	_,restarts,statuses:=repository.snapshot()
	if restarts!=1 { t.Fatalf("restart count=%d, want 1",restarts) }
	if statuses[len(statuses)-1]!="STOPPED" { t.Fatalf("final status=%v, want STOPPED",statuses) }
}

func TestRunSupervisedWorkerStopsWhenInstanceHeartbeatIsLost(t *testing.T) {
	repository:=&fakeWorkerLifecycleRepository{heartbeatErr:errors.New("injected registry outage")}
	ctx,cancel:=context.WithCancel(context.Background())
	defer cancel()
	started:=make(chan struct{})
	finished:=make(chan error,1)
	go func(){ finished<-RunSupervisedWorker(ctx,repository,testWorkerSupervisorConfig(),func(runCtx context.Context)error{
		close(started)
		<-runCtx.Done()
		return runCtx.Err()
	}) }()
	select { case <-started: case <-time.After(time.Second): t.Fatal("worker did not start") }
	select {
	case err:=<-finished:
		if err==nil || !strings.Contains(err.Error(),"heartbeat lost") { t.Fatalf("expected heartbeat failure, got %v",err) }
	case <-time.After(2*time.Second): t.Fatal("supervisor did not stop after heartbeat loss")
	}
	_,_,statuses:=repository.snapshot()
	if statuses[len(statuses)-1]!="FAILED" { t.Fatalf("final status=%v, want FAILED",statuses) }
}

func TestLeaseHeartbeatIntervalScalesWithConfiguredLease(t *testing.T) {
	if got := leaseHeartbeatInterval(1); got != time.Second/3 {
		t.Fatalf("one-second lease heartbeat = %v", got)
	}
	if got := leaseHeartbeatInterval(45); got != 15*time.Second {
		t.Fatalf("45-second lease heartbeat = %v", got)
	}
	if got := leaseHeartbeatInterval(0); got != 0 {
		t.Fatalf("zero lease heartbeat = %v", got)
	}
	if got := runtimeDurationFromSeconds(0); got != 0 {
		t.Fatalf("zero runtime duration = %v", got)
	}
	if got := runtimeDurationFromSeconds(int64((1<<63-1)/int64(time.Second))+1); got != time.Duration(1<<63-1) {
		t.Fatalf("large configured runtime duration overflowed: %v", got)
	}
}
