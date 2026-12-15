//go:build integration

package runtime

import (
	"context"
	"fmt"
	"os"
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
}
