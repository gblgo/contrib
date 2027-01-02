// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gblgo/gbl/requestscope"
)

// A local SQL driver exercises pool checks and routing without a network dependency.
type routingDriver struct{}
type routingConn struct {
	driver.Conn
	dsn string
}

func (routingDriver) Open(dsn string) (driver.Conn, error) { return &routingConn{dsn: dsn}, nil }
func (c *routingConn) Close() error                        { return nil }
func (c *routingConn) Ping(ctx context.Context) error {
	if c.dsn == "offline" {
		return errors.New("offline")
	}
	return ctx.Err()
}

const testDriverName = "gbl_test_routing"

func init() { sql.Register(testDriverName, routingDriver{}) }

func TestPoolPlan(t *testing.T) {
	t.Setenv("GBL_TEST_DATA_SOURCE", "primary")
	o := options{Driver: testDriverName, Timeout: time.Second, DSN: "${GBL_TEST_DATA_SOURCE}", Sources: map[string]sourceOptions{"report": {DSN: "report-primary", Replicas: []string{"replica"}}}}
	plan, err := o.plan()
	if err != nil || len(plan) != 3 || plan[0].dsn != "primary" || plan[2].driver != testDriverName || plan[2].replica != 1 {
		t.Fatalf("plan=%v err=%v", plan, err)
	}
	for _, change := range []func(*options){
		func(v *options) { v.Replicas = []string{"primary"} },
		func(v *options) { v.MaxOpen = 2; v.MaxIdle = new(3) },
		func(v *options) { v.Driver = "unknown-driver" },
		func(v *options) { v.Sources = map[string]sourceOptions{"default": {}} },
		func(v *options) { v.Sources = map[string]sourceOptions{"bad name": {}} },
		func(v *options) { v.DSN = " " },
		func(v *options) { v.Timeout = 0 },
	} {
		bad := o
		change(&bad)
		if _, err = bad.plan(); err == nil {
			t.Error("accepted invalid datasource")
		}
	}
	spec := poolSpec{driver: "sqlite3", dsn: ":memory:?_busy_timeout=50"}
	if err := spec.validate(options{}); err != nil || spec.maxOpen != 1 {
		t.Fatal(spec, err)
	}
	if err := spec.validate(options{MaxOpen: 2}); err == nil {
		t.Fatal("accepted volatile multi-connection database")
	}
}

func TestRoutingWithHealthAndTransactions(t *testing.T) {
	opts := options{Timeout: time.Second, Driver: testDriverName, DSN: "primary", Replicas: []string{"offline", "online"}, Sources: map[string]sourceOptions{"report": {DSN: "report-primary"}}}
	c, err := component(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(t.Context())
	if err := c.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := c.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	primary, err := DefaultDB()
	if err != nil {
		t.Fatal(err)
	}
	replicas, err := ReplicaPools()
	if err != nil || len(replicas) != 2 {
		t.Fatal(replicas, err)
	}
	check := func(want *sql.DB) error {
		db, err := ReadDB()
		if err != nil || db != want {
			t.Errorf("read db=%p want=%p err=%v", db, want, err)
		}
		return nil
	}
	check(replicas[1])
	if err := WithPrimary(func() error { return check(primary) }); err != nil {
		t.Fatal(err)
	}
	if err := WithSource("report", func() error {
		db, err := DB()
		if err != nil || db == primary || SourceName() != "report" {
			t.Fatal("wrong source")
		}
		if d, err := DefaultDB(); err != nil || d != primary {
			t.Error("default changed")
		}
		return check(db)
	}); err != nil {
		t.Fatal(err)
	}
	if SourceName() != DefaultSource {
		t.Fatal("source scope leaked")
	}
	for _, key := range []any{GlobalTxKey{}, LocalTxKey{}} {
		ctx := context.WithValue(t.Context(), key, true)
		requestscope.Snapshot{}.RunRequest(func() context.Context { return ctx }, func() {
			check(primary)
			if err := WithSource("report", func() error { return nil }); err == nil {
				t.Error("transaction switched source")
			}
		})
	}
	check(replicas[1])
	if err := c.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadDB(); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if err := c.Check(t.Context()); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
}

func TestFailedStartRemainsUnavailable(t *testing.T) {
	o := options{Timeout: time.Second, Driver: testDriverName, DSN: "offline"}
	c, err := component(o)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(t.Context())
	err = c.Start(t.Context())
	if err == nil || strings.Contains(err.Error(), "offline") {
		t.Fatalf("unexpected startup error: %v", err)
	}
	if _, err := DB(); !errors.Is(err, ErrUnavailable) {
		t.Error(err)
	}
}
