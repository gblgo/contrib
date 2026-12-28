// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

// Package swagger publishes an OpenAPI document and an embedded Swagger UI
// from the routes registered by the GBL CLI. Both are disabled by default.
package swagger

import (
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"regexp"
	"strings"

	"github.com/gblgo/gbl"
	"github.com/gblgo/gbl/boot"
	swaggerFiles "github.com/swaggo/files/v2"
)

type options struct {
	Title, Version, Path string
	Document             string `yaml:"document-path"`
	jwt                  bool
	exclude              []string
}

func init() { boot.Register("swagger", configure) }

// A literal path is safe to embed in HTML attributes and JavaScript strings.
var literalPath = regexp.MustCompile(`^/[A-Za-z0-9_./-]+$`)

func configure(cfg boot.Config) (boot.Component, error) {
	o := options{Version: "1.0.0", Path: "/swagger", Document: "/openapi.json"}
	if err := cfg.Bind("application.name", &o.Title); err != nil {
		return boot.Component{}, err
	}
	if o.Title == "" {
		o.Title = "GBL API"
	}
	if err := cfg.Bind("", &o); err != nil {
		return boot.Component{}, err
	}
	if strings.TrimSpace(o.Title) == "" || strings.TrimSpace(o.Version) == "" {
		return boot.Component{}, errors.New("swagger: title and version are required")
	}
	if o.Path == o.Document || o.Document == o.Path+"/swagger-ui.css" || o.Document == o.Path+"/swagger-ui-bundle.js" {
		return boot.Component{}, errors.New("swagger: document-path conflicts with a UI route")
	}
	for _, p := range []string{o.Path, o.Document} {
		if !literalPath.MatchString(p) || path.Clean(p) != p {
			return boot.Component{}, errors.New("swagger: use distinct absolute literal paths without trailing slashes")
		}
	}
	if err := cfg.Bind("security.jwt.enabled", &o.jwt); err != nil {
		return boot.Component{}, err
	}
	if o.jwt {
		if err := cfg.Bind("security.jwt.exclude", &o.exclude); err != nil {
			return boot.Component{}, err
		}
	}
	return boot.Component{Routes: o.routes}, nil
}

const page = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Swagger UI</title>
<link rel="stylesheet" href="%[1]s/swagger-ui.css">
</head>
<body>
<div id="swagger-ui"></div>
<script src="%[1]s/swagger-ui-bundle.js"></script>
<script>SwaggerUIBundle({url:"%[2]s",dom_id:"#swagger-ui",validatorUrl:null,queryConfigEnabled:false});</script>
</body>
</html>`

// matchesPrefix checks whether a route can enter a literal path prefix.
// Both GBL parameter spellings match exactly one segment.
func matchesPrefix(pattern, prefix []string) bool {
	if len(pattern) < len(prefix) {
		return false
	}
	for i, literal := range prefix {
		part := pattern[i]
		if part != literal && !strings.HasPrefix(part, ":") &&
			!(strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}")) {
			return false
		}
	}
	return true
}

// Reserve the entire UI subtree but only the exact document path. Check all
// methods before document generation so @Hidden cannot bypass the reservation.
func (o options) checkRoutes(routes []gbl.Route) error {
	ui, document := routeSegments(o.Path), routeSegments(o.Document)
	for _, r := range routes {
		pattern := routeSegments(r.Path)
		var setting string
		switch {
		case matchesPrefix(pattern, ui):
			setting = "gbl.swagger.path=" + o.Path
		case len(pattern) == len(document) && matchesPrefix(pattern, document):
			setting = "gbl.swagger.document-path=" + o.Document
		default:
			continue
		}
		return fmt.Errorf("gbl: route [%s %s] conflicts with a reserved Swagger endpoint (%s)", r.Method, r.Path, setting)
	}
	return nil
}

// routes builds the document once and serves only the assets used by the UI.
func (o options) routes(routes []gbl.Route) ([]gbl.Route, error) {
	if err := o.checkRoutes(routes); err != nil {
		return nil, err
	}
	doc, err := o.document(routes)
	if err != nil {
		return nil, err
	}
	css, err := fs.ReadFile(swaggerFiles.FS, "swagger-ui.css")
	if err != nil {
		return nil, err
	}
	js, err := fs.ReadFile(swaggerFiles.FS, "swagger-ui-bundle.js")
	if err != nil {
		return nil, err
	}
	html := []byte(fmt.Sprintf(page, o.Path, o.Document))
	gbl.Info("Swagger UI configured", "path", o.Path, "document", o.Document, "routes", len(routes))
	return []gbl.Route{
		resource(o.Path, "text/html; charset=utf-8", html),
		resource(o.Path+"/swagger-ui.css", "text/css; charset=utf-8", css),
		resource(o.Path+"/swagger-ui-bundle.js", "text/javascript; charset=utf-8", js),
		resource(o.Document, "application/json; charset=utf-8", doc),
	}, nil
}

func resource(path, media string, data []byte) gbl.Route {
	return gbl.Route{Method: http.MethodGet, Path: path, ParamNames: []string{"w"}, Handler: func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", media)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private, no-cache")
		if _, err := w.Write(data); err != nil {
			gbl.Warn("Swagger response interrupted", "path", path)
		}
	}}
}
