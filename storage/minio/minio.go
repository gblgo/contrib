// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

// Package minio registers MinIO as a GBL object storage provider.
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
	"time"

	"github.com/gblgo/contrib/storage/internal/provider"
	"github.com/gblgo/gbl"
	"github.com/gblgo/gbl/boot"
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
	return provider.Component("minio", o.open), nil
}

type client struct {
	bucket    string
	sdk       *sdk.Client
	transport *http.Transport
}

func (o options) open(context.Context) (provider.Client, error) {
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

// Put lets the SDK choose multipart uploads for large or unknown-size streams.
func (c *client) Put(ctx context.Context, key string, r io.Reader, size int64) error {
	_, err := c.sdk.PutObject(ctx, c.bucket, key, r, size, sdk.PutObjectOptions{})
	return err
}

// Get forces the SDK's lazy lookup so missing objects fail before the first read.
func (c *client) Get(ctx context.Context, key string) (io.ReadCloser, error) {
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
func (c *client) Delete(ctx context.Context, key string) error {
	return c.sdk.RemoveObject(ctx, c.bucket, key, sdk.RemoveObjectOptions{})
}

// Stat converts MinIO response headers to portable metadata.
func (c *client) Stat(ctx context.Context, key string) (provider.ObjectInfo, error) {
	h, err := c.sdk.StatObject(ctx, c.bucket, key, sdk.StatObjectOptions{})
	if err != nil {
		return provider.ObjectInfo{}, err
	}
	return provider.ObjectInfo{Key: key, Size: h.Size, ContentType: h.ContentType, ETag: h.ETag, LastModified: h.LastModified}, nil
}

// Presign limits the generated URL to a single operation.
func (c *client) Presign(ctx context.Context, key string, ttl time.Duration, put bool) (string, error) {
	var u *url.URL
	var err error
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

// Close releases only the transport owned by this adapter.
func (c *client) Close() { c.transport.CloseIdleConnections() }
