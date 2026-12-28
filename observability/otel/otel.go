// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

// Package otel exports GBL HTTP traces over OTLP/HTTP. It owns its provider
// and does not replace the process-wide tracer or propagator.
package otel

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gblgo/gbl"
	"github.com/gblgo/gbl/boot"
	"github.com/go-logr/logr/funcr"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdk "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

func init() { boot.Register("observability.otel", configure) }

func configure(cfg boot.Config) (boot.Component, error) {
	var name string
	if err := cfg.Bind("application.name", &name); err != nil {
		return boot.Component{}, err
	}
	opts := struct{ Endpoint string }{Endpoint: "http://127.0.0.1:4318/v1/traces"}
	if err := cfg.Bind("", &opts); err != nil {
		return boot.Component{}, err
	}
	u, err := url.Parse(opts.Endpoint)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") || strings.TrimSpace(name) == "" {
		return boot.Component{}, errors.New("otel requires gbl.application.name and an HTTP(S) OTLP traces endpoint")
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/v1/traces"
	}
	var provider *sdk.TracerProvider
	var tracer trace.Tracer
	return boot.Component{
		Start: func(ctx context.Context) error {
			otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) {
				gbl.Error("otel: SDK error", "error", err)
			}))
			otel.SetLogger(funcr.New(func(prefix, msg string) {
				gbl.Info(msg, "component", "otel", "scope", prefix)
			}, funcr.Options{}))
			exporter, err := otlptracehttp.New(ctx, otlptracehttp.WithEndpointURL(u.String()), otlptracehttp.WithTimeout(3*time.Second))
			if err != nil {
				return err
			}
			provider = sdk.NewTracerProvider(
				sdk.WithResource(resource.NewSchemaless(attribute.String("service.name", name))),
				sdk.WithBatcher(exporter, sdk.WithBatchTimeout(500*time.Millisecond), sdk.WithExportTimeout(3*time.Second)))
			tracer = provider.Tracer("github.com/gblgo/contrib/observability/otel")
			return nil
		},
		HTTP: func(x *boot.HTTP) func() { return start(tracer, x) },
		Close: func(ctx context.Context) error {
			if provider == nil {
				return nil
			}
			return provider.Shutdown(ctx)
		},
	}, nil
}

func start(tracer trace.Tracer, x *boot.HTTP) func() {
	wire := propagation.TraceContext{}
	carrier := propagation.HeaderCarrier(x.Header)
	parent := x.Context
	kind := trace.SpanKindServer
	name := x.Method
	attrs := []attribute.KeyValue{attribute.String("http.request.method", x.Method)}
	if x.Client {
		kind = trace.SpanKindClient
		// Prefer the caller's active span. A detached task contributes only
		// its parent span identity, so the client's deadline stays intact.
		if !trace.SpanContextFromContext(parent).IsValid() && x.Trace != nil {
			parent = trace.ContextWithSpanContext(parent, trace.SpanContextFromContext(x.Trace))
		}
		attrs = append(attrs, attribute.String("server.address", x.Service))
		if strings.HasPrefix(x.Route, "/") {
			attrs = append(attrs, attribute.String("url.template", x.Route))
		}
	} else {
		parent = wire.Extract(parent, carrier)
		if strings.HasPrefix(x.Route, "/") {
			name += " " + x.Route
			attrs = append(attrs, attribute.String("http.route", x.Route))
		}
	}
	ctx, span := tracer.Start(parent, name, trace.WithTimestamp(x.Started), trace.WithSpanKind(kind), trace.WithAttributes(attrs...))
	x.Context = ctx
	if x.Client {
		wire.Inject(ctx, carrier)
	} else {
		// The queued task may run long after the response has been sent.
		x.Trace = trace.ContextWithSpanContext(context.Background(), span.SpanContext())
	}
	return func() {
		defer span.End(trace.WithTimestamp(x.Started.Add(x.Duration)))
		if x.Status != 0 {
			span.SetAttributes(attribute.Int("http.response.status_code", x.Status))
		}
		span.SetAttributes(attribute.Int("http.response.body.size", x.Bytes))
		if x.Client {
			span.SetAttributes(attribute.Int("gbl.client.attempts", x.Attempts))
		}
		if x.Blocked {
			span.SetAttributes(attribute.Bool("gbl.blocked", true))
		}
		// Errors can contain URLs, credentials and response bodies. Export
		// bounded categories only.
		reason := ""
		switch {
		case x.Panicked:
			reason = "panic"
		case x.Blocked && x.Client:
			reason = "circuit_open"
		case errors.Is(x.Err, context.Canceled):
			return
		case errors.Is(x.Err, context.DeadlineExceeded):
			reason = "timeout"
		case x.Status >= 500 || x.Client && x.Status >= 400:
			reason = strconv.Itoa(x.Status)
		case x.Err != nil:
			reason = "client_error"
		}
		if reason != "" {
			span.SetAttributes(attribute.String("error.type", reason))
			span.SetStatus(codes.Error, reason)
		}
	}
}
