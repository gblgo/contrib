// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package swagger

import (
	"mime/multipart"
	"strings"
	"testing"

	"github.com/gblgo/gbl"
)

func TestMultipartDTO(t *testing.T) {
	type Form struct {
		File  *multipart.FileHeader
		Title string
	}
	type Attachment struct {
		Files []*multipart.FileHeader
	}
	type Nested struct {
		Title string
		Data  *Attachment
	}
	for _, handler := range []any{
		func(form Form) {},
		func(form Nested) {},
		func(form []multipart.FileHeader) {},
		func(form *multipart.FileHeader) {},
	} {
		data, err := (options{Title: "test", Version: "1"}).document([]gbl.Route{{Method: "POST", Path: "/upload", ParamNames: []string{"form"}, Handler: handler}})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "multipart/form-data") || !strings.Contains(string(data), "binary") {
			t.Errorf("missing multipart declaration for %T: %s", handler, data)
		}
	}
}
