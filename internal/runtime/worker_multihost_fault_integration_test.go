//go:build integration

package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"sync/atomic"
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
}
