// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package casbin

import (
	"context"
	"errors"

	"github.com/casbin/casbin/v3/model"
	gormadapter "github.com/casbin/gorm-adapter/v3"
	"github.com/gblgo/contrib/database"
	"github.com/gblgo/gbl/boot/sdklog"
	"github.com/glebarez/sqlite"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlserver"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// policyLoad forwards request cancellation to the official adapter while
// preserving the enforcer's normal policy loading and diagnostic events.
type policyLoad struct {
	*gormadapter.Adapter
	ctx context.Context
}

func (p policyLoad) LoadPolicy(m model.Model) error {
	return p.LoadPolicyCtx(p.ctx, m)
}

// databaseAdapter uses a private GORM session over Boot's default primary.
// Never migrate, create or close a user-owned database during policy reload.
func (s *service) databaseAdapter() (*gormadapter.Adapter, error) {
	pool, err := database.DefaultDB()
	if err != nil {
		return nil, err
	}
	var dialect gorm.Dialector
	switch s.driver {
	case "mysql":
		dialect = mysql.New(mysql.Config{Conn: pool, SkipInitializeWithVersion: true})
	case "postgres", "pgx":
		dialect = postgres.New(postgres.Config{Conn: pool})
	case "sqlite", "sqlite3":
		dialect = &sqlite.Dialector{Conn: pool}
	case "sqlserver":
		dialect = sqlserver.New(sqlserver.Config{Conn: pool})
	default:
		return nil, errors.New("unsupported Casbin database driver")
	}
	// Casbin reports failures through its redacted SDK callback. Raw GORM
	// diagnostics can contain subject identifiers and private policy values.
	db, err := gorm.Open(dialect, &gorm.Config{DisableAutomaticPing: true, Logger: logger.Discard})
	if err != nil {
		return nil, err
	}
	gormadapter.TurnOffAutoMigrate(db)
	adapter, err := gormadapter.NewAdapterByDB(db)
	if err == nil {
		sdklog.Logger("casbin").Info("Using Casbin GORM adapter on the default primary with migrations disabled")
	}
	return adapter, err
}
