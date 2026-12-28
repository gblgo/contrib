// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

// Package storage provides streaming object operations on the bucket selected
// by gbl.storage.oss or gbl.storage.minio. Import the chosen adapter for registration.
package storage

import (
	"errors"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gblgo/contrib/storage/internal/provider"
	"github.com/gblgo/gbl/requestscope"
)

// ErrUnavailable indicates that there is no active object storage adapter.
var ErrUnavailable = errors.New("storage: component unavailable")

// ObjectInfo describes a stored object's key, size, content type, ETag and modification time.
type ObjectInfo = provider.ObjectInfo

// client rejects keys that cannot round-trip through both providers' URLs.
func client(key string) (provider.Client, error) {
	if key == "" || len(key) > 1023 || !utf8.ValidString(key) || strings.ContainsAny(key, "\\\x00\r\n") {
		return nil, errors.New("storage: invalid object key")
	}
	for part := range strings.SplitSeq(key, "/") {
		if part == "" || part == "." || part == ".." {
			return nil, errors.New("storage: invalid object key segment")
		}
	}
	v := provider.Current()
	if v == nil {
		return nil, ErrUnavailable
	}
	return v, nil
}

// Put uploads a stream. Supply its exact size when available, especially for
// large uploads. The caller retains ownership of the reader.
func Put(key string, r io.Reader, size ...int64) error {
	c, err := client(key)
	if err != nil {
		return err
	}
	if r == nil || len(size) > 1 || len(size) == 1 && size[0] < 0 {
		return errors.New("storage: expected a reader and at most one nonnegative size")
	}
	n := int64(-1)
	if len(size) == 1 {
		n = size[0]
	} else if b, ok := r.(interface{ Len() int }); ok {
		n = int64(b.Len())
	}
	return c.Put(requestscope.Context(), key, r, n)
}

// Get opens an object for reading. Close the returned stream before the request ends.
func Get(key string) (io.ReadCloser, error) {
	c, err := client(key)
	if err != nil {
		return nil, err
	}
	return c.Get(requestscope.Context(), key)
}

// Delete removes the object with the exact key.
func Delete(key string) error {
	c, err := client(key)
	if err != nil {
		return err
	}
	return c.Delete(requestscope.Context(), key)
}

// Stat reads object metadata without downloading its contents.
func Stat(key string) (ObjectInfo, error) {
	c, err := client(key)
	if err != nil {
		return ObjectInfo{}, err
	}
	return c.Stat(requestscope.Context(), key)
}

// PresignGet returns a temporary download URL. Treat the URL as a credential.
func PresignGet(key string, ttl time.Duration) (string, error) { return presign(key, ttl, false) }

// PresignPut returns a temporary upload URL for one key.
func PresignPut(key string, ttl time.Duration) (string, error) { return presign(key, ttl, true) }

func presign(key string, ttl time.Duration, put bool) (string, error) {
	c, err := client(key)
	if err != nil {
		return "", err
	}
	if ttl < time.Second || ttl > 7*24*time.Hour {
		return "", errors.New("storage: URL lifetime must be between one second and seven days")
	}
	return c.Presign(requestscope.Context(), key, ttl, put)
}
