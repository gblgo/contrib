// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

// Package redis manages standalone, Sentinel and Cluster clients through GBL Boot.
package redis

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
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

// ErrClusterMode indicates that a Cluster has no single native primary client.
var ErrClusterMode = errors.New("redis: use PrimaryClient or ReadClient in cluster mode")

var active atomic.Pointer[clients]

func init() { boot.Register("cache.redis", configure) }

// Client preserves the native single-primary API for standalone and Sentinel.
// Use PrimaryClient for code that must also support Cluster. Boot owns Close.
func Client() (*sdk.Client, error) {
	c, err := PrimaryClient()
	if err != nil {
		return nil, err
	}
	single, ok := c.(*sdk.Client)
	if !ok {
		return nil, ErrClusterMode
	}
	return single, nil
}

// PrimaryClient returns the shared writer for all modes, including primary reads.
// Boot owns Close on every client returned by this package.
func PrimaryClient() (sdk.UniversalClient, error) {
	c := active.Load()
	if c == nil {
		return nil, ErrUnavailable
	}
	return c.primary.client, nil
}

// ReadClient selects a shared client for read-only commands. Replicas can lag.
// Native calls bypass the additional transport fallback provided by Get.
func ReadClient() (sdk.UniversalClient, error) {
	c := active.Load()
	if c == nil {
		return nil, ErrUnavailable
	}
	return c.reader().client, nil
}

// Get prefers replicas when enabled. A miss is final, even during replication lag.
func Get(key string) (string, error) {
	c := active.Load()
	if c == nil {
		return "", ErrUnavailable
	}
	ctx := requestscope.Context()
	r := c.reader()
	value, err := r.client.Get(ctx, key).Result()
	if err == nil || errors.Is(err, Nil) {
		if r.failed.CompareAndSwap(true, false) {
			sdklog.Logger("redis").Info("Redis read connection recovered")
		}
		return value, err
	}
	// Retry only a replica read lost in transit. Preserve cancellation, misses
	// and server errors such as WRONGTYPE or an ACL denial.
	var networkError net.Error
	if r == &c.primary || ctx.Err() != nil ||
		!(errors.As(err, &networkError) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)) {
		return "", err
	}
	if r.failed.CompareAndSwap(false, true) {
		sdklog.Logger("redis").Warn("Redis replica read failed, falling back to the primary")
	}
	return c.primary.client.Get(ctx, key).Result()
}

// GetPrimary bypasses replicas for read-after-write consistency.
func GetPrimary(key string) (string, error) {
	c, err := PrimaryClient()
	if err != nil {
		return "", err
	}
	return c.Get(requestscope.Context(), key).Result()
}

// Set writes a value with an optional expiration. Zero stores a persistent value.
func Set(key string, value any, ttl time.Duration) error {
	c, err := PrimaryClient()
	if err != nil {
		return err
	}
	if ttl < 0 {
		return errors.New("redis: expiration must be nonnegative")
	}
	return c.Set(requestscope.Context(), key, value, ttl).Err()
}

// Del reports the number of keys removed. Cluster keys must share a hash slot.
func Del(keys ...string) (int64, error) {
	c, err := PrimaryClient()
	if err != nil {
		return 0, err
	}
	if len(keys) == 0 {
		return 0, nil
	}
	return c.Del(requestscope.Context(), keys...).Result()
}

func configure(cfg boot.Config) (boot.Component, error) {
	o := options{PoolSize: 16, Timeout: 3 * time.Second}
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
	if err := o.validate(); err != nil {
		return boot.Component{}, err
	}
	var c *clients
	ping := func(ctx context.Context) error {
		if c == nil {
			return ErrUnavailable
		}
		ctx, cancel := context.WithTimeout(ctx, o.Timeout)
		defer cancel()
		if err := c.ping(ctx); err != nil {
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
			c = o.open()
			if err := ping(ctx); err != nil {
				return err
			}
			// Publish only after the first successful ping. Boot closes the
			// unpublished client if startup fails.
			if !active.CompareAndSwap(nil, c) {
				return errors.New("redis: client already started")
			}
			sdklog.Logger("redis").Infof("Redis ready (mode=%s, readFromReplicas=%t)", o.Mode, o.ReadFromReplicas)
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
			return old.close()
		},
	}, nil
}
