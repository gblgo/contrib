// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

// OpenAPI generation runs at startup and never invokes an application handler.
package swagger

import (
	"encoding/json"
	"fmt"
	"maps"
	"mime/multipart"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gblgo/gbl"
)

type object = map[string]any

type schemas struct {
	definitions object
	names       map[modelKey]string
	err         error
}

// Request field names use GBL's lower-first convention. Response fields use
// Go's JSON names, so the same type can require separate component schemas.
type modelKey struct {
	typ   reflect.Type
	input bool
}

func (o options) document(routes []gbl.Route) ([]byte, error) {
	s := schemas{definitions: object{}, names: make(map[modelKey]string)}
	components := object{"schemas": s.definitions}
	if o.jwt {
		components["securitySchemes"] = object{"bearerAuth": object{"type": "http", "scheme": "bearer", "bearerFormat": "JWT"}}
	}
	paths := map[string]object{}
	for _, r := range routes {
		if r.Doc != nil && r.Doc.Hidden {
			continue
		}
		t := reflect.TypeOf(r.Handler)
		if t == nil || t.Kind() != reflect.Func {
			return nil, fmt.Errorf("swagger: invalid handler for %s %s", r.Method, r.Path)
		}
		template, params := parsePath(r.Path)
		op := s.operation(r, t, params)
		if s.err != nil {
			return nil, fmt.Errorf("swagger: %s %s: %w", r.Method, r.Path, s.err)
		}
		if o.jwt && !slices.Contains(o.exclude, r.Path) {
			op["security"] = []object{{"bearerAuth": []string{}}}
		}
		if paths[template] == nil {
			paths[template] = object{}
		}
		paths[template][strings.ToLower(r.Method)] = op
	}
	return json.Marshal(object{"openapi": "3.0.3", "info": object{"title": o.Title, "version": o.Version}, "paths": paths, "components": components})
}

// routeSegments ignores empty segments just like the GBL router.
func routeSegments(path string) []string {
	return strings.FieldsFunc(strings.TrimSpace(path), func(r rune) bool { return r == '/' })
}

// parsePath converts both GBL path parameter spellings to OpenAPI templates.
func parsePath(path string) (string, []string) {
	parts := routeSegments(path)
	var names []string
	for i, p := range parts {
		if strings.HasPrefix(p, ":") {
			parts[i] = "{" + p[1:] + "}"
		}
		if strings.HasPrefix(parts[i], "{") && strings.HasSuffix(parts[i], "}") {
			names = append(names, strings.Trim(parts[i], "{}"))
		}
	}
	return "/" + strings.Join(parts, "/"), names
}

type parameter struct {
	name string
	typ  reflect.Type
}

func (s *schemas) operation(r gbl.Route, t reflect.Type, pathNames []string) object {
	var inputs []parameter
	var count int
	var files, sse bool
	for i := 0; i < t.NumIn(); i++ {
		typ := t.In(i)
		if typ == reflect.TypeFor[gbl.SSEWriter]() {
			sse = true
			continue
		}
		if typ == reflect.TypeFor[*gbl.Context]() || typ.Implements(reflect.TypeFor[http.ResponseWriter]()) {
			continue
		}
		var name string
		if i < len(r.ParamNames) {
			name = r.ParamNames[i]
		}
		if isFile(typ) {
			files = true
		} else {
			count++
		}
		inputs = append(inputs, parameter{name, typ})
	}

	response := object{"description": "Successful response"}
	if sse {
		response["content"] = content("text/event-stream", object{"type": "string"})
	}
	if t.NumOut() > 0 && r.Method != "HEAD" {
		out := t.Out(0)
		v := indirect(out)
		if !out.Implements(reflect.TypeFor[error]()) && (v.Kind() == reflect.Map || v.Kind() == reflect.Struct || v.Kind() == reflect.Array || v.Kind() == reflect.Slice && v.Elem().Kind() != reflect.Uint8) {
			response["content"] = content("application/json", s.schema(out, false))
		} else {
			response["content"] = content("text/plain", object{"type": "string"})
		}
	}
	op := describeOperation(r.Doc, response)
	docs := newParamDocs(r.Doc)
	body := r.Method == "POST" || r.Method == "PUT" || r.Method == "PATCH"
	fields := map[string]inputField{}
	props := object{}
	var single object
	for _, p := range inputs {
		v := indirect(p.typ)
		if v.Kind() == reflect.Struct && !isFile(v) && v != reflect.TypeFor[time.Time]() {
			flatten(v, fields, map[reflect.Type]bool{})
		} else {
			fields[p.name] = inputField{typ: p.typ}
			if slices.Contains(pathNames, p.name) {
				continue
			}
		}
		if body && !files {
			single = s.schema(p.typ, true)
			if count == 1 {
				single = s.bodyFields(docs, single, v, pathNames)
			}
			single = s.annotate(single, p.typ, p.name, docs.take(p.name, fieldDocs{}))
			props[p.name] = single
		}
	}
	var params []object
	for _, name := range pathNames {
		params = append(params, s.parameter(docs, name, "path", fields[name]))
		delete(fields, name)
	}
	if !body {
		names := make([]string, 0, len(fields))
		for name := range fields {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			params = append(params, s.parameter(docs, name, "query", fields[name]))
		}
	} else if len(props) > 0 || files {
		media := "application/json"
		schema := object{"type": "object", "properties": props}
		if files {
			media = "multipart/form-data"
			props = object{}
			for name, field := range fields {
				props[name] = s.annotate(s.schema(field.typ, true), field.typ, name, docs.take(name, field.docs))
			}
			schema["properties"] = props
		} else if count == 1 {
			schema = single
		}
		op["requestBody"] = object{"content": content(media, schema)}
	}
	if len(params) > 0 {
		op["parameters"] = params
	}
	if len(docs) > 0 && s.err == nil {
		s.err = fmt.Errorf("unknown @Param %q", slices.Sorted(maps.Keys(docs))[0])
	}
	return op
}

