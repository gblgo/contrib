// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package jwt

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTokenRoundTrip(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		path := filepath.Join(dir, name+".pem")
		if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: name, Bytes: data}), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	s := &service{options: options{Algorithm: "RS256", Issuer: "test", Audience: "test-client", Expiration: time.Minute, PublicKey: write("PUBLIC KEY", pub), PrivateKey: write("RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(key))}}
	if err := s.start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer active.CompareAndSwap(s, nil)
	raw, err := Sign(42, map[string]any{"team": "demo"})
	if err != nil {
		t.Fatal(err)
	}
	claims, err := Verify(raw)
	if err != nil || claims["sub"] != "42" || claims["team"] != "demo" {
		t.Fatalf("round trip failed: %v", err)
	}
}
