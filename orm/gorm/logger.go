// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package gorm

import (
	"context"
	"time"

	"github.com/gblgo/gbl"
	"github.com/gblgo/gbl/boot/sdklog"
	"gorm.io/gorm/logger"
)

// ormLogger preserves GORM log levels without rendering SQL or its parameters.
type ormLogger logger.LogLevel

// LogMode returns an independent level for a GORM session, including DB.Debug calls.
func (l ormLogger) LogMode(level logger.LogLevel) logger.Interface { return ormLogger(level) }

// Info forwards informational messages when enabled for this session.
func (l ormLogger) Info(_ context.Context, format string, v ...any) {
	if l >= ormLogger(logger.Info) {
		sdklog.Logger("gorm").Infof(format, v...)
	}
}

// Warn applies the session warning threshold before forwarding the message.
func (l ormLogger) Warn(_ context.Context, format string, v ...any) {
	if l >= ormLogger(logger.Warn) {
		sdklog.Logger("gorm").Warnf(format, v...)
	}
}

// Error honors silent sessions when reporting a database error.
func (l ormLogger) Error(_ context.Context, format string, v ...any) {
	if l >= ormLogger(logger.Error) {
		sdklog.Logger("gorm").Errorf(format, v...)
	}
}

// Trace reports latency and failures without calling the SQL formatter, which may expose parameters.
func (l ormLogger) Trace(_ context.Context, start time.Time, _ func() (string, int64), err error) {
	elapsed := time.Since(start)
	switch {
	case err != nil && l >= ormLogger(logger.Error):
		gbl.Error("gorm: query failed", "duration", elapsed, "error", err)
	case elapsed > 200*time.Millisecond && l >= ormLogger(logger.Warn):
		gbl.Warn("gorm: slow query", "duration", elapsed)
	case l >= ormLogger(logger.Info):
		gbl.Info("gorm: query", "duration", elapsed)
	}
}
