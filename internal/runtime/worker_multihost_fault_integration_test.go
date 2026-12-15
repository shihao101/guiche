//go:build integration

package runtime

import (
	"context"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/database/migrate"
	"github.com/shihao101/guiche/internal/identity"
	"github.com/shihao101/guiche/migrations"
)

func TestPostgres18MultiHostWorkerLeaseFaultInjection(t *testing.T) {
	databaseURL:=os.Getenv("GQ_TEST_DATABASE_URL")
	if databaseURL=="" {t.Skip("GQ_TEST_DATABASE_URL is not configured")}
	ctx,cancel:=context.WithTimeout(context.Background(),90*time.Second);defer cancel()
	adminPool,err:=pgxpool.New(ctx,databaseURL);if err!=nil{t.Fatal(err)};defer adminPool.Close()
	schema:=fmt.Sprintf("gq_worker_fault_%d",time.Now().UnixNano());quoted:=pgx.Identifier{schema}.Sanitize()
	if _,err:=adminPool.Exec(ctx,"CREATE SCHEMA "+quoted);err!=nil{t.Fatal(err)}
	defer func(){cleanup,cancel:=context.WithTimeout(context.Background(),5*time.Second);defer cancel();_,_=adminPool.Exec(cleanup,"DROP SCHEMA "+quoted+" CASCADE")}()
	cfg,err:=pgxpool.ParseConfig(databaseURL);if err!=nil{t.Fatal(err)}
	cfg.ConnConfig.RuntimeParams["search_path"]=schema;cfg.MaxConns=12
	pool,err:=pgxpool.NewWithConfig(ctx,cfg);if err!=nil{t.Fatal(err)};defer pool.Close()
	if err:=migrate.Run(ctx,pool,migrations.Files);err!=nil{t.Fatalf("apply migrations: %v",err)}
	repository,err:=NewPostgresRepository(pool);if err!=nil{t.Fatal(err)}
	hostA,hostB:="worker-node-a","worker-node-b"
	idA,err:=identity.NewUUID();if err!=nil{t.Fatal(err)}
	idB,err:=identity.NewUUID();if err!=nil{t.Fatal(err)}
	for _,instance:=range []WorkerInstanceRegistration{
		{WorkerID:idA,WorkerType:"AGENT",Hostname:hostA,ProcessID:101,LeaseSeconds:30},
		{WorkerID:idB,WorkerType:"AGENT",Hostname:hostB,ProcessID:202,LeaseSeconds:30},
	}{if err:=repository.RegisterWorkerInstance(ctx,instance);err!=nil{t.Fatalf("register host instance %s: %v",instance.Hostname,err)}}
	if err:=repository.SetWorkerInstanceStatus(ctx,idA,"HEALTHY","","");err!=nil{t.Fatal(err)}
	if err:=repository.SetWorkerInstanceStatus(ctx,idB,"HEALTHY","","");err!=nil{t.Fatal(err)}
	// Multiple concurrent heartbeat renewals from one host must not corrupt
	// the shared lease or affect a different host's independent lease.
	var heartbeatGroup sync.WaitGroup
	heartbeatErrors:=make(chan error,16)
	for i:=0;i<16;i++{heartbeatGroup.Add(1);go func(){defer heartbeatGroup.Done();if err:=repository.HeartbeatWorkerInstance(ctx,idA,30);err!=nil{heartbeatErrors<-err}}()}
	heartbeatGroup.Wait()
	close(heartbeatErrors)
	for err:=range heartbeatErrors{t.Errorf("concurrent healthy-host heartbeat: %v",err)}
	// Reusing a process identity must fail rather than silently taking over
	// another worker's durable lifecycle record.
	if err:=repository.RegisterWorkerInstance(ctx,WorkerInstanceRegistration{WorkerID:idA,WorkerType:"AGENT",Hostname:hostA,ProcessID:999,LeaseSeconds:30});err==nil{t.Fatal("duplicate Worker ID registration unexpectedly succeeded")}
	// Host A continues renewing while host B suffers a simulated process crash:
	// no STOPPED update is written; only lease expiry can reveal the failure.
	if _,err:=pool.Exec(ctx,"UPDATE worker_instances SET lease_expires_at=NOW()-INTERVAL '2 seconds' WHERE worker_id=$1",idB);err!=nil{t.Fatal(err)}
	if err:=repository.HeartbeatWorkerInstance(ctx,idA,30);err!=nil{t.Fatalf("healthy peer heartbeat: %v",err)}
	items,err:=repository.ListWorkerInstances(ctx,20);if err!=nil{t.Fatal(err)}
	states:=map[string]string{}
	for _,item:=range items{states[item.WorkerID]=item.Status}
	if states[idA]!="HEALTHY" || states[idB]!="STALE"{t.Fatalf("after injected host loss states=%v; expected A HEALTHY and B STALE",states)}
	// A replacement process registers with a fresh identity; it must not inherit
	// the failed process's identity or lease ownership.
	replacementID,err:=identity.NewUUID();if err!=nil{t.Fatal(err)}
	if err:=repository.RegisterWorkerInstance(ctx,WorkerInstanceRegistration{WorkerID:replacementID,WorkerType:"AGENT",Hostname:hostB,ProcessID:303,LeaseSeconds:30});err!=nil{t.Fatalf("register replacement process: %v",err)}
	if err:=repository.SetWorkerInstanceStatus(ctx,replacementID,"HEALTHY","","");err!=nil{t.Fatal(err)}
	if err:=repository.HeartbeatWorkerInstance(ctx,replacementID,30);err!=nil{t.Fatalf("replacement heartbeat: %v",err)}
	items,err=repository.ListWorkerInstances(ctx,20);if err!=nil{t.Fatal(err)}
	states=map[string]string{}
	for _,item:=range items{states[item.WorkerID]=item.Status}
	if states[idB]!="STALE" || states[replacementID]!="HEALTHY" || states[idA]!="HEALTHY"{t.Fatalf("replacement recovery states=%v",states)}

	// Model an independent host losing its PostgreSQL connectivity. Each host
	// owns a separate pool, so closing node D's pool cannot affect node A/B.
	faultCfg,err:=pgxpool.ParseConfig(databaseURL);if err!=nil{t.Fatal(err)}
	faultCfg.ConnConfig.RuntimeParams["search_path"]=schema
	faultCfg.MaxConns=4
	faultPool,err:=pgxpool.NewWithConfig(ctx,faultCfg);if err!=nil{t.Fatal(err)}
	faultRepository,err:=NewPostgresRepository(faultPool);if err!=nil{faultPool.Close();t.Fatal(err)}
	faultedID,err:=identity.NewUUID();if err!=nil{faultPool.Close();t.Fatal(err)}
	if err:=faultRepository.RegisterWorkerInstance(ctx,WorkerInstanceRegistration{WorkerID:faultedID,WorkerType:"AGENT",Hostname:"worker-node-d",ProcessID:505,LeaseSeconds:30});err!=nil{faultPool.Close();t.Fatalf("register isolated host: %v",err)}
	if err:=faultRepository.SetWorkerInstanceStatus(ctx,faultedID,"HEALTHY","","");err!=nil{faultPool.Close();t.Fatal(err)}
	faultPool.Close()
	// Terminate a live PostgreSQL backend owned by the host pool. The
	// repository must recover on a fresh pooled connection without reviving
	// the old Worker identity or weakening its lease fencing.
	terminatedConn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("acquire Worker database connection for backend fault injection: %v", err)
	}
	var backendPID int
	if err := terminatedConn.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&backendPID); err != nil {
		terminatedConn.Release()
		t.Fatalf("read Worker database backend PID: %v", err)
	}
	var terminated bool
	if err := adminPool.QueryRow(ctx, "SELECT pg_terminate_backend($1)", backendPID).Scan(&terminated); err != nil {
		terminatedConn.Release()
		t.Fatalf("terminate Worker database backend: %v", err)
	}
	if !terminated {
		terminatedConn.Release()
		t.Fatal("PostgreSQL refused to terminate the selected Worker backend")
	}
	var backendClosed bool
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		_, queryErr := terminatedConn.Exec(ctx, "SELECT 1")
		if queryErr != nil {
			backendClosed = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	terminatedConn.Release()
	if !backendClosed {
		t.Fatal("terminated PostgreSQL backend remained usable")
	}
	if err := repository.HeartbeatWorkerInstance(ctx, idA, 30); err != nil {
		t.Fatalf("Worker pool did not recover after PostgreSQL backend termination: %v", err)
	}
	if _,err:=pool.Exec(ctx,"UPDATE worker_instances SET lease_expires_at=NOW()-INTERVAL '2 seconds' WHERE worker_id=$1",faultedID);err!=nil{t.Fatal(err)}
	items,err=repository.ListWorkerInstances(ctx,30);if err!=nil{t.Fatal(err)}
	foundStale:=false
	for _,item:=range items{if item.WorkerID==faultedID&&item.Status=="STALE"{foundStale=true}}
	if !foundStale{t.Fatalf("isolated host %s did not become STALE after its independent pool was closed",faultedID)}

	// A restarted host establishes a fresh pool and worker identity; it must
	// not revive the old lease or overwrite the stale process record.
	recoveryCfg,err:=pgxpool.ParseConfig(databaseURL);if err!=nil{t.Fatal(err)}
	recoveryCfg.ConnConfig.RuntimeParams["search_path"]=schema
	recoveryPool,err:=pgxpool.NewWithConfig(ctx,recoveryCfg);if err!=nil{t.Fatal(err)}
	defer recoveryPool.Close()
	recoveryRepository,err:=NewPostgresRepository(recoveryPool);if err!=nil{t.Fatal(err)}
	recoveredHostID,err:=identity.NewUUID();if err!=nil{t.Fatal(err)}
	if err:=recoveryRepository.RegisterWorkerInstance(ctx,WorkerInstanceRegistration{WorkerID:recoveredHostID,WorkerType:"AGENT",Hostname:"worker-node-d",ProcessID:506,LeaseSeconds:30});err!=nil{t.Fatalf("register recovered host: %v",err)}
	if err:=recoveryRepository.SetWorkerInstanceStatus(ctx,recoveredHostID,"HEALTHY","","");err!=nil{t.Fatal(err)}
	if err:=recoveryRepository.HeartbeatWorkerInstance(ctx,recoveredHostID,30);err!=nil{t.Fatal(err)}
	items,err=repository.ListWorkerInstances(ctx,30);if err!=nil{t.Fatal(err)}
	states=map[string]string{}
	for _,item:=range items{states[item.WorkerID]=item.Status}
	if states[faultedID]!="STALE"||states[recoveredHostID]!="HEALTHY"{t.Fatalf("independent host reconnect states=%v; expected old process STALE and replacement HEALTHY",states)}

	// Exercise the production supervisor against PostgreSQL: the first loop
	// returns an injected crash, the supervisor records RESTARTING, and a
	// second loop remains alive until graceful cancellation.
	supervisorID,err:=identity.NewUUID();if err!=nil{t.Fatal(err)}
	supervisorCtx,stopSupervisor:=context.WithCancel(ctx)
	startedAfterRestart:=make(chan struct{})
	var attempts atomic.Int32
	supervisorDone:=make(chan error,1)
	go func(){supervisorDone<-RunSupervisedWorker(supervisorCtx,repository,WorkerSupervisorConfig{
		WorkerID:supervisorID,WorkerType:"AGENT",Hostname:"worker-node-c",ProcessID:404,
		LeaseSeconds:5,HeartbeatInterval:200*time.Millisecond,RestartMinDelay:10*time.Millisecond,RestartMaxDelay:20*time.Millisecond,
	},func(runCtx context.Context)error{
		if attempts.Add(1)==1{return errors.New("injected worker process crash")}
		close(startedAfterRestart);<-runCtx.Done();return runCtx.Err()
	})}()
	select{case <-startedAfterRestart:case <-time.After(3*time.Second):stopSupervisor();t.Fatal("PostgreSQL-backed supervisor did not restart the failed worker")}
	stopSupervisor()
	select{case supervisorErr:=<-supervisorDone:if !errors.Is(supervisorErr,context.Canceled){t.Fatalf("supervisor exit=%v, want graceful cancellation",supervisorErr)};case <-time.After(3*time.Second):t.Fatal("PostgreSQL-backed supervisor did not stop")}
	items,err=repository.ListWorkerInstances(ctx,30);if err!=nil{t.Fatal(err)}
	var recovered *WorkerInstance
	for i:=range items{if items[i].WorkerID==supervisorID{recovered=&items[i];break}}
	if recovered==nil||recovered.RestartCount!=1||recovered.Status!="STOPPED"{t.Fatalf("supervised crash recovery state=%+v; want one restart then STOPPED",recovered)}
	if err:=repository.HeartbeatWorkerInstance(ctx,supervisorID,5);!errors.Is(err,ErrWorkerInstanceNotFound){t.Fatalf("stopped Worker heartbeat error=%v; expected lease fencing",err)}
}


