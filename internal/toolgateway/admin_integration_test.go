//go:build integration

package toolgateway

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/database/migrate"
	"github.com/shihao101/guiche/internal/evidence"
	"github.com/shihao101/guiche/internal/policy"
	"github.com/shihao101/guiche/migrations"
)

func TestPostgres18ToolInventoryAndVersionLifecycle(t *testing.T) {
	databaseURL:=os.Getenv("GQ_TEST_DATABASE_URL");if databaseURL==""{t.Skip("GQ_TEST_DATABASE_URL is not configured")}
	ctx,cancel:=context.WithTimeout(context.Background(),90*time.Second);defer cancel()
	adminPool,err:=pgxpool.New(ctx,databaseURL);if err!=nil{t.Fatal(err)};defer adminPool.Close()
	schema:=fmt.Sprintf("gq_tool_admin_%d",time.Now().UnixNano());quoted:=pgx.Identifier{schema}.Sanitize()
	if _,err:=adminPool.Exec(ctx,"CREATE SCHEMA "+quoted);err!=nil{t.Fatal(err)}
	defer func(){cleanup,cancel:=context.WithTimeout(context.Background(),5*time.Second);defer cancel();_,_=adminPool.Exec(cleanup,"DROP SCHEMA "+quoted+" CASCADE")}()
	cfg,err:=pgxpool.ParseConfig(databaseURL);if err!=nil{t.Fatal(err)};cfg.ConnConfig.RuntimeParams["search_path"]=schema
	pool,err:=pgxpool.NewWithConfig(ctx,cfg);if err!=nil{t.Fatal(err)};defer pool.Close()
	if err:=migrate.Run(ctx,pool,migrations.Files);err!=nil{t.Fatalf("apply migrations: %v",err)}
	evidenceRepository,err:=evidence.NewPostgresRepository(pool);if err!=nil{t.Fatal(err)}
	evidenceService,err:=evidence.NewService(evidenceRepository);if err!=nil{t.Fatal(err)}
	registry,err:=NewBuiltinRegistry(evidenceService,pool);if err!=nil{t.Fatal(err)}
	service,err:=NewService(pool,evidenceService,policy.NewEngine("tool-admin-test",nil),registry);if err!=nil{t.Fatal(err)}
	items,err:=service.ListToolInventory(ctx);if err!=nil{t.Fatalf("list Tool inventory: %v",err)}
	if len(items)==0{t.Fatal("expected seeded Tool inventory")}
	var selected *ToolInventoryItem
	for i:=range items{if items[i].VersionID!=""{selected=&items[i];break}}
	if selected==nil{t.Fatal("no seeded Tool has a registered version")}
	versions,err:=service.ListToolVersions(ctx,selected.ID)
	if err!=nil{t.Fatalf("list immutable Tool version history: %v",err)}
	if len(versions)==0{t.Fatal("Tool version history is empty")}
	foundCurrent:=false
	for _,version:=range versions{if version.ID==selected.VersionID{foundCurrent=true}}
	if !foundCurrent{t.Fatalf("current Tool version %s is absent from history: %+v",selected.VersionID,versions)}
	if err:=service.SetToolEnabled(ctx,selected.ID,false);err!=nil{t.Fatalf("disable Tool: %v",err)}
	items,err=service.ListToolInventory(ctx);if err!=nil{t.Fatal(err)}
	for _,item:=range items{if item.ID==selected.ID&&item.Enabled{t.Fatal("Tool remained enabled after disable")}}
	if err:=service.SetToolEnabled(ctx,selected.ID,true);err!=nil{t.Fatalf("re-enable Tool: %v",err)}
	if err:=service.SetToolVersionStatus(ctx,selected.VersionID,"DISABLED");err!=nil{t.Fatalf("disable Tool version: %v",err)}
	if err:=service.SetToolVersionStatus(ctx,selected.VersionID,"ACTIVE");err!=nil{t.Fatalf("activate Tool version: %v",err)}
	var activeCount int
	if err:=pool.QueryRow(ctx,"SELECT COUNT(*) FROM tool_versions WHERE tool_id=(SELECT tool_id FROM tool_versions WHERE id=$1) AND status='ACTIVE'",selected.VersionID).Scan(&activeCount);err!=nil{t.Fatal(err)}
	if activeCount!=1{t.Fatalf("active Tool versions=%d; expected exactly one",activeCount)}
	if err:=service.SetToolVersionStatus(ctx,selected.VersionID,"INVALID");err!=ErrToolStateInvalid{t.Fatalf("invalid Tool version transition error=%v",err)}
	if err:=service.SetToolEnabled(ctx,"missing-tool-id",false);err!=ErrToolNotFound{t.Fatalf("missing Tool state update error=%v; want ErrToolNotFound",err)}
	if _,err:=service.ListToolVersions(ctx,"missing-tool-id");err!=ErrToolNotFound{t.Fatalf("missing Tool version history error=%v; want ErrToolNotFound",err)}
	if err:=service.SetToolVersionStatus(ctx,"missing-version-id","ACTIVE");err!=ErrToolVersionNotFound{t.Fatalf("missing Tool version state update error=%v; want ErrToolVersionNotFound",err)}
}
