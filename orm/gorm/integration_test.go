// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

//go:build cgo

package gorm_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gblgo/contrib/database"
	orm "github.com/gblgo/contrib/orm/gorm"
	_ "github.com/gblgo/contrib/orm/gorm/mysql"
	_ "github.com/gblgo/contrib/orm/gorm/postgres"
	_ "github.com/gblgo/contrib/orm/gorm/sqlite"
	"github.com/gblgo/gbl"
	"github.com/gblgo/gbl/boot"
	"github.com/gblgo/gbl/requestscope"
	"gorm.io/gorm"
)

// Each Boot lifecycle needs its own process. Only the SQLite test runs
// unconditionally. External tests use a session-local temporary table.
func TestSharedPool(t *testing.T) {
	if os.Getenv("GBL_TEST_DB_CHILD") == "1" {
		runPool(t)
		return
	}
	for _, tc := range []struct {
		name, driver, dsn string
	}{
		{"sqlite3", "sqlite3", ":memory:"},
		{"sql-only", "sqlite3", ":memory:"},
		{"disabled", "unregistered", "invalid"},
		{"mysql", "mysql", os.Getenv("GBL_TEST_MYSQL_DSN")},
		{"pgx", "pgx", os.Getenv("GBL_TEST_POSTGRES_DSN")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.dsn == "" {
				t.Skip("no test DSN supplied")
			}
			cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestSharedPool$", "-test.timeout=30s")
			cmd.Dir = t.TempDir()
			for _, kv := range os.Environ() {
				if !strings.HasPrefix(kv, "GBL_") {
					cmd.Env = append(cmd.Env, kv)
				}
			}
			cmd.Env = append(cmd.Env, "GBL_TEST_DB_CHILD=1", "GBL_DATASOURCE_DRIVER="+tc.driver, "GBL_DATASOURCE_DSN="+tc.dsn)
			if tc.name == "sql-only" || tc.name == "disabled" {
				cmd.Env = append(cmd.Env, "GBL_ORM_GORM_ENABLED=false")
			}
			if tc.name == "disabled" {
				cmd.Env = append(cmd.Env, "GBL_DATASOURCE_ENABLED=false")
			}
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
		})
	}
}

type item struct {
	ID int64 `gorm:"primaryKey;autoIncrement:false"`
}

func (item) TableName() string { return "gbl_test_items" }

func runPool(t *testing.T) {
	config := `gbl:
  server:
    port: 0
  datasource:
    enabled: true
    max-open-conns: 1
    max-idle-conns: 1
    timeout: 3s
  orm:
    gorm:
      enabled: true
`
	if err := os.WriteFile("application.yaml", []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := orm.DB(); !errors.Is(err, orm.ErrUnavailable) {
		t.Fatal(err)
	}
	gbl.RegisterRoutes(nil)
	done := make(chan struct{})
	go func() { defer close(done); gbl.Run() }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		if err := gbl.Shutdown(ctx); err != nil {
			t.Error(err)
		}
		select {
		case <-done:
		case <-ctx.Done():
			t.Fatal("shutdown timed out")
		}
		if _, err := orm.DB(); !errors.Is(err, orm.ErrUnavailable) {
			t.Error("ORM still published")
		}
		if _, err := database.DB(); !errors.Is(err, database.ErrUnavailable) {
			t.Error("pool still published")
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for {
		if _, ready, err := boot.Health(ctx); ready && err == nil {
			break
		}
		select {
		case <-time.After(10 * time.Millisecond):
		case <-ctx.Done():
			t.Fatal("database did not become ready")
		}
	}
	pool, err := database.DB()
	if os.Getenv("GBL_DATASOURCE_ENABLED") == "false" {
		if !errors.Is(err, database.ErrUnavailable) {
			t.Fatal("disabled datasource published")
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	db, err := orm.DB()
	if os.Getenv("GBL_ORM_GORM_ENABLED") == "false" {
		if !errors.Is(err, orm.ErrUnavailable) || pool.PingContext(ctx) != nil {
			t.Fatal("expected SQL without GORM")
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if underlying, err := db.DB(); err != nil || underlying != pool || pool.Stats().MaxOpenConnections != 1 {
		t.Fatal("ORM did not reuse the configured pool", err)
	}
	if _, err := pool.ExecContext(ctx, "CREATE TEMPORARY TABLE gbl_test_items (id INTEGER PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	write := func(tx *gorm.DB) error { return tx.Table("gbl_test_items").Create(map[string]any{"id": 42}).Error }
	abort := errors.New("rollback")
	if err := db.Transaction(func(tx *gorm.DB) error {
		if err := write(tx); err != nil {
			return err
		}
		return abort
	}); !errors.Is(err, abort) {
		t.Fatal(err)
	}
	if err := db.Transaction(write); err != nil {
		t.Fatal(err)
	}
	var id int
	if err := pool.QueryRowContext(ctx, "SELECT id FROM gbl_test_items").Scan(&id); err != nil || id != 42 {
		t.Fatal("cross-API read", id, err)
	}
	items := orm.NewMapper[item, int64]()
	// A raw GORM call and a Mapper must share the transaction, even if
	// separated by another request or a detached callback on the same worker.
	if err := orm.Transaction(func() error {
		session, err := orm.DB()
		if err != nil {
			return err
		}
		if session.Statement.ConnPool == pool {
			t.Fatal("transaction did not bind")
		}
		requestscope.Capture().Run(func() {
			s, err := orm.DB()
			if err != nil || s.Statement.ConnPool != pool {
				t.Fatal("detached task inherited a transaction", err)
			}
		})
		if err := items.Insert(&item{ID: 43}); err != nil {
			return err
		}
		var row item
		if err := session.Take(&row, 43).Error; err != nil {
			return err
		}
		return abort
	}); !errors.Is(err, abort) {
		t.Fatal(err)
	}
	if n, err := items.Count(); err != nil || n != 1 {
		t.Fatal("local rollback", n, err)
	}

	var writes sync.WaitGroup
	for i := range int64(16) {
		writes.Go(func() {
			err := orm.Transaction(func() error {
				if err := items.Insert(&item{ID: 100 + i}); err != nil {
					return err
				}
				if i%2 == 0 {
					return abort
				}
				return nil
			})
			if (i%2 == 0 && !errors.Is(err, abort)) || (i%2 == 1 && err != nil) {
				t.Errorf("transaction %d: %v", i, err)
			}
		})
	}
	writes.Wait()
	rows, err := items.List()
	if err != nil || len(rows) != 9 {
		t.Fatal("mixed transaction results", rows, err)
	}
	for i, row := range rows[1:] {
		if row.ID != 101+int64(i)*2 {
			t.Fatal("committed wrong transaction", rows)
		}
	}

	canceled, stop := context.WithCancel(ctx)
	stop()
	requestscope.Snapshot{}.RunRequest(func() context.Context { return canceled }, func() {
		session, err := orm.DB()
		if err != nil {
			t.Fatal(err)
		}
		if err := session.Raw("SELECT 1").Scan(&id).Error; !errors.Is(err, context.Canceled) {
			t.Fatal("request cancellation ignored", err)
		}
	})
	// Reserving the sole connection forces a bounded health-check timeout.
	conn, err := pool.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	deadline, end := context.WithTimeout(ctx, 30*time.Millisecond)
	defer end()
	_, ready, err := boot.Health(deadline)
	conn.Close()
	if ready || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("expected readiness timeout", err)
	}
	if _, ready, err := boot.Health(ctx); !ready || err != nil {
		t.Fatal("did not recover", err)
	}
}