// TestWorkerProcessCrashHelper is a child-process fixture used by the
// PostgreSQL multi-host fault test. The parent terminates this OS process;
// no graceful STOPPED transition or supervisor callback is executed.
func TestWorkerProcessCrashHelper(t *testing.T) {
	if os.Getenv("GQ_WORKER_PROCESS_HELPER") != "1" {
		return
	}
	ctx := context.Background()
	databaseURL := os.Getenv("GQ_TEST_DATABASE_URL")
	schema := os.Getenv("GQ_TEST_SCHEMA")
	workerID := os.Getenv("GQ_TEST_WORKER_ID")
	hostname := os.Getenv("GQ_TEST_WORKER_HOST")
	if databaseURL == "" || schema == "" || workerID == "" || hostname == "" {
		t.Fatal("worker process helper environment is incomplete")
	}
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil { t.Fatal(err) }
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	cfg.MaxConns = 2
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil { t.Fatal(err) }
	defer pool.Close()
	repository, err := NewPostgresRepository(pool)
	if err != nil { t.Fatal(err) }
	if err := repository.RegisterWorkerInstance(ctx, WorkerInstanceRegistration{
		WorkerID: workerID, WorkerType: "AGENT", Hostname: hostname,
		ProcessID: os.Getpid(), LeaseSeconds: 5,
	}); err != nil { t.Fatal(err) }
	if err := repository.SetWorkerInstanceStatus(ctx, workerID, "HEALTHY", "", ""); err != nil { t.Fatal(err) }
	select {}
}

