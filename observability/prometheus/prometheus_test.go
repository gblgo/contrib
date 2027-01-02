// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package prometheus

import (
	"testing"
	"time"

	"github.com/gblgo/gbl/boot"
	prom "github.com/prometheus/client_golang/prometheus"
)

func TestFinalAttemptMetrics(t *testing.T) {
	r := prom.NewRegistry()
	m := newMetrics(r)
	x := &boot.HTTP{Client: true, Method: "GET", Route: "/jobs/{id}", Service: "jobs"}
	finish := m.observe(x)
	x.Attempts, x.Status, x.Bytes, x.Duration = 3, 200, 42, time.Second
	finish()
	blocked := &boot.HTTP{Client: true, Method: "GET", Route: "/jobs/{id}", Service: "jobs", Blocked: true}
	m.observe(blocked)()
	families, err := r.Gather()
	if err != nil {
		t.Fatal(err)
	}
	counters := map[string]float64{"gbl_http_requests_total/200": 1, "gbl_http_requests_total/0": 1, "gbl_http_response_bytes_total": 42, "gbl_http_retries_total": 2, "gbl_http_blocked_total": 1}
	for _, family := range families {
		for _, metric := range family.GetMetric() {
			name := family.GetName()
			for _, pair := range metric.GetLabel() {
				if pair.GetName() == "status" {
					name += "/" + pair.GetValue()
				}
			}
			if name == "gbl_http_duration_seconds" {
				if h := metric.GetHistogram(); h.GetSampleCount() != 2 || h.GetSampleSum() != 1 {
					t.Fatalf("duration: %v", h)
				}
				continue
			}
			want, ok := counters[name]
			if got := metric.GetCounter().GetValue(); !ok || got != want {
				t.Fatalf("%s=%v want %v", name, got, want)
			}
			delete(counters, name)
		}
	}
	if len(counters) != 0 || len(families) != 5 {
		t.Fatalf("missing metrics: %v", counters)
	}
}
