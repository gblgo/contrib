// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

// Package database manages named database/sql pools and read replicas with GBL Boot.
// Import the desired SQL driver or its GORM adapter in the application.
package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gblgo/gbl/boot"
	"github.com/gblgo/gbl/boot/sdklog"
)

// ErrUnavailable means the datasource is disabled, starting or closed.
var ErrUnavailable = errors.New("database: datasource unavailable")

var active atomic.Pointer[registry]

// LocalTxKey marks a live, adapter-owned local transaction in the synchronous
// context. Only its owner may use the value. A coordinator can check for an
// existing transaction before starting a new global one.
type LocalTxKey struct{}

func init() { boot.Register("datasource", configure) }

// sourceOptions inherits the default driver and pool limits. A named source
// always needs its own primary DSN, even if it has only one connection.
type sourceOptions struct {
	Driver   string
	DSN      string
	Replicas []string
}

type options struct {
	Sources   map[string]sourceOptions
	Replicas  []string
	Driver    string
	DSN       string
	MaxOpen   int           `yaml:"max-open-conns"`
	MaxIdle   *int          `yaml:"max-idle-conns"`
	Lifetime  time.Duration `yaml:"conn-max-lifetime"`
	IdleTime  time.Duration `yaml:"conn-max-idle-time"`
	Timeout   time.Duration
	seataMode string
}

var seataDriver func(mode, driver string) (string, error)

// ConfigureSeataXAPool keeps a rolled-back XA session out of subsequent branches.
// Seata Go v2.2.0 clears its rollback flag in Close but not in ResetSession.
// A positive lifetime also expires connections handed directly to waiting callers
// when the pool is full. It does not interrupt an active transaction.
func ConfigureSeataXAPool(db *sql.DB) {
	db.SetMaxIdleConns(0)
	db.SetConnMaxLifetime(time.Nanosecond)
	sdklog.Logger("database").Info("Seata XA connection reuse disabled to isolate branch rollbacks")
}

// RegisterSeataDriver lets the optional adapter select its SDK driver without
// making applications that only use database/sql import Seata.
func RegisterSeataDriver(resolve func(mode, driver string) (string, error)) {
	if resolve == nil || seataDriver != nil {
		panic("database: invalid or duplicate Seata driver resolver")
	}
	seataDriver = resolve
}

func configure(cfg boot.Config) (boot.Component, error) {
	o := options{Timeout: 3 * time.Second}
	if err := cfg.Bind("", &o); err != nil {
		return boot.Component{}, err
	}
	var enabled bool
	if err := cfg.Bind("cloud.seata.enabled", &enabled); err != nil {
		return boot.Component{}, err
	}
	if enabled {
		o.seataMode = "at"
		if err := cfg.Bind("cloud.seata.mode", &o.seataMode); err != nil {
			return boot.Component{}, err
		}
		if o.seataMode == "" {
			return boot.Component{}, errors.New("database: empty Seata mode")
		}
	}
	return component(o)
}

// ConfiguredDrivers lets ORM adapters validate dialects and install SDK
// logging before Boot opens any pool. Connection strings stay private.
func ConfiguredDrivers(cfg boot.Config) (map[string]string, error) {
	var driver string
	if err := cfg.Bind("datasource.driver", &driver); err != nil {
		return nil, err
	}
	var sources map[string]sourceOptions
	if err := cfg.Bind("datasource.sources", &sources); err != nil {
		return nil, err
	}
	drivers := map[string]string{DefaultSource: driver}
	for name, src := range sources {
		if src.Driver == "" {
			src.Driver = driver
		}
		drivers[name] = src.Driver
	}
	return drivers, nil
}

type poolSpec struct {
	name    string
	driver  string
	dsn     string
	replica int
	maxOpen int
}