func TestPostgres18WorkerOSProcessKillExpiresLease(t *testing.T) {
	databaseURL := os.Getenv("GQ_TEST_DATABASE_URL")
	if databaseURL == "" { t.Skip("GQ_TEST_DATABASE_URL is not configured") }
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	adminPool, err := pgxpool.New(ctx, databaseURL)
	if err != nil { t.Fatal(err) }
	defer adminPool.Close()
	schema := fmt.Sprintf("gq_worker_os_kill_%d", time.Now().UnixNano())
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := adminPool.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil { t.Fatal(err) }
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_, _ = adminPool.Exec(cleanup, "DROP SCHEMA "+quoted+" CASCADE")
	}()
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil { t.Fatal(err) }
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil { t.Fatal(err) }
	defer pool.Close()
	if err := migrate.Run(ctx, pool, migrations.Files); err != nil { t.Fatal(err) }
	repository, err := NewPostgresRepository(pool)
	if err != nil { t.Fatal(err) }
	crashedID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	hostname := "worker-node-os-kill"
	command := exec.Command(os.Args[0], "-test.v", "-test.run=^TestWorkerProcessCrashHelper$")
	var childOutput bytes.Buffer
	command.Stdout = &childOutput
	command.Stderr = &childOutput
	command.Env = append(os.Environ(),
		"GQ_WORKER_PROCESS_HELPER=1",
		"GQ_TEST_DATABASE_URL="+databaseURL,
		"GQ_TEST_SCHEMA="+schema,
		"GQ_TEST_WORKER_ID="+crashedID,
		"GQ_TEST_WORKER_HOST="+hostname,
	)
	if err := command.Start(); err != nil { t.Fatalf("start Worker child process: %v", err) }
	t.Cleanup(func() {
		if command.Process != nil {
			_ = command.Process.Kill()
			_ = command.Wait()
		}
	})
	registered := false
	readyDeadline := time.Now().Add(5*time.Second)
	for time.Now().Before(readyDeadline) {
		items, listErr := repository.ListWorkerInstances(ctx, 20)
		if listErr == nil {
			for _, item := range items {
				if item.WorkerID == crashedID && item.Status == "HEALTHY" { registered = true; break }
			}
		}
		if registered { break }
		time.Sleep(25*time.Millisecond)
	}
	if !registered {
		_ = command.Process.Kill()
		_ = command.Wait()
		command.Process = nil
		t.Fatalf("child Worker process did not register a healthy lease; child output: %s", childOutput.String())
	}
	if err := command.Process.Kill(); err != nil { t.Fatalf("kill Worker OS process: %v", err) }
	if err := command.Wait(); err == nil { t.Fatal("killed Worker child process exited without a signal error") }
	command.Process = nil
	stale := false
	staleDeadline := time.Now().Add(7*time.Second)
	for time.Now().Before(staleDeadline) {
		items, listErr := repository.ListWorkerInstances(ctx, 20)
		if listErr == nil {
			for _, item := range items {
				if item.WorkerID == crashedID && item.Status == "STALE" { stale = true; break }
			}
		}
		if stale { break }
		time.Sleep(50*time.Millisecond)
	}
	if !stale { t.Fatal("Worker lease did not become STALE after the OS process was killed") }
	replacementID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	if err := repository.RegisterWorkerInstance(ctx, WorkerInstanceRegistration{
		WorkerID: replacementID, WorkerType: "AGENT", Hostname: hostname,
		ProcessID: os.Getpid(), LeaseSeconds: 10,
	}); err != nil { t.Fatalf("register replacement Worker process: %v", err) }
	if err := repository.SetWorkerInstanceStatus(ctx, replacementID, "HEALTHY", "", ""); err != nil { t.Fatal(err) }
	if err := repository.HeartbeatWorkerInstance(ctx, replacementID, 10); err != nil { t.Fatal(err) }
	items, err := repository.ListWorkerInstances(ctx, 20)
	if err != nil { t.Fatal(err) }
	states := map[string]string{}
	for _, item := range items { states[item.WorkerID] = item.Status }
	if states[crashedID] != "STALE" || states[replacementID] != "HEALTHY" {
		t.Fatalf("OS process crash recovery states=%v; want old lease STALE and replacement HEALTHY", states)
	}
}


