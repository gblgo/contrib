// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

// Package oss manages an independent OSS client and bucket through GBL Boot.
package oss

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	sdk "github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss"
	"github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss/credentials"
	"github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss/transport"
	"github.com/gblgo/gbl"
	"github.com/gblgo/gbl/boot"
	"github.com/gblgo/gbl/requestscope"
)

type options struct {
	Region, Bucket, Endpoint string
	PathStyle                bool   `yaml:"path-style"`
	Id                       string `yaml:"access-key-id"`
	Secret                   string `yaml:"access-key-secret"`
	Token                    string `yaml:"session-token"`
}

func init() { boot.Register("storage.oss", configure) }

func configure(cfg boot.Config) (boot.Component, error) {
	var o options
	if err := cfg.Bind("", &o); err != nil {
		return boot.Component{}, err
	}
	if strings.TrimSpace(o.Region) == "" || !sdk.IsValidBucketName(&o.Bucket) {
		return boot.Component{}, errors.New("oss: region and a valid bucket are required")
	}
	if o.Endpoint != "" {
		if !strings.Contains(o.Endpoint, "://") {
			o.Endpoint = "https://" + o.Endpoint
		}
		u, err := url.Parse(o.Endpoint)
		if err != nil || u.Hostname() == "" || u.User != nil || u.Scheme != "https" && u.Scheme != "http" || u.RawQuery != "" || u.Fragment != "" || u.Path != "" && u.Path != "/" {
			return boot.Component{}, errors.New("oss: endpoint must be an HTTP or HTTPS origin")
		}
	}
	if (o.Id == "") != (o.Secret == "") || o.Token != "" && o.Id == "" {
		return boot.Component{}, errors.New("oss: incomplete credentials")
	}

	// Only the component that published this client may close its transport.
	var owned *client
	return boot.Component{
		RequestContext: true,
		Start: func(ctx context.Context) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			c, err := o.open(ctx)
			if err != nil {
				return err
			}
			if !active.CompareAndSwap(nil, c) {
				c.close()
				return errors.New("oss: already started")
			}
			owned = c
			gbl.Info("OSS client started", "component", "storage.oss")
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

// ErrUnavailable indicates that the OSS component has no active client.
var ErrUnavailable = errors.New("oss: component unavailable")

// ObjectInfo describes the metadata returned by OSS for one object.
type ObjectInfo struct {
	Key          string    // Object key within the configured bucket.
	Size         int64     // Object length in bytes.
	ContentType  string    // Media type recorded by the storage provider.
	ETag         string    // Opaque provider entity tag. Multipart uploads may use a composite value.
	LastModified time.Time // Modification time returned by the storage service.
}

type client struct {
	bucket string
	sdk    *sdk.Client
	http   *http.Client
}

// open uses the SDK's environment provider when no explicit key pair is set.
func (o options) open(ctx context.Context) (*client, error) {
	creds := credentials.NewEnvironmentVariableCredentialsProvider()
	if o.Id != "" {
		creds = credentials.NewStaticCredentialsProvider(o.Id, o.Secret, o.Token)
	}
	if _, err := creds.GetCredentials(ctx); err != nil {
		return nil, errors.New("oss: missing access key ID or secret")
	}
	httpClient := transport.NewHttpClient(&transport.Config{})
	cfg := sdk.LoadDefaultConfig().WithRegion(o.Region).WithCredentialsProvider(creds).
		WithHttpClient(httpClient).WithUsePathStyle(o.PathStyle).
		WithLogLevel(sdk.LogWarn).WithLogPrinter(sdk.LogPrinterFunc(logSDK))
	if o.Endpoint != "" {
		cfg.WithEndpoint(o.Endpoint)
	}
	return &client{o.Bucket, sdk.NewClient(cfg), httpClient}, nil
}

// logSDK discards the formatted message, which may contain a signed URL or headers.
func logSDK(args ...any) {
	if len(args) > 0 && args[0] == "ERROR " {
		gbl.Error("OSS SDK request failed")
		return
	}
	gbl.Warn("OSS SDK warning")
}

// operationError keeps the original SDK error for callers. Only the operation
// name and numeric HTTP status may enter logs, never request targets or bodies.
func operationError(operation string, err error) error {
	if err != nil {
		status := 0
		if e, ok := errors.AsType[*sdk.ServiceError](err); ok {
			status = e.StatusCode
		}
		gbl.Warn("OSS operation failed", "operation", operation, "status", status)
	}
	return err
}

// forKey rejects ambiguous URL paths before handing a key to the SDK.
func forKey(key string) (*client, error) {
	if key == "" || len(key) > 1023 || !utf8.ValidString(key) || strings.ContainsAny(key, "\\\x00\r\n") {
		return nil, errors.New("oss: invalid object key")
	}
	for part := range strings.SplitSeq(key, "/") {
		if part == "" || part == "." || part == ".." {
			return nil, errors.New("oss: invalid object key segment")
		}
	}
	c := active.Load()
	if c == nil {
		return nil, ErrUnavailable
	}
	return c, nil
}

// Put uploads a stream through the OSS SDK. Supply the exact byte count when
// available. The caller retains ownership of the reader.
func Put(key string, r io.Reader, sizes ...int64) error {
	c, err := forKey(key)
	if err != nil {
		return err
	}
	if r == nil || len(sizes) > 1 || len(sizes) == 1 && sizes[0] < 0 {
		return errors.New("oss: expected a reader and at most one nonnegative size")
	}
	size := int64(-1)
	if len(sizes) == 1 {
		size = sizes[0]
	} else if b, ok := r.(interface{ Len() int }); ok {
		size = int64(b.Len())
	}
	ctx := requestscope.Context()
	req := &sdk.PutObjectRequest{Bucket: &c.bucket, Key: &key}
	if size < 0 || size >= sdk.DefaultUploadPartSize {
		_, err := c.sdk.NewUploader().UploadFrom(ctx, req, r)
		return operationError("UploadFrom", err)
	}
	req.Body, req.ContentLength = r, &size
	_, err = c.sdk.PutObject(ctx, req)
	return operationError("PutObject", err)
}

// Get transfers ownership of the response body to the caller.
// Close the returned stream before the request ends.
func Get(key string) (io.ReadCloser, error) {
	c, err := forKey(key)
	if err != nil {
		return nil, err
	}
	ctx := requestscope.Context()
	result, err := c.sdk.GetObject(ctx, &sdk.GetObjectRequest{Bucket: &c.bucket, Key: &key})
	if err != nil {
		return nil, operationError("GetObject", err)
	}
	return result.Body, nil
}

// Delete removes the selected object.
func Delete(key string) error {
	c, err := forKey(key)
	if err != nil {
		return err
	}
	ctx := requestscope.Context()
	_, err = c.sdk.DeleteObject(ctx, &sdk.DeleteObjectRequest{Bucket: &c.bucket, Key: &key})
	return operationError("DeleteObject", err)
}

// Stat converts OSS response headers to portable metadata.
func Stat(key string) (ObjectInfo, error) {
	c, err := forKey(key)
	if err != nil {
		return ObjectInfo{}, err
	}
	ctx := requestscope.Context()
	h, err := c.sdk.HeadObject(ctx, &sdk.HeadObjectRequest{Bucket: &c.bucket, Key: &key})
	if err != nil {
		return ObjectInfo{}, operationError("HeadObject", err)
	}
	return ObjectInfo{Key: key, Size: h.ContentLength, ContentType: sdk.ToString(h.ContentType), ETag: strings.Trim(sdk.ToString(h.ETag), "\""), LastModified: sdk.ToTime(h.LastModified)}, nil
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
		return "", errors.New("oss: URL lifetime must be between one second and seven days")
	}
	ctx := requestscope.Context()
	var req any = &sdk.GetObjectRequest{Bucket: &c.bucket, Key: &key}
	if put {
		req = &sdk.PutObjectRequest{Bucket: &c.bucket, Key: &key}
	}
	result, err := c.sdk.Presign(ctx, req, sdk.PresignExpires(ttl))
	if err != nil {
		return "", operationError("Presign", err)
	}
	return result.URL, nil
}

// close releases only the transport owned by this adapter.
func (c *client) close() { c.http.CloseIdleConnections() }
