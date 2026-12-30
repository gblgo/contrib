// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package swagger

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gblgo/gbl"
)

// Keep the inferred success type unless a documented success status forbids
// a body. Error descriptions never borrow the successful response schema.
func describeOperation(doc *gbl.RouteDoc, success object) object {
	responses := object{}
	op := object{"responses": responses}
	hasSuccess := false
	if doc != nil {
		if doc.Summary != "" {
			op["summary"] = doc.Summary
		}
		if doc.Description != "" {
			op["description"] = doc.Description
		}
		if len(doc.Tags) != 0 {
			op["tags"] = doc.Tags
		}
		for status, desc := range doc.Responses {
			response := object{"description": desc}
			if status >= 200 && status < 300 {
				hasSuccess = true
				if content, ok := success["content"]; ok && status != 204 && status != 205 {
					response["content"] = content
				}
			}
			responses[strconv.Itoa(status)] = response
		}
	}
	if !hasSuccess {
		responses["200"] = success
	}
	return op
}

type fieldDocs struct {
	description string
	example     string
	hasExample  bool
}

type inputField struct {
	typ  reflect.Type
	docs fieldDocs
}

func tagsOf(f reflect.StructField) fieldDocs {
	example, ok := f.Tag.Lookup("example")
	return fieldDocs{f.Tag.Get("doc"), example, ok}
}

// Each operation consumes its own annotations. A misspelled parameter must
// fail documentation generation instead of silently disappearing from the UI.
type paramDocs map[string]fieldDocs

func newParamDocs(doc *gbl.RouteDoc) paramDocs {
	if doc == nil {
		return nil
	}
	out := make(paramDocs, len(doc.Params))
	for name, description := range doc.Params {
		example, ok := doc.Examples[name]
		out[name] = fieldDocs{description, example, ok}
	}
	return out
}

func (d paramDocs) take(name string, defaults fieldDocs) fieldDocs {
	if v, ok := d[name]; ok {
		delete(d, name)
		defaults.description = v.description
		if v.hasExample {
			defaults.example, defaults.hasExample = v.example, true
		}
	}
	return defaults
}

// OpenAPI parameters carry their own descriptions and examples. Body fields
// use the corresponding keywords on their schema instead.
func (s *schemas) parameter(d paramDocs, name, location string, field inputField) object {
	if field.typ == nil {
		field.typ = reflect.TypeFor[string]()
	}
	p := object{"name": name, "in": location, "schema": s.schema(field.typ, true)}
	if location == "path" {
		p["required"] = true
	}
	return s.annotate(p, field.typ, name, d.take(name, field.docs))
}

// Inline only the top level when one operation overrides a shared input
// model. Keep references for nested or recursive fields and other routes.
func (s *schemas) bodyFields(d paramDocs, schema object, t reflect.Type, pathNames []string) object {
	ref, ok := schema["$ref"].(string)
	if !ok || len(d) == 0 || t.Kind() != reflect.Struct {
		return schema
	}
	var fields object
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		name, visible := fieldName(f, true)
		if _, ok := d[name]; !visible || !ok || slices.Contains(pathNames, name) {
			continue
		}
		if fields == nil {
			model := s.definitions[strings.TrimPrefix(ref, "#/components/schemas/")]
			if model == nil || model.Value == nil {
				return schema
			}
			fields = object{}
			for key, property := range model.Value.Properties {
				fields[key] = property
			}
		}
		fields[name] = s.annotate(s.schema(f.Type, true), f.Type, name, d.take(name, tagsOf(f)))
	}
	if fields == nil {
		return schema
	}
	return object{"type": "object", "properties": fields}
}

func (s *schemas) annotate(target object, t reflect.Type, name string, doc fieldDocs) object {
	if doc.description == "" && !doc.hasExample {
		return target
	}
	// OpenAPI 3.0 ignores siblings of $ref. Use a schema wrapper instead.
	if _, ok := target["$ref"]; ok {
		target = object{"allOf": []object{target}}
	}
	if doc.description != "" {
		target["description"] = doc.description
	}
	if doc.hasExample && s.err == nil {
		value, err := exampleValue(indirect(t), doc.example)
		if err != nil {
			s.err = fmt.Errorf("invalid example for %q (%s): %w", name, t, err)
		} else {
			target["example"] = value
		}
	}
	return target
}

// Preserve string identifiers and integer precision. Never instantiate user
// types or invoke custom JSON unmarshallers while building documentation.
func exampleValue(t reflect.Type, raw string) (any, error) {
	if t == reflect.TypeFor[time.Time]() || isFile(t) {
		return raw, nil
	}
	switch t.Kind() {
	case reflect.String:
		return raw, nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.ParseInt(raw, 10, t.Bits())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return strconv.ParseUint(raw, 10, t.Bits())
	case reflect.Float32, reflect.Float64:
		if !json.Valid([]byte(raw)) {
			return nil, fmt.Errorf("expected a JSON number")
		}
		return strconv.ParseFloat(raw, t.Bits())
	case reflect.Bool:
		if raw != "true" && raw != "false" {
			return nil, fmt.Errorf("expected true or false")
		}
		return raw == "true", nil
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Uint8 && t != reflect.TypeFor[json.RawMessage]() {
			return raw, nil
		}
	}
	data := strings.TrimSpace(raw)
	if !json.Valid([]byte(data)) {
		return nil, fmt.Errorf("expected valid JSON")
	}
	if t != reflect.TypeFor[json.RawMessage]() {
		switch t.Kind() {
		case reflect.Array, reflect.Slice:
			if data[0] != '[' {
				return nil, fmt.Errorf("expected a JSON array")
			}
		case reflect.Map, reflect.Struct:
			if data[0] != '{' {
				return nil, fmt.Errorf("expected a JSON object")
			}
		}
	}
	return json.RawMessage(data), nil
}