// postgresFaultProxy provides a controllable TCP network boundary for a
// Worker-specific PostgreSQL pool. Partitioning closes established sockets
// and rejects reconnects; healing allows the same process to reconnect.
type postgresFaultProxy struct {
	listener net.Listener
	upstream string
	partition atomic.Bool
	mu sync.Mutex
	connections map[net.Conn]struct{}
}

func newPostgresFaultProxy(t *testing.T, upstream string) *postgresFaultProxy {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil { t.Fatalf("listen for PostgreSQL fault proxy: %v", err) }
	proxy := &postgresFaultProxy{listener:listener,upstream:upstream,connections:make(map[net.Conn]struct{})}
	go proxy.acceptLoop()
	t.Cleanup(proxy.Close)
	return proxy
}

func (p *postgresFaultProxy) acceptLoop() {
	for {
		client, err := p.listener.Accept()
		if err != nil { return }
		if p.partition.Load() { _ = client.Close(); continue }
		upstream, err := net.DialTimeout("tcp", p.upstream, 2*time.Second)
		if err != nil { _ = client.Close(); continue }
		p.mu.Lock()
		p.connections[client] = struct{}{}
		p.connections[upstream] = struct{}{}
		p.mu.Unlock()
		go p.bridge(client, upstream)
	}
}