var sourceName = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]*$`)

func (o options) plan() ([]poolSpec, error) {
	if o.Timeout <= 0 || o.Lifetime < 0 || o.IdleTime < 0 {
		return nil, errors.New("database: timeout must be positive and connection lifetimes nonnegative")
	}
	if o.MaxOpen < 0 || (o.MaxIdle != nil && (*o.MaxIdle < 0 || o.MaxOpen > 0 && *o.MaxIdle > o.MaxOpen)) {
		return nil, errors.New("database: invalid max-open-conns or max-idle-conns")
	}
	sources := maps.Clone(o.Sources)
	if sources == nil {
		sources = make(map[string]sourceOptions)
	}
	if _, exists := sources[DefaultSource]; exists {
		return nil, errors.New("database: sources.default is reserved for the top-level datasource")
	}
	sources[DefaultSource] = sourceOptions{Driver: o.Driver, DSN: o.DSN, Replicas: o.Replicas}
	var plan []poolSpec
	for _, name := range slices.Sorted(maps.Keys(sources)) {
		src := sources[name]
		if !sourceName.MatchString(name) {
			return nil, errors.New("database: invalid source name")
		}
		if src.Driver == "" {
			src.Driver = o.Driver
		}
		if !slices.Contains(sql.Drivers(), src.Driver) {
			return nil, fmt.Errorf("database: unknown driver for source %s, check the SQL driver import", name)
		}
		seen := make(map[string]bool)
		for index, dsn := range append([]string{src.DSN}, src.Replicas...) {
			spec := poolSpec{name: name, driver: src.Driver, dsn: dsn, replica: index, maxOpen: o.MaxOpen}
			if err := spec.validate(o); err != nil {
				return nil, fmt.Errorf("database: source %s pool %d: %w", name, index, err)
			}
			if seen[spec.dsn] {
				return nil, fmt.Errorf("database: duplicate DSN in source %s", name)
			}
			seen[spec.dsn] = true
			plan = append(plan, spec)
		}
	}
	return plan, nil
}

func (p *poolSpec) validate(o options) error {
	// Resolve a whole DSN reference once, before the driver parses it.
	// Leave embedded dollar signs in literal connection strings untouched.
	if key, ok := strings.CutPrefix(p.dsn, "${"); ok && strings.HasSuffix(key, "}") {
		p.dsn = os.Getenv(strings.TrimSuffix(key, "}"))
	}
	if strings.TrimSpace(p.dsn) == "" {
		return errors.New("missing DSN or environment variable")
	}
	// An unshared SQLite in-memory database lives on a single connection.
	if p.driver == "sqlite3" && (p.dsn == ":memory:" || strings.HasPrefix(p.dsn, ":memory:?")) {
		if p.replica != 0 || o.MaxOpen > 1 || (o.MaxIdle != nil && *o.MaxIdle != 1) || o.Lifetime != 0 || o.IdleTime != 0 {
			return errors.New("sqlite3 :memory: requires one persistent primary connection")
		}
		p.maxOpen = 1
	}
	return nil
}

func component(o options) (boot.Component, error) {
	var primaryDriver string
	if o.seataMode != "" {
		if seataDriver == nil {
			return boot.Component{}, errors.New("database: import the Seata adapter before enabling distributed transactions")
		}
		driver, err := seataDriver(o.seataMode, o.Driver)
		if err != nil {
			return boot.Component{}, err
		}
		primaryDriver = driver
	}
	plan, err := o.plan()
	if err != nil {
		return boot.Component{}, err
	}
	var pools *registry
	return boot.Component{
		RequestContext: true,
		Start: func(ctx context.Context) error {
			pools = &registry{sources: make(map[string]*source), timeout: o.Timeout}
			for _, spec := range plan {
				if err := ctx.Err(); err != nil {
					return err
				}
				driver := spec.driver
				// Only the default primary joins the SDK's SQL resource manager.
				seataPrimary := primaryDriver != "" && spec.name == DefaultSource && spec.replica == 0
				if seataPrimary {
					driver = primaryDriver
				}
				db, err := sql.Open(driver, spec.dsn)
				if err != nil {
					return fmt.Errorf("database: cannot open source %s pool %d, check its DSN", spec.name, spec.replica)
				}
				// Record ownership immediately for Boot's startup rollback.
				pools.add(spec, db)
				db.SetMaxOpenConns(spec.maxOpen)
				if o.MaxIdle != nil {
					db.SetMaxIdleConns(*o.MaxIdle)
				}
				db.SetConnMaxLifetime(o.Lifetime)
				db.SetConnMaxIdleTime(o.IdleTime)
				if seataPrimary && strings.EqualFold(o.seataMode, "xa") {
					ConfigureSeataXAPool(db)
				}
			}
			if err := pools.startChecks(ctx); err != nil {
				return err
			}
			if !active.CompareAndSwap(nil, pools) {
				return errors.New("database: datasource already started")
			}
			sdklog.Logger("database").Infof("Opened %d data source(s) and %d replica pool(s)", len(pools.sources), len(plan)-len(pools.sources))
			return nil
		},
		Check: func(ctx context.Context) error {
			if pools == nil {
				return ErrUnavailable
			}
			return pools.check(ctx)
		},
		Close: func(context.Context) error {
			if pools == nil {
				return nil
			}
			old := pools
			pools = nil
			active.CompareAndSwap(old, nil)
			return old.close()
		},
	}, nil
}
