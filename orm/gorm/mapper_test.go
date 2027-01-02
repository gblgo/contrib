// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

//go:build cgo

package gorm

import (
	"errors"
	"math"
	"testing"

	"github.com/gblgo/contrib/database"
	"gorm.io/driver/sqlite"
	sdk "gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type ledgerEntry struct {
	Key   int `gorm:"primaryKey"`
	Label string
}

func testLedger(t *testing.T) BaseMapper[ledgerEntry, int] {
	t.Helper()
	db, err := sdk.Open(sqlite.Open(":memory:"), &sdk.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	pool.SetMaxOpenConns(1)
	t.Cleanup(func() {
		if err := pool.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := db.AutoMigrate(&ledgerEntry{}); err != nil {
		t.Fatal(err)
	}
	all := sessions{database.DefaultSource: db}
	if !active.CompareAndSwap(nil, &all) {
		t.Fatal("unexpected active session")
	}
	t.Cleanup(func() { active.CompareAndSwap(&all, nil) })
	return NewMapper[ledgerEntry, int]()
}

func TestMapperSQLite(t *testing.T) {
	m := testLedger(t)
	if err := m.InsertBatch([]ledgerEntry{{3, "third"}, {1, "first"}, {2, "second"}}); err != nil {
		t.Fatal(err)
	}
	if rows, err := m.Page(2, 2); err != nil || len(rows) != 1 || rows[0].Key != 3 {
		t.Fatalf("page: %v %v", rows, err)
	}
	if _, err := m.Page(math.MaxInt, 2); err == nil {
		t.Error("accepted overflowing offset")
	}
	if err := m.UpdateById(&ledgerEntry{Key: 2}); err != nil {
		t.Fatal(err)
	}
	if err := m.UpdateById(&ledgerEntry{Key: 4}); err != nil {
		t.Fatal(err)
	}
	if row, err := m.GetById(2); err != nil || row == nil || row.Label != "" {
		t.Fatalf("zero update: %+v %v", row, err)
	}
	if err := m.DeleteById(1); err != nil {
		t.Fatal(err)
	}
	if row, err := m.GetById(1); err != nil || row != nil {
		t.Fatalf("missing row: %+v %v", row, err)
	}
	if n, err := m.Count(); err != nil || n != 2 {
		t.Fatalf("unexpected inserts: %d %v", n, err)
	}
	if rows, err := Select[[]ledgerEntry]("SELECT * FROM ledger_entries WHERE 1=0"); err != nil || rows == nil || len(rows) != 0 {
		t.Fatalf("empty rows: %#v %v", rows, err)
	}
	if row, err := Select[*ledgerEntry]("SELECT * FROM ledger_entries WHERE 1=0"); err != nil || row != nil {
		t.Fatalf("empty row: %#v %v", row, err)
	}
}

func TestNestedMapperRollback(t *testing.T) {
	m := testLedger(t)
	rejected := errors.New("rejected")
	err := Transaction(func() error {
		if err := m.Insert(&ledgerEntry{Key: 1}); err != nil {
			return err
		}
		err := Transaction(func() error {
			if _, err := Exec("INSERT INTO ledger_entries (key) VALUES (?)", 2); err != nil {
				return err
			}
			return rejected
		})
		if !errors.Is(err, rejected) {
			t.Errorf("inner error: %v", err)
		}
		return m.Insert(&ledgerEntry{Key: 3})
	})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := m.List()
	if err != nil || len(rows) != 2 || rows[0].Key != 1 || rows[1].Key != 3 {
		t.Fatalf("rows: %+v %v", rows, err)
	}
}
