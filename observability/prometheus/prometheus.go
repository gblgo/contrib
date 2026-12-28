// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

// Package prometheus exposes low-cardinality GBL metrics on an independent
// management listener. It does not register a route on the application port.
package prometheus

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/gblgo/gbl"
	"github.com/gblgo/gbl/boot"
	"github.com/gblgo/gbl/boot/sdklog"
	prom "github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

func init() { boot.Register("observability.prometheus", configure) }

func configure(cfg boot.Config) (boot.Component, error) {
	opts := struct{ Listen string }{Listen: "127.0.0.1:9090"}
	if err := cfg.Bind("", &opts); err != nil {
		return boot.Component{}, err
	}
	if _, _, err := net.SplitHostPort(opts.Listen); err != nil {
		return boot.Component{}, err
	}
	return component(opts.Listen), nil
}

type metrics struct {
	requests, bytes, blocked, retries *prom.CounterVec
	duration                          *prom.HistogramVec
}

func newMetrics(r *prom.Registry) metrics {
	labels := []string{"direction", "method", "route", "service"}
	m := metrics{
		requests: prom.NewCounterVec(prom.CounterOpts{Name: "gbl_http_requests_total", Help: "Completed server requests and logical client calls."}, append(labels, "status")),
		bytes:    prom.NewCounterVec(prom.CounterOpts{Name: "gbl_http_response_bytes_total", Help: "Response body bytes written or read (final attempt)."}, labels),
		blocked:  prom.NewCounterVec(prom.CounterOpts{Name: "gbl_http_blocked_total", Help: "Requests rejected by a limiter or circuit breaker."}, labels),
		retries:  prom.NewCounterVec(prom.CounterOpts{Name: "gbl_http_retries_total", Help: "Additional client attempts."}, labels),
		duration: prom.NewHistogramVec(prom.HistogramOpts{Name: "gbl_http_duration_seconds", Help: "Time until completion, including writeback or retries.", Buckets: prom.DefBuckets}, labels),
	}
	r.MustRegister(m.requests, m.bytes, m.blocked, m.retries, m.duration)
	return m
}

func (m metrics) observe(x *boot.HTTP) func() {
	// Read the final status and attempt count at completion. One logical
	// call increments the request counter once, regardless of retries.
	return func() {
		direction := "server"
		if x.Client {
			direction = "client"
		}
		labels := []string{direction, x.Method, x.Route, x.Service}
		m.requests.WithLabelValues(append(labels, strconv.Itoa(x.Status))...).Inc()
		m.duration.WithLabelValues(labels...).Observe(x.Duration.Seconds())
		m.bytes.WithLabelValues(labels...).Add(float64(x.Bytes))
		if x.Blocked {
			m.blocked.WithLabelValues(labels...).Inc()
		}
		if x.Attempts > 1 {
			m.retries.WithLabelValues(labels...).Add(float64(x.Attempts - 1))
		}
	}
}

func component(address string) boot.Component {
	// Keep application metrics isolated from the process-wide default registry.
	registry := prom.NewRegistry()
	metrics := newMetrics(registry)
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.HandlerFor(registry, promhttp.HandlerOpts{ErrorLog: sdklog.Logger("prometheus")}))
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second}
	return boot.Component{
		HTTP: metrics.observe,
		Start: func(ctx context.Context) error {
			l, err := new(net.ListenConfig).Listen(ctx, "tcp", address)
			if err != nil {
				return err
			}
			go func() {
				if err := srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
					gbl.Error("prometheus listener stopped", "error", err)
				}
			}()
			return nil
		},
		Close: func(ctx context.Context) error {
			if err := srv.Shutdown(ctx); err != nil {
				return errors.Join(err, srv.Close())
			}
			return nil
		},
	}
}
