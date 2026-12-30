// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package gorm

import (
	"database/sql"
	"regexp"

	"github.com/gblgo/contrib/database"
	"github.com/gblgo/gbl/boot/sdklog"
	sdk "gorm.io/gorm"
	"gorm.io/plugin/dbresolver"
)

// A pool is already open and owned by Boot. DBResolver needs only its
// ConnPool, so avoid another driver handshake against an offline replica.
type existingPool struct {
	sdk.Dialector
	pool *sql.DB
}

func (p existingPool) Initialize(db *sdk.DB) error {
	db.ConnPool = p.pool
	return nil
}

// DBResolver owns operation classification and transaction handling. Share
// the native SQL selection policy so both APIs see the same live replicas.
func routeReads(db *sdk.DB, primary *sql.DB, name string) error {
	replicas, err := database.ReplicaPools()
	if err != nil || len(replicas) == 0 {
		return err
	}
	// DBResolver skips policy evaluation for a single candidate. Include the
	// fallback primary even when only one replica is configured.
	candidates := []sdk.Dialector{existingPool{db.Dialector, primary}}
	for _, pool := range replicas {
		candidates = append(candidates, existingPool{db.Dialector, pool})
	}
	policy := dbresolver.PolicyFunc(func(_ []sdk.ConnPool) sdk.ConnPool {
		if database.SourceName() == name {
			if reader, err := database.ReadDB(); err == nil {
				return reader
			}
		}
		return primary
	})
	if err := db.Use(dbresolver.Register(dbresolver.Config{Replicas: candidates, Policy: policy})); err != nil {
		return err
	}

	// DBResolver recognizes FOR UPDATE. Also pin dialect-specific locks,
	// stateful expressions and compound raw statements supported by GBL.
	pin := func(tx *sdk.DB) {
		stmt := tx.Statement
		if stmt.Context.Value(database.GlobalTxKey{}) != nil || stmt.Context.Value(database.LocalTxKey{}) != nil ||
			(stmt.SQL.Len() != 0 && primarySQL.MatchString(stmt.SQL.String())) {
			dbresolver.Write.ModifyStatement(stmt)
		}
	}
	if err := db.Callback().Query().After("gorm:db_resolver").Before("gorm:query").Register("gbl:consistency", pin); err != nil {
		return err
	}
	if err := db.Callback().Row().After("gorm:db_resolver").Before("gorm:row").Register("gbl:consistency", pin); err != nil {
		return err
	}
	// Exec always targets the primary, even for SQL that begins with SELECT.
	if err := db.Callback().Raw().After("gorm:db_resolver").Before("gorm:raw").Register("gbl:exec", func(tx *sdk.DB) {
		dbresolver.Write.ModifyStatement(tx.Statement)
	}); err != nil {
		return err
	}
	sdklog.Logger("gorm").Infof("DBResolver enabled for source %s with %d replica(s)", name, len(replicas))
	return nil
}

var primarySQL = regexp.MustCompile(`(?i)\b(for|lock|into|nextval|setval|get_lock|release_lock|last_insert_id)\b|;\s*\S|/\*|--|#`)
