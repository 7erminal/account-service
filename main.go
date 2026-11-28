package main

import (
	"context"
	"os"

	"account_service/observability"
	_ "account_service/routers"

	"github.com/beego/beego/v2/client/orm"
	beego "github.com/beego/beego/v2/server/web"
	_ "github.com/go-sql-driver/mysql"
	trace "github.com/msys/go-common/trace"
)

func main() {
	observability.Configure()
	sqlConn, err := beego.AppConfig.String("sqlconn")
	if err != nil {
		trace.Logger(context.Background(), observability.Service).Error("missing database configuration")
		os.Exit(1)
	}
	if err := orm.RegisterDataBase("default", "mysql", sqlConn); err != nil {
		trace.Logger(context.Background(), observability.Service).Error("database registration failed")
		os.Exit(1)
	}
	if beego.BConfig.RunMode == "dev" {
		beego.BConfig.WebConfig.DirectoryIndex = true
		beego.BConfig.WebConfig.StaticDir["/swagger"] = "swagger"
	}
	// ORM debug may disclose SQL parameters: never enable it, including in production.
	orm.Debug = false
	beego.InsertFilter("/*", beego.BeforeRouter, observability.BeforeRouter)
	beego.RunWithMiddleWares("", observability.Middleware)
}
