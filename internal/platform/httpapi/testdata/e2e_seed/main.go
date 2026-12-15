// E2E seed helper is kept under testdata and refuses to run outside GQ_ENV=test.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/auth"
)

func main(){
	if os.Getenv("GQ_ENV")!="test" { panic("E2E seed helper requires GQ_ENV=test") }
	databaseURL:=os.Getenv("GQ_DATABASE_URL")
	username:=os.Getenv("GQ_E2E_USERNAME")
	password:=os.Getenv("GQ_E2E_PASSWORD")
	if databaseURL==""||username==""||password=="" {panic("GQ_DATABASE_URL, GQ_E2E_USERNAME and GQ_E2E_PASSWORD are required")}
	ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second);defer cancel()
	pool,err:=pgxpool.New(ctx,databaseURL);if err!=nil{panic(err)};defer pool.Close()
	if err:=pool.Ping(ctx);err!=nil{panic(err)}
	repository,err:=auth.NewPostgresRepository(pool);if err!=nil{panic(err)}
	if _,err:=auth.BootstrapFirstAdministrator(ctx,repository,username,password);err!=nil&&!errors.Is(err,auth.ErrBootstrapAlreadyInitialized){panic(fmt.Errorf("bootstrap E2E administrator: %w",err))}
	fmt.Println("E2E administrator is ready")
}
