//go:build integration

package skillruntime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/database/migrate"
	"github.com/shihao101/guiche/migrations"
)

func TestPostgres18ManagedSkillImportReviewAndLifecycle(t *testing.T) {
	databaseURL:=os.Getenv("GQ_TEST_DATABASE_URL")
	if databaseURL=="" { t.Skip("GQ_TEST_DATABASE_URL is not configured") }
	ctx,cancel:=context.WithTimeout(context.Background(),90*time.Second);defer cancel()
	adminPool,err:=pgxpool.New(ctx,databaseURL);if err!=nil{t.Fatal(err)};defer adminPool.Close()
	schema:=fmt.Sprintf("gq_skill_admin_%d",time.Now().UnixNano());quoted:=pgx.Identifier{schema}.Sanitize()
	if _,err:=adminPool.Exec(ctx,"CREATE SCHEMA "+quoted);err!=nil{t.Fatal(err)}
	defer func(){cleanup,cancel:=context.WithTimeout(context.Background(),5*time.Second);defer cancel();_,_=adminPool.Exec(cleanup,"DROP SCHEMA "+quoted+" CASCADE")}()
	cfg,err:=pgxpool.ParseConfig(databaseURL);if err!=nil{t.Fatal(err)}
	cfg.ConnConfig.RuntimeParams["search_path"]=schema
	pool,err:=pgxpool.NewWithConfig(ctx,cfg);if err!=nil{t.Fatal(err)};defer pool.Close()
	if err:=migrate.Run(ctx,pool,migrations.Files);err!=nil{t.Fatalf("apply migrations: %v",err)}
	admin,err:=NewAdmin(pool);if err!=nil{t.Fatal(err)}
	document:=[]byte("---\nname: custom-web-review\ndescription: Review authorized web evidence and coverage gaps.\ndomain: WEB\ncapability: web.passive_review\nversion: 1.0.0\n---\n\n# Review\n\nUse only authorized evidence.\n")
	item,err:=admin.Import(ctx,document);if err!=nil{t.Fatalf("import valid Skill: %v",err)}
	if item.Status!="DISABLED" || item.ValidatorStatus!="VALID" || len(item.ContentHash)!=64 {t.Fatalf("import result=%+v; expected validated but disabled immutable version",item)}
	items,err:=admin.List(ctx);if err!=nil{t.Fatal(err)}
	if len(items)!=1 || items[0].ID!=item.ID {t.Fatalf("managed Skill list=%+v",items)}
	if err:=admin.SetEnabled(ctx,item.ID,true);err!=nil{t.Fatalf("activate reviewed Skill: %v",err)}
	items,err=admin.List(ctx);if err!=nil{t.Fatal(err)}
	if items[0].Status!="ACTIVE" {t.Fatalf("Skill status=%s, want ACTIVE",items[0].Status)}
	if err:=admin.SetEnabled(ctx,item.ID,false);err!=nil{t.Fatalf("disable Skill: %v",err)}
	if _,err:=admin.Import(ctx,document);!errors.Is(err,ErrSkillConflict){t.Fatalf("duplicate Skill import error=%v, want ErrSkillConflict",err)}
	versionTwo:=[]byte("---\\nname: custom-web-review\\ndescription: Review authorized web evidence and coverage gaps.\\ndomain: WEB\\ncapability: web.passive_review\\nversion: 1.0.1\\n---\\n\\n# Review v2\\n\\nUse only authorized evidence and identify missing coverage.\\n")
	updated,err:=admin.Import(ctx,versionTwo);if err!=nil{t.Fatalf("import immutable Skill version upgrade: %v",err)}
	if updated.ID!=item.ID||updated.Version!="1.0.1"||updated.Status!="DISABLED"{t.Fatalf("Skill upgrade result=%+v; expected same Skill ID, v1.0.1 and disabled",updated)}
	versions,err:=admin.ListVersions(ctx,item.ID);if err!=nil{t.Fatal(err)}
	if len(versions)!=2{t.Fatalf("Skill version history count=%d, want 2",len(versions))}
	if err:=admin.SetCurrentVersion(ctx,item.ID,versions[1].ID);err!=nil{t.Fatalf("rollback to previous valid version: %v",err)}
	items,err=admin.List(ctx);if err!=nil{t.Fatal(err)}
	if len(items)!=1||items[0].Version!="1.0.0"||items[0].Status!="DISABLED"{t.Fatalf("Skill rollback state=%+v; expected v1.0.0 disabled",items)}

	invalid:=[]byte("---\nname: invalid-skill\ndescription: invalid domain\ndomain: UNKNOWN\ncapability: web.passive_review\nversion: 1.0.0\n---\n\ninvalid\n")
	if _,err:=admin.Import(ctx,invalid);!errors.Is(err,ErrSkillInvalid){t.Fatalf("invalid Skill import error=%v, want ErrSkillInvalid",err)}
}
