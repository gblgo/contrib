// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

// Package postgres registers the pgx SQL driver and its native GORM dialect.
package postgres

import (
	"database/sql"

	"github.com/gblgo/contrib/orm/gorm/internal/dialect"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func init() {
	dialect.Drivers["pgx"] = func(pool *sql.DB) gorm.Dialector {
		return postgres.New(postgres.Config{Conn: pool})
	}
}
