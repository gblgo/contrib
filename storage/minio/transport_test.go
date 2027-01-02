// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package minio

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestObjectTransport(t *testing.T) {
	var put, deleted atomic.Bool
	const data = "abc"
	const key = "folder/one two.txt"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/assets/"+key {
			t.Errorf("path: %s", r.URL.Path)
			w.WriteHeader(400)
			return
		}
		w.Header().Set("ETag", `"fixture"`)
		w.Header().Set("Last-Modified", time.Unix(1700000000, 0).UTC().Format(http.TimeFormat))
		switch r.Method {
		case "PUT":
			body, err := io.ReadAll(r.Body)
			if err != nil || !strings.Contains(string(body), data) {
				t.Errorf("missing upload, len=%d err=%v", len(body), err)
			}
			put.Store(true)
			w.WriteHeader(200)
		case "GET", "HEAD":
			w.Header().Set("Content-Type", "text/plain")
			w.Header().Set("Content-Length", "3")
			if r.Method == "GET" {
				_, _ = io.WriteString(w, data)
			}
		case "DELETE":
			deleted.Store(true)
			w.WriteHeader(204)
		default:
			t.Error("unexpected method", r.Method)
			w.WriteHeader(405)
		}
	}))
	defer server.Close()
	c, err := (options{Endpoint: strings.TrimPrefix(server.URL, "http://"), Region: "us-east-1", Bucket: "assets", AccessKey: "local-fixture", SecretKey: "local-fixture-secret"}).open()
	if err != nil {
		t.Fatal(err)
	}
	defer c.close()
	if !active.CompareAndSwap(nil, c) {
		t.Fatal("client already active")
	}
	defer active.CompareAndSwap(c, nil)
	for _, sign := range []func(string, time.Duration) (string, error){PresignGet, PresignPut} {
		if _, err := sign(key, time.Millisecond); err == nil {
			t.Error("invalid expiration")
		}
		raw, err := sign(key, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(raw)
		if err != nil || u.Path != "/assets/"+key || u.RawQuery == "" {
			t.Error("unexpected signed object URL")
		}
	}
	if Put(key, nil) == nil || Put(key, strings.NewReader(data), -1) == nil || Put(key, strings.NewReader(data), 1, 2) == nil {
		t.Fatal("invalid input")
	}
	if err := Put(key, strings.NewReader(data)); err != nil || !put.Load() {
		t.Fatal("put", err)
	}
	info, err := Stat(key)
	if err != nil || info.Size != 3 || info.ContentType != "text/plain" || info.Key != key || info.ETag != "fixture" {
		t.Fatalf("stat: %+v %v", info, err)
	}
	stream, err := Get(key)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(stream)
	if closeErr := stream.Close(); err != nil || closeErr != nil || string(body) != data {
		t.Fatalf("get: %q %v %v", body, err, closeErr)
	}
	if err := Delete(key); err != nil || !deleted.Load() {
		t.Fatal("delete", err)
	}
}
