// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package database

import (
	"database/sql"
	"fmt"
	"testing"
)

func BenchmarkReadDB(b *testing.B) {
	for _, n := range []int{0, 8, 64} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			s := &source{primary: new(sql.DB)}
			for range n {
				s.replicas = append(s.replicas, &replica{db: new(sql.DB)})
			}
			prev := active.Swap(&registry{sources: map[string]*source{DefaultSource: s}})
			defer active.Store(prev)
			for b.Loop() {
				if _, err := ReadDB(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestHealthChangesReplaceSnapshot(t *testing.T) {
	a, b := &replica{db: new(sql.DB)}, &replica{db: new(sql.DB)}
	s := &source{replicas: []*replica{a, b}}
	before := s.readers()
	s.setDown(a, true)
	if got := s.readers(); len(got) != 1 || got[0] != b.db || before[0] != a.db {
		t.Fatal("bad routing after failure")
	}
	s.setDown(b, true)
	if len(s.readers()) != 0 {
		t.Fatal("failed nodes remain")
	}
	s.setDown(a, false)
	if got := s.readers(); len(got) != 1 || got[0] != a.db {
		t.Fatal("bad recovery")
	}
}
