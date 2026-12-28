// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

// Package provider coordinates the lifecycle of the selected object store.
package provider

import (
	"context"
	"errors"
	"io"
	"sync/atomic"
	"time"

	"github.com/gblgo/gbl"
	"github.com/gblgo/gbl/boot"
)

// ObjectInfo contains metadata common to OSS and S3-compatible storage.
type ObjectInfo struct {
	Key          string
	Size         int64
	ContentType  string
	ETag         string
	LastModified time.Time
}

// Client is bound to one bucket. A negative upload size denotes a stream
// whose length is unknown. The caller owns a successful Get's response body.
type Client interface {
	Put(context.Context, string, io.Reader, int64) error
	Get(context.Context, string) (io.ReadCloser, error)
	Delete(context.Context, string) error
	Stat(context.Context, string) (ObjectInfo, error)
	Presign(context.Context, string, time.Duration, bool) (string, error)
	Close()
}

type instance struct{ Client }

var active atomic.Pointer[instance]

// Current returns nil before startup and after the application has drained.
func Current() Client {
	if v := active.Load(); v != nil {
		return v.Client
	}
	return nil
}

// Component publishes exactly one provider, even when both adapters are
// imported. A failed second Start must never close the first client's pool.
func Component(name string, open func(context.Context) (Client, error)) boot.Component {
	v := new(instance)
	return boot.Component{RequestContext: true, Start: func(ctx context.Context) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if active.Load() != nil {
			return errors.New("storage: enable only one of storage.oss and storage.minio")
		}
		client, err := open(ctx)
		if err != nil {
			return err
		}
		v.Client = client
		if !active.CompareAndSwap(nil, v) {
			return errors.New("storage: already started")
		}
		gbl.Info("Object storage enabled", "provider", name)
		return nil
	}, Close: func(context.Context) error {
		active.CompareAndSwap(v, nil)
		if v.Client != nil {
			v.Client.Close()
		}
		return nil
	}}
}
