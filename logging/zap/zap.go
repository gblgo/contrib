// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

// Package zap installs a Boot-managed application logger for gbl.logging.
package zap

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/gblgo/gbl"
	"github.com/gblgo/gbl/boot"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"gopkg.in/natefinch/lumberjack.v2"
)

// init declares the logger without opening files during package initialization.
func init() { boot.RegisterLogger("logging", configure) }

// options holds the logging settings after Boot removes the enabled switch.
type options struct {
	Level, Format string
	Console       bool
	File          struct {
		Enabled    bool
		Path       string
		MaxSize    int `yaml:"max-size"`
		MaxBackups int `yaml:"max-backups"`
		MaxAge     int `yaml:"max-age"`
		Compress   bool
	}
	Access struct{ Enabled bool } `yaml:"access-log"`
	Redact []string               `yaml:"redact-fields"`
}

// rules holds the immutable settings used for a single logging decision.
type rules struct {
	level  zapcore.Level
	access bool
	redact map[string]bool
}

// read validates the merged configuration without touching live outputs.
func read(cfg boot.Config) (options, *rules, error) {
	o := options{Level: "info", Format: "json", Console: true}
	o.File.Path = "logs/app.log"
	o.File.MaxSize, o.File.MaxBackups, o.File.MaxAge = 100, 10, 30
	if err := cfg.Bind("", &o); err != nil {
		return o, nil, err
	}
	r := &rules{access: o.Access.Enabled, redact: map[string]bool{}}
	if err := r.level.UnmarshalText([]byte(o.Level)); err != nil || r.level < zap.DebugLevel || r.level > zap.ErrorLevel || o.Level == "" {
		return o, nil, errors.New("logging.level must be debug, info, warn or error")
	}
	if o.Format != "json" && o.Format != "text" {
		return o, nil, errors.New("logging.format must be json or text")
	}
	if !o.Console && !o.File.Enabled {
		return o, nil, errors.New("logging requires a console or file output")
	}
	if f := o.File; f.Enabled && (strings.TrimSpace(f.Path) == "" || f.MaxSize < 1 || f.MaxBackups < 0 || f.MaxAge < 0) {
		return o, nil, errors.New("invalid logging.file path or rotation limits")
	}
	for _, field := range o.Redact {
		key := normalize(field)
		if key == "" {
			return o, nil, errors.New("empty logging.redact-fields entry")
		}
		r.redact[key] = true
	}
	return o, r, nil
}

// adapter owns the output writers and protect them from concurrent shutdown.
type adapter struct {
	mu            sync.RWMutex
	closed        bool
	service       string
	rules         atomic.Pointer[rules]
	console, file zapcore.Core
	writer        *lumberjack.Logger
}

// configure binds the service name once and stage rule changes until Boot accepts the whole update.
func configure(cfg boot.Config) (gbl.Logger, boot.Component, error) {
	opts, r, err := read(cfg)
	if err != nil {
		return nil, boot.Component{}, err
	}
	a := &adapter{}
	if err := cfg.Bind("application.name", &a.service); err != nil {
		return nil, boot.Component{}, err
	}
	a.rules.Store(r)
	return a, boot.Component{
		RequestContext: true,
		HTTP:           a.observe,
		Start: func(ctx context.Context) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			return a.start(opts)
		},
		Close: a.close,
		Reload: func(next boot.Config) (func() error, error) {
			var enabled bool
			if err := next.Bind("logging.enabled", &enabled); err != nil {
				return nil, err
			}
			// Switching implementations requires restart.
			if !enabled {
				return nil, nil
			}
			_, updated, err := read(next)
			if err != nil {
				return nil, err
			}
			return func() error { a.rules.Store(updated); return nil }, nil
		},
	}, nil
}

// start opens the configured outputs before Boot publishes the logger.
func (a *adapter) start(o options) error {
	newCore := func(out zapcore.WriteSyncer) zapcore.Core {
		cfg := zap.NewProductionEncoderConfig()
		cfg.EncodeTime = zapcore.ISO8601TimeEncoder
		var encoder zapcore.Encoder
		if o.Format == "text" {
			encoder = zapcore.NewConsoleEncoder(cfg)
		} else {
			encoder = zapcore.NewJSONEncoder(cfg)
		}
		return zapcore.NewCore(encoder, out, zap.DebugLevel)
	}
	if o.Console {
		a.console = newCore(zapcore.Lock(zapcore.AddSync(os.Stderr)))
	}
	if f := o.File; f.Enabled {
		if err := os.MkdirAll(filepath.Dir(f.Path), 0750); err != nil {
			return fmt.Errorf("logging directory: %w", err)
		}
		// Lumberjack opens lazily. Detect invalid destinations before publication.
		file, err := os.OpenFile(f.Path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0640)
		if err != nil {
			return fmt.Errorf("logging file: %w", err)
		}
		if err = file.Close(); err != nil {
			return err
		}
		a.writer = &lumberjack.Logger{Filename: f.Path, MaxSize: f.MaxSize, MaxAge: f.MaxAge, MaxBackups: f.MaxBackups, Compress: f.Compress}
		a.file = newCore(zapcore.AddSync(a.writer))
	}
	return nil
}

// close waits for active writers and release the rotating file exactly once.
func (a *adapter) close(context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return nil
	}
	a.closed = true
	// stderr is unbuffered and not owned by the adapter.
	if a.file != nil {
		return errors.Join(a.file.Sync(), a.writer.Close())
	}
	return nil
}
