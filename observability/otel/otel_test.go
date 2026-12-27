// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package otel

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gblgo/gbl/boot"
	"go.opentelemetry.io/otel/codes"
	sdk "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

func TestDetachedParentAndRedaction(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	provider := sdk.NewTracerProvider(sdk.WithSpanProcessor(recorder))
	defer provider.Shutdown(t.Context())
	tracer := provider.Tracer("test")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	in := &boot.HTTP{Method: "GET", Context: ctx, Started: time.Now(), Route: "/items/{id}", Header: http.Header{"Authorization": {"secret"}}}
	finish := start(tracer, in)
	parent := trace.SpanContextFromContext(in.Context)
	in.Status = 200
	finish()
	cancel()
	if in.Trace.Err() != nil {
		t.Fatal("detached trace canceled")
	}
	out := &boot.HTTP{Client: true, Method: "GET", Service: "peer", Context: t.Context(), Trace: in.Trace, Started: time.Now(), Route: "/users/{id}", Header: http.Header{}}
	done := start(tracer, out)
	out.Err = errors.New("secret")
	done()
	got := recorder.Ended()
	if len(got) != 2 || got[1].Parent().SpanID() != parent.SpanID() || got[1].Status().Code != codes.Error || out.Header.Get("traceparent") == "" || len(out.Header) != 1 {
		t.Fatal("missing or incorrect propagation")
	}
	for _, s := range got {
		if strings.Contains(s.Status().Description, "secret") {
			t.Fatal("sensitive status")
		}
		for _, a := range s.Attributes() {
			if strings.Contains(a.Value.Emit(), "secret") {
				t.Fatal("sensitive attribute")
			}
		}
	}
}
