// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package redis

import (
	"context"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"testing"
	"time"

	"github.com/gblgo/gbl/requestscope"
)

func TestOptionsAndDisabledClient(t *testing.T) {
	if _, err := Client(); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if _, err := Get("absent"); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if err := Set("absent", "value", 0); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if _, err := Del("absent"); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	for _, o := range []options{
		{Addr: "127.0.0.1:0", PoolSize: 2, Timeout: time.Second},
		{Addr: "127.0.0.1:6379", PoolSize: 0, Timeout: time.Second},
		{Addr: "127.0.0.1:6379", DB: -1, PoolSize: 1, Timeout: time.Second},
		{Addr: "127.0.0.1:6379", PoolSize: 1, MinIdle: 2, Timeout: time.Second},
		{Addr: "127.0.0.1:6379", PoolSize: 2, Timeout: 0},
	} {
		if _, err := component(o); err == nil {
			t.Fatal("invalid settings", o)
		}
	}
}

func TestStartupFailure(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	c, err := component(options{Addr: l.Addr().String(), PoolSize: 1, Timeout: 120 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Start(t.Context()); err == nil {
		t.Fatal("published an unresponsive server")
	}
	if _, err = Client(); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if err = c.Close(t.Context()); err != nil {
		t.Error(err)
	}
	if err = c.Close(t.Context()); err != nil {
		t.Error(err)
	}
}

func TestLocalRedis(t *testing.T) {
	addr := os.Getenv("GBL_REDIS_TEST_ADDR")
	if addr == "" {
		t.Skip("set GBL_REDIS_TEST_ADDR for the isolated integration test")
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		t.Fatal("test requires a loopback Redis endpoint")
	}
	o := options{Addr: addr, Password: os.Getenv("GBL_REDIS_TEST_PASSWORD"), PoolSize: 4, MinIdle: 1, Timeout: 2 * time.Second}
	c, err := component(o)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(t.Context())
	if err = c.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err = c.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	key := "gbl:integration:" + rand.Text()
	client, err := Client()
	if err != nil {
		t.Fatal(err)
	}
	if client.Options().MaxActiveConns != 4 || client.Options().MinIdleConns != 1 {
		t.Error("pool options")
	}
	defer func() {
		if _, err := Client(); err == nil {
			_ = client.Del(t.Context(), key).Err()
		}
	}()
	if err = Set(key, "hello", 250*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if got, err := Get(key); err != nil || got != "hello" {
		t.Fatal(got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	requestscope.Snapshot{}.RunRequest(func() context.Context { return ctx }, func() {
		if err := Set(key, "wrong", 0); !errors.Is(err, context.Canceled) {
			t.Errorf("ignored cancellation: %v", err)
		}
	})
	until := time.Now().Add(3 * time.Second)
	for {
		_, err := Get(key)
		if errors.Is(err, Nil) {
			break
		}
		if err != nil || time.Now().After(until) {
			t.Fatalf("expiration failed: %v", err)
		}
		time.Sleep(30 * time.Millisecond)
	}
	if err = Set(key, 7, 0); err != nil {
		t.Fatal(err)
	}
	if n, err := Del(key); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if err = c.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := Client(); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if client.Ping(t.Context()).Err() == nil {
		t.Fatal("pool still open")
	}
}
