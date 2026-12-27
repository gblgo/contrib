// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

// Package sqlite registers the sqlite3 SQL driver and its native GORM dialect.
package sqlite

import (
	"database/sql"

	"github.com/gblgo/contrib/orm/gorm/internal/dialect"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func init() {
	dialect.Drivers["sqlite3"] = func(pool *sql.DB) gorm.Dialector {
		return sqlite.New(sqlite.Config{Conn: pool})
	}
}