func content(media string, schema object) object { return object{media: object{"schema": schema}} }

// flatten follows GBL's nested struct lookup for query and form keys.
func flatten(t reflect.Type, fields map[string]inputField, seen map[reflect.Type]bool) {
	if seen[t] {
		return
	}
	seen[t] = true
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		name, ok := fieldName(f, true)
		if !ok {
			continue
		}
		v := indirect(f.Type)
		if v.Kind() == reflect.Struct && v != reflect.TypeFor[time.Time]() && !isFile(v) {
			flatten(v, fields, seen)
		} else {
			fields[name] = inputField{f.Type, tagsOf(f)}
		}
	}
}

func fieldName(f reflect.StructField, input bool) (string, bool) {
	name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
	if name == "-" || !f.IsExported() {
		return "", false
	}
	if name != "" {
		return name, true
	}
	if !input {
		return f.Name, true
	}
	first, n := utf8.DecodeRuneInString(f.Name)
	return string(unicode.ToLower(first)) + f.Name[n:], true
}

func indirect(t reflect.Type) reflect.Type {
	// A named pointer cycle is legal Go and must not block route validation.
	for depth := 0; t.Kind() == reflect.Pointer && depth < 64; depth++ {
		t = t.Elem()
	}
	return t
}

func isFile(t reflect.Type) bool {
	if t.Kind() == reflect.Slice {
		t = t.Elem()
	}
	return indirect(t) == reflect.TypeFor[multipart.FileHeader]()
}

// schema records named models before expanding fields, so recursive DTOs
// resolve through references. A bounded fallback also handles recursive maps.
func (s *schemas) schema(t reflect.Type, input bool) object {
	return s.describe(t, input, 0)
}

func (s *schemas) describe(t reflect.Type, input bool, depth int) object {
	if depth > 32 {
		return object{}
	}
	t = indirect(t)
	switch t {
	case reflect.TypeFor[time.Time]():
		return object{"type": "string", "format": "date-time"}
	case reflect.TypeFor[multipart.FileHeader]():
		return object{"type": "string", "format": "binary"}
	case reflect.TypeFor[json.RawMessage]():
		return object{}
	}
	switch t.Kind() {
	case reflect.Bool:
		return object{"type": "boolean"}
	case reflect.String:
		return object{"type": "string"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return object{"type": "integer"}
	case reflect.Float32, reflect.Float64:
		return object{"type": "number"}
	case reflect.Array, reflect.Slice:
		if t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Uint8 {
			return object{"type": "string", "format": "byte"}
		}
		return object{"type": "array", "items": s.describe(t.Elem(), input, depth+1)}
	case reflect.Map:
		return object{"type": "object", "additionalProperties": s.describe(t.Elem(), input, depth+1)}
	case reflect.Struct:
		key := modelKey{t, input}
		if name := s.names[key]; name != "" {
			return object{"$ref": "#/components/schemas/" + name}
		}
		name := strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
				return r
			}
			return '_'
		}, t.Name())
		if name == "" {
			name = "Model"
		}
		if input {
			name += "Input"
		}
		base := name
		for i := 2; s.definitions[name] != nil; i++ {
			name = fmt.Sprintf("%s%d", base, i)
		}
		s.names[key] = name
		props := object{}
		s.definitions[name] = object{"type": "object", "properties": props}
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			field, ok := fieldName(f, input)
			if !ok {
				continue
			}
			props[field] = s.annotate(s.describe(f.Type, input, depth+1), f.Type, field, tagsOf(f))
		}
		return object{"$ref": "#/components/schemas/" + name}
	default:
		return object{}
	}
}
