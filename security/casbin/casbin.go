// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

// Package casbin authorizes matched GBL routes using a Casbin model and policies.
package casbin

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	sdk "github.com/casbin/casbin/v3"
	"github.com/casbin/casbin/v3/log"
	"github.com/casbin/casbin/v3/model"
	"github.com/casbin/casbin/v3/persist"
	fileadapter "github.com/casbin/casbin/v3/persist/file-adapter"
	"github.com/gblgo/contrib/database"
	"github.com/gblgo/gbl"
	"github.com/gblgo/gbl/boot"
	"github.com/gblgo/gbl/boot/sdklog"
	"github.com/gblgo/gbl/requestscope"
)

// ErrUnavailable indicates that no authorization service is running.
var ErrUnavailable = errors.New("casbin: component unavailable")

type options struct {
	Model, Policy string
	Exclude       []string
}

type service struct {
	options
	mu     sync.Mutex
	engine atomic.Pointer[sdk.SyncedEnforcer]
}

var active atomic.Pointer[service]

func init() { boot.Register("security.casbin", configure) }

func configure(cfg boot.Config) (boot.Component, error) {
	var o options
	if err := cfg.Bind("", &o); err != nil {
		return boot.Component{}, err
	}
	if strings.TrimSpace(o.Model) == "" || strings.TrimSpace(o.Policy) == "" {
		return boot.Component{}, errors.New("casbin: model and policy are required")
	}
	for _, path := range o.Exclude {
		if !strings.HasPrefix(path, "/") || strings.ContainsAny(path, "*?#") {
			return boot.Component{}, errors.New("casbin: exclude requires exact route templates")
		}
	}
	s := &service{options: o}
	return boot.Component{
		RequestContext: true,
		Authorize:      s.authorize,
		Start:          s.start,
		Close: func(context.Context) error {
			active.CompareAndSwap(s, nil)
			return nil
		},
	}, nil
}

// start publishes the service only after the initial policy has loaded.
func (s *service) start(ctx context.Context) error {
	if err := s.load(ctx); err != nil {
		return err
	}
	if !active.CompareAndSwap(nil, s) {
		return errors.New("casbin: already started")
	}
	gbl.Info("Casbin authorization enabled", "database", s.Policy == "database")
	return nil
}

// Reload replaces the model and policies together. A failed reload leaves the
// current policy in service, including for requests already in progress.
func Reload() error {
	s := active.Load()
	if s == nil {
		return ErrUnavailable
	}
	if err := s.load(requestscope.Context()); err != nil {
		gbl.Error("Casbin policy reload failed")
		return err
	}
	gbl.Info("Casbin policy reloaded")
	return nil
}

// load builds a new enforcer off the request path before publishing it.
func (s *service) load(ctx context.Context) (err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	defer func() {
		if recover() != nil {
			err = errors.New("casbin: invalid model or policy")
		}
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	m, err := model.NewModelFromFile(s.Model)
	if err != nil {
		return fmt.Errorf("casbin: read model: %w", err)
	}
	if request := m["r"]["r"]; request == nil || len(request.Tokens) != 3 {
		return errors.New("casbin: model requires a subject, object and action")
	}
	e, err := sdk.NewSyncedEnforcer(m)
	if err != nil {
		return err
	}

	// The default formatter includes subjects and policies. Forward only safe
	// event fields through the SDK callback and suppress its stdout sink.
	logger := log.NewDefaultLogger()
	logger.SetOutput(io.Discard)
	if err := logger.SetLogCallback(logEvent); err != nil {
		return err
	}
	e.SetLogger(logger)
	if s.Policy == "database" {
		if err := loadDatabase(ctx, m); err != nil {
			return fmt.Errorf("casbin: load database policy: %w", err)
		}
		// Apply the same ordering as Casbin's file adapter before linking roles.
		if err := m.SortPoliciesBySubjectHierarchy(); err != nil {
			return err
		}
		if err := m.SortPoliciesByPriority(); err != nil {
			return err
		}
		if err := e.BuildRoleLinks(); err != nil {
			return err
		}
	} else {
		e.SetAdapter(fileadapter.NewAdapter(s.Policy))
		// The enforcer is still private. The base loader emits SDK policy events.
		if err := e.Enforcer.LoadPolicy(); err != nil {
			return fmt.Errorf("casbin: load file policy: %w", err)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.engine.Store(e)
	return nil
}

// logEvent omits request values and raw policy rules, including manual Enforce inputs.
func logEvent(entry *log.LogEntry) error {
	if entry.Error != nil {
		gbl.Error("Casbin SDK operation failed", "event", string(entry.EventType))
	} else if entry.EventType == log.EventEnforce && !entry.Allowed {
		gbl.Warn("Casbin access denied", "duration", entry.Duration)
	} else if entry.EventType == log.EventLoadPolicy {
		gbl.Info("Casbin policy loaded", "rules", entry.RuleCount)
	} else if entry.EventType == log.EventEnforce {
		sdklog.Logger("casbin").Debug("Casbin access granted")
	}
	return nil
}

// loadDatabase reads the conventional casbin_rule table using the application
// pool. The adapter never migrates, writes to, or closes the datasource.
func loadDatabase(ctx context.Context, m model.Model) error {
	db, err := database.DB()
	if err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, "SELECT ptype, v0, v1, v2, v3, v4, v5 FROM casbin_rule ORDER BY id")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var typ string
		var v [6]sql.NullString
		if err := rows.Scan(&typ, &v[0], &v[1], &v[2], &v[3], &v[4], &v[5]); err != nil {
			return err
		}
		rule := []string{typ}
		for _, col := range v {
			rule = append(rule, col.String)
		}
		for len(rule) > 1 && rule[len(rule)-1] == "" {
			rule = rule[:len(rule)-1]
		}
		if err := persist.LoadPolicyArray(rule, m); err != nil {
			return err
		}
	}
	return rows.Err()
}

// Enforce checks an explicit subject, object and action against the live policy.
func Enforce(subject, object, action string) (bool, error) {
	s := active.Load()
	if s == nil {
		return false, ErrUnavailable
	}
	return s.engine.Load().Enforce(subject, object, action)
}

// authorize trusts only identity established by an authentication guard.
// The object is the route template, so user-controlled IDs never enter policy logs.
func (s *service) authorize(c *gbl.Context) {
	if slices.Contains(s.Exclude, c.RoutePattern()) {
		return
	}
	sub, _ := c.Get[string]("gbl.security.subject")
	if strings.TrimSpace(sub) == "" {
		c.AbortWithStatusJSON(http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	allowed, err := Enforce(sub, c.RoutePattern(), c.Method())
	if err != nil {
		gbl.Error("Casbin policy evaluation failed", "route", c.RoutePattern())
		c.AbortWithStatusJSON(http.StatusInternalServerError, map[string]string{"error": "authorization failed"})
		return
	}
	if !allowed {
		c.AbortWithStatusJSON(http.StatusForbidden, map[string]string{"error": "forbidden"})
	}
}
