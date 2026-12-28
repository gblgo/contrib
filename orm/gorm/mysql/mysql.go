// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

// Package mysql registers the mysql SQL driver and its native GORM dialect.
package mysql

import (
	"database/sql"

	"github.com/gblgo/contrib/orm/gorm/internal/dialect"
	"github.com/gblgo/gbl/boot/sdklog"
	driver "github.com/go-sql-driver/mysql"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

func init() {
	dialect.Logging["mysql"] = func() error { return driver.SetLogger(sdklog.Logger("mysql")) }
	dialect.Drivers["mysql"] = func(pool *sql.DB) gorm.Dialector {
		return mysql.New(mysql.Config{Conn: pool})
	}
}
