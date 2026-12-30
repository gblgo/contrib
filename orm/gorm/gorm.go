// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

// Package gorm attaches GORM to the datasource owned by GBL Boot.
package gorm

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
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

type sessions map[string]*sdk.DB

var active atomic.Pointer[sessions]

func init() { boot.Register("orm.gorm", configure, "datasource") }

// DB returns a native GORM session bound to the current request. Obtain a
// session for each operation or transaction, never cache it across requests.
func DB() (*sdk.DB, error) {
	all := active.Load()
	if all == nil {
		return nil, ErrUnavailable
	}
	db := (*all)[database.SourceName()]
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
	drivers, err := database.ConfiguredDrivers(cfg)
	if err != nil {
		return boot.Component{}, err
	}
	names := slices.Sorted(maps.Keys(drivers))
	installed := make(map[string]bool)
	for _, name := range names {
		driver := drivers[name]
		if dialect.Drivers[driver] == nil {
			return boot.Component{}, fmt.Errorf("gorm: no dialect for %q, import the matching github.com/gblgo/contrib/orm/gorm driver package", driver)
		}
		if install := dialect.Logging[driver]; install != nil && !installed[driver] {
			if err := install(); err != nil {
				return boot.Component{}, err
			}
			installed[driver] = true
		}
	}
	all := make(sessions, len(drivers))
	return boot.Component{
		RequestContext: true,
		Start: func(ctx context.Context) error {
			for _, name := range names {
				if err := ctx.Err(); err != nil {
					return err
				}
				if err := all.open(name, drivers[name]); err != nil {
					return err
				}
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if !active.CompareAndSwap(nil, &all) {
				return errors.New("gorm: already started")
			}
			return nil
		},
		Close: func(context.Context) error {
			// The datasource is the sole owner of every underlying pool.
			active.CompareAndSwap(&all, nil)
			return nil
		},
	}, nil
}

// open keeps the primary as the base connection for writes, transactions and migrations.
func (all sessions) open(name, driver string) error {
	open := dialect.Drivers[driver]
	return database.WithSource(name, func() error {
		pool, err := database.DB()
		if err != nil {
			return err
		}
		conn, err := sdk.Open(open(pool), &sdk.Config{DisableAutomaticPing: true, Logger: ormLogger(logger.Warn)})
		if err != nil {
			return fmt.Errorf("gorm: failed to initialize %s dialect for %s", driver, name)
		}
		if err := routeReads(conn, pool, name); err != nil {
			return err
		}
		all[name] = conn
		return nil
	})
}
