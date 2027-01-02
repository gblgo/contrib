// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package postgres

import (
	"database/sql"
	"testing"

	"github.com/gblgo/contrib/orm/gorm/internal/dialect"
	driver "gorm.io/driver/postgres"
)

func TestDialectUsesBootPool(t *testing.T) {
	factory := dialect.Drivers["pgx"]
	if factory == nil {
		t.Fatal("driver not registered")
	}
	pool := new(sql.DB)
	native, ok := factory(pool).(*driver.Dialector)
	if !ok || native.Conn != pool {
		t.Fatal("dialect replaced the configured pool")
	}

}
