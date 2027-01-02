// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package minio

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestObjectKeyContract(t *testing.T) {
	for _, key := range []string{"a/b", "file.txt", strings.Repeat("a", 1023)} {
		if _, err := forKey(key); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("valid key rejected: %v", err)
		}
	}
	for _, key := range []string{"", "a/", "a//b", "a/./b", "../x", "a\\b", "x\ny", strings.Repeat("a", 1024)} {
		if _, err := forKey(key); err == nil || errors.Is(err, ErrUnavailable) {
			t.Errorf("invalid key accepted: %q", key)
		}
	}
	prev := active.Swap(new(client))
	defer active.Store(prev)
	for _, ttl := range []time.Duration{time.Second - 1, 7*24*time.Hour + 1} {
		if _, err := PresignGet("test", ttl); err == nil {
			t.Error("out-of-range TTL accepted")
		}
	}
	if Put("test", nil) == nil || Put("test", strings.NewReader("x"), -1) == nil || Put("test", strings.NewReader("x"), 1, 2) == nil {
		t.Error("invalid upload accepted")
	}
}
