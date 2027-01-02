// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package redis

import (
	"context"
	"errors"
	"io"
	"testing"

	sdk "github.com/redis/go-redis/v9"
)

type fakeReader struct {
	sdk.UniversalClient
	calls int
	err   error
}

func (r *fakeReader) Get(context.Context, string) *sdk.StringCmd {
	r.calls++
	return sdk.NewStringResult("value", r.err)
}

func TestReadFallback(t *testing.T) {
	p, r := new(fakeReader), new(fakeReader)
	prev := active.Swap(&clients{primary: target{client: p}, readers: []target{{client: r}}})
	defer active.Store(prev)
	for _, failure := range []error{Nil, errors.New("server failure"), context.Canceled} {
		r.err = failure
		if _, err := Get("key"); err != failure || p.calls != 0 {
			t.Fatalf("unexpected retry: %v", err)
		}
	}
	r.err = io.EOF
	if value, err := Get("key"); err != nil || value != "value" || p.calls != 1 {
		t.Fatal(value, err)
	}
}
