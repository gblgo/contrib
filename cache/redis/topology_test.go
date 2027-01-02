// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package redis

import (
	"context"
	"errors"
	"testing"
	"time"

	sdk "github.com/redis/go-redis/v9"
)

func TestTopologySettings(t *testing.T) {
	for _, o := range []options{
		{Mode: "cluster", DB: 1, Addrs: []string{"db:1"}},
		{Mode: "cluster", Addrs: []string{"db:1", "db:1"}},
		{Mode: "sentinel", Addrs: []string{"db:1"}},
		{Mode: "sentinel", MasterName: "main", Addr: "db:1"},
		{Mode: "other"},
		{Addr: "not-a-host-port"},
		{Addr: "db:0"},
		{Addr: "db:65536"},
		{MasterName: "main"},
		{Addrs: []string{"db:1"}},
		{ReadFromReplicas: true},
		{MinIdle: 9},
	} {
		o.Timeout = time.Second
		o.PoolSize = 8
		if err := o.validate(); err == nil {
			t.Errorf("invalid mode %q accepted", o.Mode)
		}
	}
	for _, mode := range []string{"cluster", "sentinel"} {
		o := options{Mode: mode, TLS: true, Addrs: []string{"[::1]:6379"}, PoolSize: 8, Timeout: time.Second}
		if mode == "sentinel" {
			o.MasterName = "main"
		}
		if err := o.validate(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestReplicaRotation(t *testing.T) {
	o := options{ReplicaAddrs: []string{"a.test:6380", "b.test:6380"}, ReadFromReplicas: true, PoolSize: 5, Timeout: time.Second, TLS: true}
	if err := o.validate(); err != nil {
		t.Fatal(err)
	}
	c := o.open()
	defer c.close()
	if !active.CompareAndSwap(nil, c) {
		t.Fatal("client already active")
	}
	defer active.CompareAndSwap(c, nil)
	primary, err := Client()
	if err != nil || primary.Options().Addr != "127.0.0.1:6379" || primary.Options().TLSConfig == nil {
		t.Fatal("primary settings", err)
	}
	for i := range 5 {
		r, err := ReadClient()
		if err != nil || r.(*sdk.Client).Options().Addr != o.ReplicaAddrs[i%2] {
			t.Fatal("round robin", err)
		}
	}
	if err := Set("k", "v", -1); err == nil {
		t.Error("negative TTL accepted")
	}
	if n, err := Del(); n != 0 || err != nil {
		t.Fatal(n, err)
	}
}

func TestRedisCanceledStart(t *testing.T) {
	c, err := component(options{PoolSize: 4, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := c.Start(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := c.Check(t.Context()); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if err := c.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := GetPrimary("k"); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
}
