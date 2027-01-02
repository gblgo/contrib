// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package zap

import (
	"testing"

	"github.com/gblgo/gbl/boot/sdklog"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

func TestOnlySDKDebugIsFiltered(t *testing.T) {
	sink, observed := observer.New(zapcore.DebugLevel)
	a := &adapter{console: sink}
	a.rules.Store(&rules{level: zapcore.InfoLevel})
	a.Info("ordinary", "component", "nacos", "sdkLevel", "debug")
	a.Info("sdk", "component", sdklog.Logger("nacos"), "sdkLevel", "debug")
	if observed.Len() != 1 || observed.All()[0].Message != "ordinary" {
		t.Fatal(observed.All())
	}
}
