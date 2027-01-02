// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package otel

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gblgo/gbl/boot"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdk "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

func TestDetachedClientPropagation(t *testing.T) {
	spans := tracetest.NewSpanRecorder()
	p := sdk.NewTracerProvider(sdk.WithSpanProcessor(spans), sdk.WithSampler(sdk.AlwaysSample()))
	defer p.Shutdown(context.Background())
	tr := p.Tracer("test")
	parent, cancel := context.WithCancel(t.Context())
	h := make(http.Header)
	h.Set("Traceparent", "00-0123456789abcdef0123456789abcdef-0123456789abcdef-01")
	server := &boot.HTTP{Started: time.Now(), Method: "GET", Route: "/items/{id}", Header: h, Context: parent}
	finish := start(tr, server)
	server.Status = 200
	finish()
	cancel()
	if server.Trace == nil || server.Trace.Err() != nil {
		t.Fatal("detached trace is bound to the request lifetime")
	}
	client := &boot.HTTP{Client: true, Started: time.Now(), Method: "GET", Route: "/jobs/{id}", Service: "jobs", Trace: server.Trace, Header: make(http.Header), Context: t.Context()}
	finish = start(tr, client)
	client.Attempts = 2
	client.Err = errors.New("private downstream detail")
	finish()
	done := spans.Ended()
	if len(done) != 2 || done[0].Parent().SpanID().String() != "0123456789abcdef" || done[1].Parent().SpanID() != done[0].SpanContext().SpanID() {
		t.Fatalf("unexpected span chain: %v", done)
	}
	wire := propagation.TraceContext{}.Extract(t.Context(), propagation.HeaderCarrier(client.Header))
	if sc := trace.SpanContextFromContext(wire); sc.SpanID() != done[1].SpanContext().SpanID() || sc.TraceID() != done[0].SpanContext().TraceID() {
		t.Fatal("missing outgoing trace context")
	}
	if status := done[1].Status(); status.Code != codes.Error || status.Description != "client_error" || strings.Contains(fmt.Sprint(done[1].Attributes()), "private downstream detail") {
		t.Fatal("error category", status)
	}
}
