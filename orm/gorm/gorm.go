// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

// Package gorm attaches GORM to the datasource owned by GBL Boot.
package gorm

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"

	"github.com/gblgo/contrib/database"
	"github.com/gblgo/contrib/orm/gorm/internal/dialect"
	"github.com/gblgo/gbl/boot"
	"github.com/gblgo/gbl/requestscope"
	sdk "gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// ErrUnavailable means the ORM is disabled, starting or closed.
var ErrUnavailable = errors.New("gorm: component unavailable")

var active atomic.Pointer[sdk.DB]

func init() { boot.Register("orm.gorm", configure, "datasource") }

// DB returns a native GORM session bound to the current request. Obtain a
// session for each operation or transaction, never cache it across requests.
func DB() (*sdk.DB, error) {
	db := active.Load()
	if db == nil {
		return nil, ErrUnavailable
	}
	ctx := requestscope.Context()
	if tx, ok := ctx.Value(database.LocalTxKey{}).(*sdk.DB); ok {
		db = tx
	}
	return db.WithContext(ctx), nil
}

// Transaction runs fn in GORM's local transaction. Nested calls use GORM
// savepoints. A detached task never inherits the live connection.
func Transaction(fn func() error) error {
	db, err := DB()
	if err != nil {
		return err
	}
	parent := db.Statement.Context
	return db.Transaction(func(tx *sdk.DB) error {
		// A nested call must restore its parent session when the savepoint
		// ends, including when the callback panics.
		ctx := context.WithValue(parent, database.LocalTxKey{}, tx)
		var result error
		requestscope.Capture().RunRequest(func() context.Context { return ctx }, func() {
			result = fn()
		})
		if result != nil {
			return result
		}
		// A canceled request must not commit a callback that returned nil.
		return ctx.Err()
	})
}

func configure(cfg boot.Config) (boot.Component, error) {
	// Credentials and pool settings have a single owner, gbl.datasource.
	if err := cfg.Bind("", &struct{}{}); err != nil {
		return boot.Component{}, err
	}
	var driver string
	if err := cfg.Bind("datasource.driver", &driver); err != nil {
		return boot.Component{}, err
	}
	if install := dialect.Logging[driver]; install != nil {
		if err := install(); err != nil {
			return boot.Component{}, err
		}
	}
	return component(driver)
}

func component(driver string) (boot.Component, error) {
	open := dialect.Drivers[driver]
	if open == nil {
		return boot.Component{}, fmt.Errorf("gorm: no dialect for %q, import the matching github.com/gblgo/contrib/orm/gorm driver package", driver)
	}
	var db *sdk.DB
	return boot.Component{
		RequestContext: true,
		Start: func(ctx context.Context) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			pool, err := database.DB()
			if err != nil {
				return err
			}
			// The dependency has already performed a bounded PingContext.
			conn, err := sdk.Open(open(pool), &sdk.Config{DisableAutomaticPing: true, Logger: ormLogger(logger.Warn)})
			if err != nil {
				return fmt.Errorf("gorm: failed to initialize %s dialect", driver)
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if !active.CompareAndSwap(nil, conn) {
				return errors.New("gorm: already started")
			}
			db = conn
			return nil
		},
		Close: func(context.Context) error {
			// Only the datasource closes the underlying *sql.DB.
			if db != nil {
				active.CompareAndSwap(db, nil)
			}
			return nil
		},
	}, nil
}
