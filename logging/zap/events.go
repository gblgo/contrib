// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package zap

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/gblgo/gbl/boot"
	"github.com/gblgo/gbl/boot/sdklog"
	"github.com/gblgo/gbl/requestscope"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// Info forwards informational events, including tagged SDK debug messages.
func (a *adapter) Info(msg string, kv ...any) { a.write(nil, zap.InfoLevel, msg, kv, false) }

// Warn writes a warning with the current request trace when available.
func (a *adapter) Warn(msg string, kv ...any) { a.write(nil, zap.WarnLevel, msg, kv, false) }

// Error writes an error without terminating the application.
func (a *adapter) Error(msg string, kv ...any) { a.write(nil, zap.ErrorLevel, msg, kv, false) }

// Print keeps console banners intact while recording a structured file event.
func (a *adapter) Print(msg string, kv ...any) { a.write(nil, zap.InfoLevel, msg, kv, true) }

// normalize matches field names across common case and separator conventions.
func normalize(key string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || r == '_' || r == '.' || r == ' ' {
			return -1
		}
		if 'A' <= r && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, key)
}

// sensitive checks built-in credential names plus configured full paths and leaf keys.
func (r *rules) sensitive(key string) bool {
	if sdklog.SensitiveField(key) || r.redact[normalize(key)] {
		return true
	}
	i := strings.LastIndexByte(key, '.')
	return i >= 0 && r.redact[normalize(key[i+1:])]
}

// observe records the route template and final response metadata without
// collecting URLs, bodies or headers.
func (a *adapter) observe(x *boot.HTTP) func() {
	if !a.rules.Load().access {
		return nil
	}
	return func() {
		kv := []any{"method", x.Method, "route", x.Route, "status", x.Status, "durationMs", float64(x.Duration) / float64(time.Millisecond), "bytes", x.Bytes}
		if x.Client {
			kv = append(kv, "direction", "client", "target", x.Service, "attempts", x.Attempts)
		} else {
			kv = append(kv, "direction", "server")
		}
		level := zap.InfoLevel
		if x.Status >= 500 || x.Panicked {
			level = zap.ErrorLevel
		} else if x.Status >= 400 || x.Err != nil || x.Blocked {
			level = zap.WarnLevel
		}
		a.write(x, level, "http", kv, false)
	}
}

// write uses one rule snapshot and trace context for both outputs.
func (a *adapter) write(exchange *boot.HTTP, level zapcore.Level, msg string, kv []any, raw bool) {
	r := a.rules.Load()
	metadata := kv
	if len(metadata) >= 2 && metadata[0] == "eventTime" {
		metadata = metadata[2:]
	}
	if level == zap.InfoLevel && len(metadata) >= 4 && metadata[0] == "component" && metadata[2] == "sdkLevel" && metadata[3] == "debug" {
		// Only the SDK bridge tags its component with sdklog.Logger. A normal
		// application event can have the same field names and values.
		if _, tagged := metadata[1].(sdklog.Logger); tagged {
			level = zap.DebugLevel
		}
	}
	if !raw && level < r.level {
		return
	}
	entry := zapcore.Entry{Level: level, Time: time.Now(), Message: msg}
	fields := make([]zap.Field, 0, len(kv)/2+4)
	if a.service != "" {
		fields = append(fields, zap.String("service", a.service))
	}
	var ctx context.Context
	if exchange != nil {
		ctx = exchange.Context
	}
	if ctx == nil {
		ctx = requestscope.Context()
	}
	span := trace.SpanContextFromContext(ctx)
	if !span.IsValid() {
		if detached := requestscope.TraceContext(); detached != nil {
			span = trace.SpanContextFromContext(detached)
		}
	}
	if span.IsValid() {
		fields = append(fields, zap.String("traceId", span.TraceID().String()), zap.String("spanId", span.SpanID().String()))
	}
	var text strings.Builder
	if raw {
		text.WriteString(msg)
	}
	for i := 0; i < len(kv); i += 2 {
		k, v := "value", kv[i]
		if i+1 < len(kv) {
			k, v = fmt.Sprint(kv[i]), kv[i+1]
		}
		if r.sensitive(k) {
			v = "[REDACTED]"
		}
		switch k {
		case "ts", "level", "msg", "traceId", "spanId", "service":
			k = "field." + k
		}
		fields = append(fields, zap.Any(k, v))
		if raw {
			fmt.Fprintf(&text, " %s=%v", k, v)
		}
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.closed {
		return
	}
	if a.console != nil {
		if raw {
			// Keep the framework's preformatted logo intact, even at level error.
			line := text.String()
			if !strings.HasSuffix(line, "\n") {
				line += "\n"
			}
			_, _ = os.Stderr.WriteString(line)
		} else {
			report(a.console.Write(entry, fields))
		}
	}
	if a.file != nil {
		report(a.file.Write(entry, fields))
	}
}

// report bypasses the failed writer to avoid recursive logging.
func report(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "gbl: log write failed:", err)
	}
}
