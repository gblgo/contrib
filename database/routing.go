// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/alexliesenfeld/health"
	resolver "github.com/bxcodec/dbresolver/v2"
	"github.com/gblgo/gbl/boot/sdklog"
	"github.com/gblgo/gbl/requestscope"
)

// DefaultSource names the primary configured directly under gbl.datasource.
const DefaultSource = "default"

// GlobalTxKey marks a live coordinator transaction without importing its SDK.
type GlobalTxKey struct{}
type sourceKey struct{}
type primaryKey struct{}

type replica struct {
	db   *sql.DB
	down atomic.Bool
}

type source struct {
	primary  *sql.DB
	replicas []*replica
	mu       sync.Mutex
	healthy  atomic.Pointer[[]*sql.DB]
	reader   resolver.RoundRobinLoadBalancer[*sql.DB]
}

type registry struct {
	sources   map[string]*source
	timeout   time.Duration
	primaries health.Checker
	replicas  health.Checker
}

func (r *registry) add(spec poolSpec, db *sql.DB) {
	if spec.replica == 0 {
		r.sources[spec.name] = &source{primary: db}
		return
	}
	s := r.sources[spec.name]
	s.replicas = append(s.replicas, &replica{db: db})
}

// Publish immutable routing snapshots on health changes. Serialize
// writers so concurrent health events cannot overwrite a newer list.
func (s *source) setDown(node *replica, down bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if node.down.Swap(down) == down {
		return false
	}
	s.healthy.Store(nil)
	return true
}

func (s *source) readers() []*sql.DB {
	if p := s.healthy.Load(); p != nil {
		return *p
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.healthy.Load(); p != nil {
		return *p
	}
	list := make([]*sql.DB, 0, len(s.replicas))
	for _, node := range s.replicas {
		if !node.down.Load() {
			list = append(list, node.db)
		}
	}
	s.healthy.Store(&list)
	return list
}

// startChecks keeps mandatory primary checks separate from replica health.
// The health library owns scheduling, deadlines and worker shutdown. Only
// transitions are logged, without raw driver diagnostics or credentials.
func (r *registry) startChecks(ctx context.Context) error {
	options := []health.CheckerOption{health.WithTimeout(r.timeout), health.WithDisabledCache(), health.WithDisabledAutostart()}
	var primary, initial, periodic []health.CheckerOption
	for name, s := range r.sources {
		primary = append(primary, health.WithCheck(health.Check{Name: name, Check: s.primary.PingContext}))
		for i, node := range s.replicas {
			check := health.Check{
				Name: fmt.Sprintf("%s/%d", name, i+1), Check: node.db.PingContext, Timeout: r.timeout,
				StatusListener: func(_ context.Context, label string, state health.CheckState) {
					down := state.Status != health.StatusUp
					if !s.setDown(node, down) {
						return
					}
					if down {
						sdklog.Logger("database").Warnf("Replica %s unavailable, excluding it from reads", label)
					} else {
						sdklog.Logger("database").Infof("Replica %s recovered", label)
					}
				},
			}
			initial = append(initial, health.WithCheck(check))
			periodic = append(periodic, health.WithPeriodicCheck(10*time.Second, 10*time.Second, check))
		}
	}
	r.primaries = health.NewChecker(append(primary, options...)...)
	if err := r.check(ctx); err != nil {
		return err
	}
	if len(initial) > 0 {
		// A replica outage never makes the primary unready.
		health.NewChecker(append(initial, options...)...).Check(ctx)
		if err := ctx.Err(); err != nil {
			return err
		}
		r.replicas = health.NewChecker(append(periodic, health.WithTimeout(r.timeout))...)
	}
	return nil
}

func (r *registry) check(ctx context.Context) error {
	if r.primaries == nil {
		return ErrUnavailable
	}
	result := r.primaries.Check(ctx)
	if err := ctx.Err(); err != nil {
		return err
	}
	for name, state := range result.Details {
		if state.Status != health.StatusUp {
			return fmt.Errorf("database: primary ping failed for source %s", name)
		}
	}
	return nil
}

func (r *registry) close() error {
	if r.replicas != nil {
		r.replicas.Stop()
	}
	var result error
	for _, s := range r.sources {
		for _, node := range s.replicas {
			result = errors.Join(result, node.db.Close())
		}
		result = errors.Join(result, s.primary.Close())
	}
	return result
}

// SourceName returns the synchronous call's selected datasource.
func SourceName() string {
	return sourceFromContext(requestscope.Context())
}

func sourceFromContext(ctx context.Context) string {
	if name, ok := ctx.Value(sourceKey{}).(string); ok {
		return name
	}
	return DefaultSource
}

// DefaultDB always returns the infrastructure pool, even in a named business scope.
func DefaultDB() (*sql.DB, error) {
	r := active.Load()
	if r == nil {
		return nil, ErrUnavailable
	}
	return r.sources[DefaultSource].primary, nil
}

// DB returns the selected primary pool. Boot owns Close. A native pool
// cannot join a local GORM transaction: use the transaction handle for that.
func DB() (*sql.DB, error) {
	r := active.Load()
	if r == nil {
		return nil, ErrUnavailable
	}
	return r.sources[SourceName()].primary, nil
}

// ReplicaPools returns Boot-owned handles for ORM registration only.
// Use ReadDB at query time to honor health, consistency and transaction state.
func ReplicaPools() ([]*sql.DB, error) {
	r := active.Load()
	if r == nil {
		return nil, ErrUnavailable
	}
	var pools []*sql.DB
	for _, node := range r.sources[SourceName()].replicas {
		pools = append(pools, node.db)
	}
	return pools, nil
}

// ReadDB selects a healthy replica or the primary. Only use it for reads.
// Obtain a fresh handle per operation so routing follows the current scope.
func ReadDB() (*sql.DB, error) {
	r := active.Load()
	if r == nil {
		return nil, ErrUnavailable
	}
	ctx := requestscope.Context()
	s := r.sources[sourceFromContext(ctx)]
	if len(s.replicas) > 0 && ctx.Value(primaryKey{}) == nil && !inTransaction(ctx) {
		healthy := s.readers()
		if len(healthy) > 0 {
			return s.reader.Resolve(healthy), nil
		}
	}
	return s.primary, nil
}

func inTransaction(ctx context.Context) bool {
	return ctx.Value(LocalTxKey{}) != nil || ctx.Value(GlobalTxKey{}) != nil
}

// WithSource selects a named datasource for synchronous native SQL, GORM and
// Mapper calls. A transaction cannot change its source halfway through.
func WithSource(name string, fn func() error) error {
	r := active.Load()
	if r == nil {
		return ErrUnavailable
	}
	if _, ok := r.sources[name]; !ok {
		return errors.New("database: unknown datasource")
	}
	ctx := requestscope.Context()
	if inTransaction(ctx) && name != sourceFromContext(ctx) {
		return errors.New("database: cannot switch datasource during a transaction")
	}
	return scoped(context.WithValue(ctx, sourceKey{}, name), fn)
}

// WithPrimary forces synchronous reads to the primary without starting a transaction.
func WithPrimary(fn func() error) error {
	return scoped(context.WithValue(requestscope.Context(), primaryKey{}, true), fn)
}

func scoped(ctx context.Context, fn func() error) error {
	if fn == nil {
		return errors.New("database: callback required")
	}
	var result error
	requestscope.Capture().RunRequest(func() context.Context { return ctx }, func() { result = fn() })
	return result
}
