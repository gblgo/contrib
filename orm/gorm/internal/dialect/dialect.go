// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

// Package dialect keeps optional dialect imports out of the common adapter.
package dialect

import (
	"database/sql"

	"gorm.io/gorm"
)

// Drivers maps database/sql driver names to GORM dialectors. Written by
// the per-driver init functions only, before Boot configures the application.
var Drivers = map[string]func(*sql.DB) gorm.Dialector{}

// Logging installs driver loggers during configuration, before the shared pool opens.
var Logging = map[string]func() error{}
