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
	"sync/atomic"
	"testing"
	"time"
)

type testDriver struct{}
type testConn struct {
	driver.Conn
	dsn string
}

var closed atomic.Int32

func (testDriver) Open(dsn string) (driver.Conn, error) {
	return &testConn{dsn: dsn}, nil
}
func (c *testConn) Close() error { closed.Add(1); return nil }
func (c *testConn) Ping(ctx context.Context) error {
	switch c.dsn {
	case "valid":
		return nil
	case "timeout":
		<-ctx.Done()
		return ctx.Err()
	default:
		return errors.New("secret: " + c.dsn)
	}
}
func init() { sql.Register("gbltest", testDriver{}) }

func TestPool(t *testing.T) {
	t.Setenv("TEST_SQL_DSN", "valid")
	ctx := t.Context()
	c, err := component(options{Driver: "gbltest", DSN: "${TEST_SQL_DSN}", Timeout: time.Second, MaxOpen: 4})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DB(); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if err := c.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer c.Close(ctx)
	db, err := DB()
	if err != nil || db.Stats().MaxOpenConnections != 4 {
		t.Fatal("missing pool or wrong max connections", err)
	}
	if err := c.Check(ctx); err != nil {
		t.Fatal(err)
	}
	before := closed.Load()
	for range 2 {
		if err := c.Close(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if closed.Load() != before+1 || db.Ping() == nil {
		t.Fatal("pool was not closed exactly once")
	}
	if _, err := DB(); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
}

func TestFailedStart(t *testing.T) {
	if _, err := component(options{Driver: "gbltest", DSN: "valid", Timeout: time.Second, seataMode: "at"}); err == nil {
		t.Fatal("Seata AT must not silently use an unsupported driver")
	}
	for _, dsn := range []string{"secret-password", "timeout"} {
		c, err := component(options{Driver: "gbltest", DSN: dsn, Timeout: 20 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		err = c.Start(t.Context())
		if err == nil || strings.Contains(err.Error(), "secret-password") {
			t.Fatalf("unsafe startup result: %v", err)
		}
		if dsn == "timeout" && !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		if _, err := DB(); !errors.Is(err, ErrUnavailable) {
			t.Fatal("failed pool published")
		}
		if err := c.Close(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestInvalidOptions(t *testing.T) {
	for _, change := range []func(*options){
		func(o *options) { o.DSN = "" },
		func(o *options) { o.Driver = "unregistered" },
		func(o *options) { o.Timeout = 0 },
		func(o *options) { o.MaxOpen = -1 },
		func(o *options) { o.MaxIdle = new(-1) },
		func(o *options) { o.MaxOpen = 1; o.MaxIdle = new(2) },
		func(o *options) { o.Lifetime = -1 },
		func(o *options) { o.IdleTime = -1 },
	} {
		o := options{Driver: "gbltest", DSN: "valid", Timeout: time.Second}
		change(&o)
		if _, err := component(o); err == nil {
			t.Fatalf("accepted invalid options: %+v", o)
		}
	}
}
