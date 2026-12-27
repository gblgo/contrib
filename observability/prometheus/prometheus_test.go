// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package prometheus

import (
	"net"
	"testing"
	"time"

	"github.com/gblgo/gbl/boot"
	prom "github.com/prometheus/client_golang/prometheus"
)

func TestMetricsAndPortConflict(t *testing.T) {
	reg := prom.NewRegistry()
	m := newMetrics(reg)
	for range 2 {
		x := &boot.HTTP{Method: "GET", Route: "/orders/{id}", Client: true, Service: "peer"}
		end := m.observe(x)
		x.Duration = 5 * time.Millisecond
		x.Status = 503
		x.Attempts = 3
		x.Bytes = 16
		end()
	}
	gathered, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]float64{"gbl_http_requests_total": 2, "gbl_http_response_bytes_total": 32, "gbl_http_retries_total": 4}
	for _, f := range gathered {
		if len(f.Metric) != 1 {
			t.Error("unexpected label cardinality")
		}
		if value, ok := want[f.GetName()]; ok {
			if f.Metric[0].GetCounter().GetValue() != value {
				t.Errorf("wrong %s", f.GetName())
			}
			delete(want, f.GetName())
		}
	}
	if len(want) != 0 {
		t.Fatal("missing counters", want)
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	c := component(l.Addr().String())
	if c.Start(t.Context()) == nil {
		t.Error("ignored listener conflict")
	}
	if err := c.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
}
