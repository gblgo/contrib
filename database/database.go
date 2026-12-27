// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

// Package database manages one standard database/sql pool with GBL Boot.
// Import the desired SQL driver or its GORM adapter in the application.
package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gblgo/gbl/boot"
)

// ErrUnavailable means the datasource is disabled, starting or closed.
var ErrUnavailable = errors.New("database: datasource unavailable")

var active atomic.Pointer[sql.DB]

// LocalTxKey marks a live, adapter-owned local transaction in the synchronous
// context. Only its owner may use the value. A coordinator can check for an
// existing transaction before starting a new global one.
type LocalTxKey struct{}

func init() { boot.Register("datasource", configure) }

// DB returns the shared native pool. Boot owns Close.
func DB() (*sql.DB, error) {
	db := active.Load()
	if db == nil {
		return nil, ErrUnavailable
	}
	return db, nil
}

type options struct {
	Driver   string
	DSN      string
	MaxOpen  int           `yaml:"max-open-conns"`
	MaxIdle  *int          `yaml:"max-idle-conns"`
	Lifetime time.Duration `yaml:"conn-max-lifetime"`
	IdleTime time.Duration `yaml:"conn-max-idle-time"`
	Timeout  time.Duration
	seataAT  bool
}

func configure(cfg boot.Config) (boot.Component, error) {
	o := options{Timeout: 3 * time.Second}
	if err := cfg.Bind("", &o); err != nil {
		return boot.Component{}, err
	}
	if err := cfg.Bind("cloud.seata.enabled", &o.seataAT); err != nil {
		return boot.Component{}, err
	}
	return component(o)
}

func component(o options) (boot.Component, error) {
	if o.seataAT && o.Driver != "mysql" {
		return boot.Component{}, errors.New("database: Seata AT requires the mysql datasource")
	}
	if !slices.Contains(sql.Drivers(), o.Driver) {
		return boot.Component{}, fmt.Errorf("database: unknown gbl.datasource.driver %q, check the SQL driver import", o.Driver)
	}
	// Resolve a whole DSN reference once, before the driver parses it.
	// Leave embedded dollar signs in literal connection strings untouched.
	if key, ok := strings.CutPrefix(o.DSN, "${"); ok && strings.HasSuffix(key, "}") {
		o.DSN = os.Getenv(strings.TrimSuffix(key, "}"))
	}
	if strings.TrimSpace(o.DSN) == "" {
		return boot.Component{}, errors.New("database: set gbl.datasource.dsn or GBL_DATASOURCE_DSN")
	}
	if o.Timeout <= 0 || o.Lifetime < 0 || o.IdleTime < 0 {
		return boot.Component{}, errors.New("database: timeout must be positive and connection lifetimes nonnegative")
	}
	if o.MaxOpen < 0 || (o.MaxIdle != nil && (*o.MaxIdle < 0 || o.MaxOpen > 0 && *o.MaxIdle > o.MaxOpen)) {
		return boot.Component{}, errors.New("database: invalid max-open-conns or max-idle-conns")
	}
	// An unshared SQLite in-memory database lives on a single connection.
	if o.Driver == "sqlite3" && (o.DSN == ":memory:" || strings.HasPrefix(o.DSN, ":memory:?")) {
		if o.MaxOpen > 1 || (o.MaxIdle != nil && *o.MaxIdle != 1) || o.Lifetime != 0 || o.IdleTime != 0 {
			return boot.Component{}, errors.New("database: sqlite3 :memory: requires one persistent connection")
		}
		o.MaxOpen = 1
	}

	var pool *sql.DB
	ping := func(ctx context.Context) error {
		if pool == nil {
			return ErrUnavailable
		}
		ctx, cancel := context.WithTimeout(ctx, o.Timeout)
		defer cancel()
		err := pool.PingContext(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			// Driver errors can contain credentials or the entire DSN.
			return fmt.Errorf("database: %s ping failed, check connectivity and credentials", o.Driver)
		}
		return nil
	}
	return boot.Component{
		Start: func(ctx context.Context) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			driver := o.Driver
			if o.seataAT {
				// The official Seata SDK registers its driver at startup.
				// Keep mysql as the GORM dialect. Never fall back to plain SQL.
				driver = "seata-at-mysql"
			}
			db, err := sql.Open(driver, o.DSN)
			if err != nil {
				return fmt.Errorf("database: cannot open %s, check gbl.datasource.dsn", o.Driver)
			}
			// Keep the handle available for startup rollback. Only publish
			// it to callers once the configured pool passes its first ping.
			pool = db
			db.SetMaxOpenConns(o.MaxOpen)
			if o.MaxIdle != nil {
				db.SetMaxIdleConns(*o.MaxIdle)
			}
			db.SetConnMaxLifetime(o.Lifetime)
			db.SetConnMaxIdleTime(o.IdleTime)
			if err := ping(ctx); err != nil {
				return err
			}
			if !active.CompareAndSwap(nil, db) {
				return errors.New("database: datasource already started")
			}
			return nil
		},
		Check: ping,
		Close: func(context.Context) error {
			if pool == nil {
				return nil
			}
			db := pool
			pool = nil
			active.CompareAndSwap(db, nil)
			return db.Close()
		},
	}, nil
}
