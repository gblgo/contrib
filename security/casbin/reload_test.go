// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package casbin

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInvalidReloadKeepsPolicy(t *testing.T) {
	dir := t.TempDir()
	s := &service{options: options{Model: filepath.Join(dir, "model.conf"), Policy: filepath.Join(dir, "policy.csv")}}
	model := `[request_definition]
r = sub, obj, act
[policy_definition]
p = sub, obj, act
[policy_effect]
e = some(where (p.eft == allow))
[matchers]
m = r.sub == p.sub && r.obj == p.obj && r.act == p.act
`
	if err := os.WriteFile(s.Model, []byte(model), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.Policy, []byte("p, alice, /orders, GET\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer active.CompareAndSwap(s, nil)
	s.Policy = filepath.Join(dir, "missing.csv")
	if err := Reload(); err == nil {
		t.Fatal("expected reload error")
	}
	if ok, err := Enforce("alice", "/orders", "GET"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if ok, err := Enforce("alice", "/orders", "POST"); err != nil || ok {
		t.Fatal(ok, err)
	}
}