func (p *postgresFaultProxy) bridge(left, right net.Conn) {
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(right,left); done <- struct{}{} }()
	go func() { _, _ = io.Copy(left,right); done <- struct{}{} }()
	<-done
	_ = left.Close()
	_ = right.Close()
	<-done
	p.mu.Lock()
	delete(p.connections,left)
	delete(p.connections,right)
	p.mu.Unlock()
}

func (p *postgresFaultProxy) SetPartition(enabled bool) {
	p.partition.Store(enabled)
	if !enabled { return }
	p.mu.Lock()
	connections:=make([]net.Conn,0,len(p.connections))
	for conn:=range p.connections { connections=append(connections,conn) }
	p.mu.Unlock()
	for _,conn:=range connections { _ = conn.Close() }
}

func (p *postgresFaultProxy) Addr() string { return p.listener.Addr().String() }

func (p *postgresFaultProxy) Close() {
	if p==nil||p.listener==nil{return}
	_ = p.listener.Close()
	p.SetPartition(true)
}

// TestPostgres18WorkerDatabaseNetworkPartitionAndHeal injects a real TCP
// connectivity loss between one Worker pool and PostgreSQL, observes lease
// expiry from an independent host, then heals the path and verifies recovery.
func TestPostgres18WorkerDatabaseNetworkPartitionAndHeal(t *testing.T) {
	databaseURL:=os.Getenv("GQ_TEST_DATABASE_URL")
	if databaseURL==""{t.Skip("GQ_TEST_DATABASE_URL is not configured")}
	ctx,cancel:=context.WithTimeout(context.Background(),20*time.Second);defer cancel()
	adminPool,err:=pgxpool.New(ctx,databaseURL);if err!=nil{t.Fatal(err)};defer adminPool.Close()
	schema:=fmt.Sprintf("gq_worker_partition_%d",time.Now().UnixNano())
	quoted:=pgx.Identifier{schema}.Sanitize()
	if _,err:=adminPool.Exec(ctx,"CREATE SCHEMA "+quoted);err!=nil{t.Fatal(err)}
	defer func(){cleanup,stop:=context.WithTimeout(context.Background(),5*time.Second);defer stop();_,_=adminPool.Exec(cleanup,"DROP SCHEMA "+quoted+" CASCADE")}()
	baseConfig,err:=pgxpool.ParseConfig(databaseURL);if err!=nil{t.Fatal(err)}
	upstream:=net.JoinHostPort(baseConfig.ConnConfig.Host,fmt.Sprint(baseConfig.ConnConfig.Port))
	proxy:=newPostgresFaultProxy(t,upstream)
	proxyAddress,err:=net.ResolveTCPAddr("tcp",proxy.Addr());if err!=nil{t.Fatal(err)}
	workerConfig,err:=pgxpool.ParseConfig(databaseURL);if err!=nil{t.Fatal(err)}
	workerConfig.ConnConfig.Host="127.0.0.1"
	workerConfig.ConnConfig.Port=uint16(proxyAddress.Port)
	workerConfig.ConnConfig.RuntimeParams["search_path"]=schema
	workerConfig.MaxConns=4
	workerPool,err:=pgxpool.NewWithConfig(ctx,workerConfig);if err!=nil{t.Fatal(err)};defer workerPool.Close()
	if err:=migrate.Run(ctx,workerPool,migrations.Files);err!=nil{t.Fatalf("apply isolated schema migrations: %v",err)}
	repository,err:=NewPostgresRepository(workerPool);if err!=nil{t.Fatal(err)}
	workerID,err:=identity.NewUUID();if err!=nil{t.Fatal(err)}
	if err:=repository.RegisterWorkerInstance(ctx,WorkerInstanceRegistration{WorkerID:workerID,WorkerType:"AGENT",Hostname:"worker-node-partition",ProcessID:707,LeaseSeconds:5});err!=nil{t.Fatal(err)}
	if err:=repository.SetWorkerInstanceStatus(ctx,workerID,"HEALTHY","","");err!=nil{t.Fatal(err)}
	proxy.SetPartition(true)
	partitionCtx,partitionCancel:=context.WithTimeout(ctx,2*time.Second)
	heartbeatErr:=repository.HeartbeatWorkerInstance(partitionCtx,workerID,5)
	partitionCancel()
	if heartbeatErr==nil{t.Fatal("Worker heartbeat unexpectedly succeeded while PostgreSQL network path was partitioned")}
	time.Sleep(5300*time.Millisecond)
	// The observer uses the direct admin pool and is not affected by the
	// Worker-specific network partition.
	var leaseExpired bool
	if err:=adminPool.QueryRow(ctx,"SELECT lease_expires_at<=NOW() FROM "+quoted+".worker_instances WHERE worker_id=$1",workerID).Scan(&leaseExpired);err!=nil{t.Fatal(err)}
	if !leaseExpired{t.Fatal("Worker lease did not expire during PostgreSQL network partition")}
	proxy.SetPartition(false)
	healCtx,healCancel:=context.WithTimeout(ctx,5*time.Second);defer healCancel()
	if err:=repository.HeartbeatWorkerInstance(healCtx,workerID,10);err!=nil{t.Fatalf("Worker pool did not reconnect after network heal: %v",err)}
	if err:=repository.SetWorkerInstanceStatus(healCtx,workerID,"HEALTHY","","");err!=nil{t.Fatal(err)}
	items,err:=repository.ListWorkerInstances(healCtx,10);if err!=nil{t.Fatal(err)}
	for _,item:=range items{if item.WorkerID==workerID{if item.Status!="HEALTHY"{t.Fatalf("healed Worker status=%s, want HEALTHY",item.Status)};return}}
	t.Fatalf("Worker %s was not present after network recovery",workerID)
}
