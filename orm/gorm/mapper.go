// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package gorm

import (
	"errors"
	"math"
	"reflect"

	sdk "gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// BaseMapper uses GORM's model metadata, including TableName and primaryKey.
// T is a model value, K the type of its single primary key.
type BaseMapper[T any, K comparable] interface {
	Insert(*T) error
	// InsertBatch writes up to 100 rows per batch and accepts an empty slice.
	InsertBatch([]T) error
	// UpdateById writes zero-valued fields and skips associations.
	UpdateById(*T) error
	DeleteById(K) error
	// GetById returns (nil, nil) when no row matches the primary key.
	GetById(K) (*T, error)
	// List returns all matching rows in ascending primary key order.
	List() ([]T, error)
	Count() (int64, error)
	// Page uses one-based page numbers and does not issue a count query.
	Page(page, size int) ([]T, error)
}

// NewMapper returns a stateless proxy. The CLI initializes package variables
// for the application. No connection or transaction is captured here.
func NewMapper[T any, K comparable]() BaseMapper[T, K] { return mapper[T, K]{} }

type mapper[T any, K comparable] struct{}

func (mapper[T, K]) Insert(row *T) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Create(row).Error
}

func (mapper[T, K]) InsertBatch(rows []T) error {
	if len(rows) == 0 {
		return nil
	}
	db, err := DB()
	if err != nil {
		return err
	}
	return db.CreateInBatches(&rows, 100).Error
}

// UpdateById includes zero values and never inserts a missing row.
func (mapper[T, K]) UpdateById(row *T) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Select("*").Omit(clause.Associations).Updates(row).Error
}

func (mapper[T, K]) DeleteById(id K) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Where(clause.Eq{Column: clause.PrimaryColumn, Value: id}).Delete(new(T)).Error
}

func (mapper[T, K]) GetById(id K) (*T, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	row := new(T)
	err = db.Where(clause.Eq{Column: clause.PrimaryColumn, Value: id}).Take(row).Error
	if errors.Is(err, sdk.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return row, nil
}

func (mapper[T, K]) Count() (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var n int64
	err = db.Model(new(T)).Count(&n).Error
	return n, err
}

func (mapper[T, K]) List() ([]T, error) { return list[T](0, 0) }

// Page is one-based, sorted by primary key. Count is a separate query.
func (mapper[T, K]) Page(page, size int) ([]T, error) {
	if page < 1 || size < 1 || page-1 > math.MaxInt/size {
		return nil, errors.New("gorm: invalid page or size")
	}
	return list[T]((page-1)*size, size)
}

func list[T any](offset, limit int) ([]T, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	db = db.Order(clause.OrderByColumn{Column: clause.PrimaryColumn})
	if limit != 0 {
		db = db.Limit(limit).Offset(offset)
	}
	var rows []T
	err = db.Find(&rows).Error
	return rows, err
}

// Select executes a Mapper query with named or positional arguments. A missing
// row yields the zero value (nil for pointers) or an empty result slice.
func Select[T any](query string, args ...any) (T, error) {
	var value T
	db, err := DB()
	if err != nil {
		return value, err
	}
	result := db.Raw(query, args...).Scan(&value)
	if result.Error == nil && result.RowsAffected == 0 {
		if v := reflect.ValueOf(&value).Elem(); v.Kind() == reflect.Slice && v.IsNil() {
			v.Set(reflect.MakeSlice(v.Type(), 0, 0))
		}
	}
	return value, result.Error
}

// Exec returns the number of affected rows and the original driver error.
func Exec(query string, args ...any) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	result := db.Exec(query, args...)
	return result.RowsAffected, result.Error
}

// Must implements the no-error Mapper contract without swallowing a failure.
func Must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}
