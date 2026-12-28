// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

// Package oss registers Alibaba Cloud OSS as a GBL object storage provider.
package oss

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	sdk "github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss"
	"github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss/credentials"
	"github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss/transport"
	"github.com/gblgo/contrib/storage/internal/provider"
	"github.com/gblgo/gbl"
	"github.com/gblgo/gbl/boot"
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
	return provider.Component("oss", o.open), nil
}

type client struct {
	bucket string
	sdk    *sdk.Client
	http   *http.Client
}

// open uses the SDK's environment provider when no explicit key pair is set.
func (o options) open(ctx context.Context) (provider.Client, error) {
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

// Put uses the SDK multipart uploader for large objects and streams whose
// length is unknown. A known small object needs only one request.
func (c *client) Put(ctx context.Context, key string, r io.Reader, size int64) error {
	req := &sdk.PutObjectRequest{Bucket: &c.bucket, Key: &key}
	if size < 0 || size >= sdk.DefaultUploadPartSize {
		_, err := c.sdk.NewUploader().UploadFrom(ctx, req, r)
		return operationError("UploadFrom", err)
	}
	req.Body, req.ContentLength = r, &size
	_, err := c.sdk.PutObject(ctx, req)
	return operationError("PutObject", err)
}

// Get transfers ownership of the response body to the caller.
func (c *client) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	result, err := c.sdk.GetObject(ctx, &sdk.GetObjectRequest{Bucket: &c.bucket, Key: &key})
	if err != nil {
		return nil, operationError("GetObject", err)
	}
	return result.Body, nil
}

// Delete removes the selected object.
func (c *client) Delete(ctx context.Context, key string) error {
	_, err := c.sdk.DeleteObject(ctx, &sdk.DeleteObjectRequest{Bucket: &c.bucket, Key: &key})
	return operationError("DeleteObject", err)
}

// Stat converts OSS response headers to portable metadata.
func (c *client) Stat(ctx context.Context, key string) (provider.ObjectInfo, error) {
	h, err := c.sdk.HeadObject(ctx, &sdk.HeadObjectRequest{Bucket: &c.bucket, Key: &key})
	if err != nil {
		return provider.ObjectInfo{}, operationError("HeadObject", err)
	}
	return provider.ObjectInfo{Key: key, Size: h.ContentLength, ContentType: sdk.ToString(h.ContentType), ETag: strings.Trim(sdk.ToString(h.ETag), "\""), LastModified: sdk.ToTime(h.LastModified)}, nil
}

// Presign limits the generated URL to a single operation.
func (c *client) Presign(ctx context.Context, key string, ttl time.Duration, put bool) (string, error) {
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

// Close releases only the transport owned by this adapter.
func (c *client) Close() { c.http.CloseIdleConnections() }
