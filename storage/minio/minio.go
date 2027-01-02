// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

// Package minio manages an independent MinIO client and bucket through GBL Boot.
package minio

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/gblgo/gbl"
	"github.com/gblgo/gbl/boot"
	"github.com/gblgo/gbl/requestscope"
	sdk "github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/minio/minio-go/v7/pkg/s3utils"
)

type options struct {
	Endpoint, Bucket, Region string
	Secure                   bool
	AccessKey                string `yaml:"access-key"`
	SecretKey                string `yaml:"secret-key"`
	Token                    string `yaml:"session-token"`
}

func init() { boot.Register("storage.minio", configure) }

func configure(cfg boot.Config) (boot.Component, error) {
	o := options{Secure: true}
	if err := cfg.Bind("", &o); err != nil {
		return boot.Component{}, err
	}
	if strings.TrimSpace(o.Endpoint) == "" || s3utils.CheckValidBucketName(o.Bucket) != nil {
		return boot.Component{}, errors.New("minio: endpoint and a valid bucket are required")
	}
	if o.AccessKey == "" && o.SecretKey == "" && o.Token == "" {
		o.AccessKey = os.Getenv("MINIO_ACCESS_KEY")
		o.SecretKey = os.Getenv("MINIO_SECRET_KEY")
		o.Token = os.Getenv("MINIO_SESSION_TOKEN")
	}
	if o.AccessKey == "" || o.SecretKey == "" {
		return boot.Component{}, errors.New("minio: access key and secret key are required")
	}

	// Only the component that published this client may close its transport.
	var owned *client
	return boot.Component{
		RequestContext: true,
		Start: func(ctx context.Context) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			c, err := o.open()
			if err != nil {
				return err
			}
			if !active.CompareAndSwap(nil, c) {
				c.close()
				return errors.New("minio: already started")
			}
			owned = c
			gbl.Info("MinIO client started", "component", "storage.minio")
			return nil
		},
		Close: func(context.Context) error {
			if owned != nil && active.CompareAndSwap(owned, nil) {
				owned.close()
			}
			return nil
		},
	}, nil
}

var active atomic.Pointer[client]

// ErrUnavailable indicates that the MinIO component has no active client.
var ErrUnavailable = errors.New("minio: component unavailable")

// ObjectInfo describes the metadata returned by MinIO for one object.
type ObjectInfo struct {
	Key          string    // Object key within the configured bucket.
	Size         int64     // Object length in bytes.
	ContentType  string    // Media type recorded by the storage provider.
	ETag         string    // Opaque provider entity tag. Multipart uploads may use a composite value.
	LastModified time.Time // Modification time returned by the storage service.
}

type client struct {
	bucket    string
	sdk       *sdk.Client
	transport *http.Transport
}

func (o options) open() (*client, error) {
	tr, err := sdk.DefaultTransport(o.Secure)
	if err != nil {
		return nil, err
	}
	api, err := sdk.New(o.Endpoint, &sdk.Options{
		Creds:     credentials.NewStaticV4(o.AccessKey, o.SecretKey, o.Token),
		Secure:    o.Secure,
		Region:    o.Region,
		Transport: tr,
	})
	if err != nil {
		tr.CloseIdleConnections()
		return nil, errors.New("minio: invalid client configuration, use host[:port] for endpoint")
	}
	api.TraceErrorsOnlyOn(errorTrace{})
	return &client{o.Bucket, api, tr}, nil
}

type errorTrace struct{}

// Write reports one event per failed SDK request. HTTP dumps contain headers,
// signed query strings and bodies, so no trace bytes are forwarded to GBL.
func (errorTrace) Write(p []byte) (int, error) {
	if bytes.HasPrefix(p, []byte("---------START-HTTP---------")) {
		gbl.Warn("MinIO SDK request failed")
	}
	return len(p), nil
}

// forKey rejects ambiguous URL paths before handing a key to the SDK.
func forKey(key string) (*client, error) {
	if key == "" || len(key) > 1023 || !utf8.ValidString(key) || strings.ContainsAny(key, "\\\x00\r\n") {
		return nil, errors.New("minio: invalid object key")
	}
	for part := range strings.SplitSeq(key, "/") {
		if part == "" || part == "." || part == ".." {
			return nil, errors.New("minio: invalid object key segment")
		}
	}
	c := active.Load()
	if c == nil {
		return nil, ErrUnavailable
	}
	return c, nil
}

// Put uploads a stream through the MinIO SDK. Supply the exact byte count when
// available. The caller retains ownership of the reader.
func Put(key string, r io.Reader, sizes ...int64) error {
	c, err := forKey(key)
	if err != nil {
		return err
	}
	if r == nil || len(sizes) > 1 || len(sizes) == 1 && sizes[0] < 0 {
		return errors.New("minio: expected a reader and at most one nonnegative size")
	}
	size := int64(-1)
	if len(sizes) == 1 {
		size = sizes[0]
	} else if b, ok := r.(interface{ Len() int }); ok {
		size = int64(b.Len())
	}
	ctx := requestscope.Context()
	_, err = c.sdk.PutObject(ctx, c.bucket, key, r, size, sdk.PutObjectOptions{})
	return err
}

// Get forces the SDK's lazy lookup so missing objects fail before the first read.
// Close the returned stream before the request ends.
func Get(key string) (io.ReadCloser, error) {
	c, err := forKey(key)
	if err != nil {
		return nil, err
	}
	ctx := requestscope.Context()
	obj, err := c.sdk.GetObject(ctx, c.bucket, key, sdk.GetObjectOptions{})
	if err != nil {
		return nil, err
	}
	if _, err = obj.Stat(); err != nil {
		_ = obj.Close()
		return nil, err
	}
	return obj, nil
}

// Delete removes the selected object.
func Delete(key string) error {
	c, err := forKey(key)
	if err != nil {
		return err
	}
	ctx := requestscope.Context()
	return c.sdk.RemoveObject(ctx, c.bucket, key, sdk.RemoveObjectOptions{})
}

// Stat converts MinIO response headers to portable metadata.
func Stat(key string) (ObjectInfo, error) {
	c, err := forKey(key)
	if err != nil {
		return ObjectInfo{}, err
	}
	ctx := requestscope.Context()
	h, err := c.sdk.StatObject(ctx, c.bucket, key, sdk.StatObjectOptions{})
	if err != nil {
		return ObjectInfo{}, err
	}
	return ObjectInfo{Key: key, Size: h.Size, ContentType: h.ContentType, ETag: h.ETag, LastModified: h.LastModified}, nil
}

// PresignGet grants temporary read access to one object. Keep the URL private.
func PresignGet(key string, ttl time.Duration) (string, error) {
	return presign(key, ttl, false)
}

// PresignPut grants temporary write access to one object. Keep the URL private.
func PresignPut(key string, ttl time.Duration) (string, error) {
	return presign(key, ttl, true)
}

func presign(key string, ttl time.Duration, put bool) (string, error) {
	c, err := forKey(key)
	if err != nil {
		return "", err
	}
	if ttl < time.Second || ttl > 7*24*time.Hour {
		return "", errors.New("minio: URL lifetime must be between one second and seven days")
	}
	ctx := requestscope.Context()
	var u *url.URL
	if put {
		u, err = c.sdk.PresignedPutObject(ctx, c.bucket, key, ttl)
	} else {
		u, err = c.sdk.PresignedGetObject(ctx, c.bucket, key, ttl, nil)
	}
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

// close releases only the transport owned by this adapter.
func (c *client) close() { c.transport.CloseIdleConnections() }
