// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

// Package redis connects a single Redis endpoint to the GBL Boot lifecycle.
// The process shares one go-redis pool for as long as the component is active.
package redis

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gblgo/gbl/boot"
	"github.com/gblgo/gbl/boot/sdklog"
	"github.com/gblgo/gbl/requestscope"
	sdk "github.com/redis/go-redis/v9"
)

// Nil is the native go-redis sentinel for a missing key.
const Nil = sdk.Nil

// ErrUnavailable means the component is disabled, starting or closed.
var ErrUnavailable = errors.New("redis: client unavailable")

var active atomic.Pointer[sdk.Client]

func init() { boot.Register("cache.redis", configure) }

// Client returns the shared native client. Boot owns Close.
func Client() (*sdk.Client, error) {
	c := active.Load()
	if c == nil {
		return nil, ErrUnavailable
	}
	return c, nil
}

// Get reads a string using the current handler context. A cache miss returns Nil.
func Get(key string) (string, error) {
	c, err := Client()
	if err != nil {
		return "", err
	}
	return c.Get(requestscope.Context(), key).Result()
}

// Set writes a value with an optional expiration. Zero stores a persistent value.
func Set(key string, value any, ttl time.Duration) error {
	c, err := Client()
	if err != nil {
		return err
	}
	if ttl < 0 {
		return errors.New("redis: expiration must be nonnegative")
	}
	return c.Set(requestscope.Context(), key, value, ttl).Err()
}

// Del reports the number of keys removed.
func Del(keys ...string) (int64, error) {
	c, err := Client()
	if err != nil {
		return 0, err
	}
	if len(keys) == 0 {
		return 0, nil
	}
	return c.Del(requestscope.Context(), keys...).Result()
}

type options struct {
	Addr, Username, Password string
	DB                       int
	TLS                      bool
	PoolSize                 int `yaml:"pool-size"`
	MinIdle                  int `yaml:"min-idle"`
	Timeout                  time.Duration
}

func configure(cfg boot.Config) (boot.Component, error) {
	o := options{Addr: "127.0.0.1:6379", PoolSize: 16, Timeout: 3 * time.Second}
	if err := cfg.Bind("", &o); err != nil {
		return boot.Component{}, err
	}
	return component(o)
}

// clientLogger adapts the Redis client diagnostic callback to the application logger.
type clientLogger struct{}

// Printf treats Redis diagnostics as warnings because the callback supplies no level.
func (clientLogger) Printf(_ context.Context, format string, args ...any) {
	sdklog.Logger("redis").Warnf(format, args...)
}

func component(o options) (boot.Component, error) {
	host, p, err := net.SplitHostPort(o.Addr)
	port, parseErr := strconv.ParseUint(p, 10, 16)
	if err != nil || parseErr != nil || host == "" || port == 0 || strings.ContainsAny(host, "/@ \t\r\n") {
		return boot.Component{}, errors.New("redis: addr must be host:port")
	}
	if o.DB < 0 || o.Timeout <= 0 || o.PoolSize < 1 || o.MinIdle < 0 || o.MinIdle > o.PoolSize {
		return boot.Component{}, errors.New("redis: invalid db, timeout, pool-size or min-idle")
	}
	// Bound both the pool and the number of active connections. Disable SDK
	// retries so a timeout cannot silently replay a write.
	opts := &sdk.Options{Addr: o.Addr, Username: o.Username, Password: o.Password, DB: o.DB,
		PoolSize: o.PoolSize, MinIdleConns: o.MinIdle, MaxActiveConns: o.PoolSize,
		DialTimeout: o.Timeout, ReadTimeout: o.Timeout, WriteTimeout: o.Timeout, PoolTimeout: o.Timeout,
		ContextTimeoutEnabled: true, MaxRetries: -1,
	}
	if o.TLS {
		opts.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12, ServerName: host}
	}
	var c *sdk.Client
	ping := func(ctx context.Context) error {
		if c == nil {
			return ErrUnavailable
		}
		ctx, cancel := context.WithTimeout(ctx, o.Timeout)
		defer cancel()
		if err := c.Ping(ctx).Err(); err != nil {
			return fmt.Errorf("redis: ping: %w", err)
		}
		return ctx.Err()
	}
	return boot.Component{
		RequestContext: true,
		Start: func(ctx context.Context) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			sdk.SetLogger(clientLogger{})
			c = sdk.NewClient(opts)
			if err := ping(ctx); err != nil {
				return err
			}
			// Publish only after the first successful ping. Boot closes the
			// unpublished client if startup fails.
			if !active.CompareAndSwap(nil, c) {
				return errors.New("redis: client already started")
			}
			return nil
		},
		Check: ping,
		Close: func(context.Context) error {
			if c == nil {
				return nil
			}
			active.CompareAndSwap(c, nil)
			old := c
			c = nil
			return old.Close()
		},
	}, nil
}
