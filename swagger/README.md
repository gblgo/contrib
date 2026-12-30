# Swagger UI and OpenAPI

Import `github.com/gblgo/contrib/swagger` and use matching GBL and CLI
sources. The adapter generates OpenAPI 3.0.3 at startup. The executable
contains the Swagger UI scripts and styles. The adapter needs no external
asset host or online validator.

```go
package main

import (
    _ "github.com/gblgo/contrib/swagger"
    "github.com/gblgo/gbl"
)

type User struct {
    Id int64 `doc:"User number" example:"1001"`
    Active bool `doc:"Enabled account" example:"true"`
}

// @Operation("Find user")
// @Description("Look up a single account.")
// @Tag("Users")
// @Param("id", "User number", "1001")
// @Response(200, "Found")
// @Get("/users/:id")
func user(id int64) User { return User{Id: id, Active: true} }

// @Post("/users/preview")
func preview(input User) User { return input }

// @Hidden
// @Get("/health")
func health() string { return "ok" }

func main() { gbl.Run() }
```

```yaml
gbl:
  swagger:
    enabled: true
    title: Shop API
    version: "1.0.0"
    path: /swagger
    document-path: /openapi.json
```

Start with `gbl run` and open [Swagger UI](http://localhost:9801/swagger)
or the [JSON document](http://localhost:9801/openapi.json) on the default
port. Only `enabled: true` is required. The title defaults to the application
name or `GBL API`. Both paths must be literal, distinct and free of conflicts
with application routes.

## Reserved routes

When `gbl.swagger.enabled` is true, the adapter checks application routes
before generating OpenAPI or opening the listener. The reservation applies
to **every HTTP method**, including handlers marked `@Hidden`.

| Setting | Reserved by default | Allowed examples |
| --- | --- | --- |
| `gbl.swagger.path` | `/swagger` and all descendants | `/swagger-v2` |
| `gbl.swagger.document-path` | `/openapi.json` only | `/openapi.json/history` |

A parameter matches one segment. For example, `POST /swagger/{id}` and
`GET /:id` can reach reserved paths and prevent startup. The error names
the method, route and conflicting setting. Move the business route or
change the relevant setting. Disabling Swagger releases both reservations.

## Schema generation

[kin-openapi](https://github.com/getkin/kin-openapi) generates schemas from Go types, resolves local references and validates the OpenAPI 3.0.3 document before Boot serves Swagger UI. GBL maps route annotations, binding names, `doc` and `example` tags. A field without a JSON tag can appear as `id` in `UserInput` and `Id` in `User`. An operation's `@Param` override stays local to that operation. A malformed document aborts startup. On success the log reports path and schema counts.

Open `/openapi.json` in the [Swagger example](https://github.com/gblgo/examples/tree/main/microservices/swagger). The response for `GET /users` references `UserPage`, whose `Items.items` points to `#/components/schemas/User`. Compare it with `POST /users/preview`, which uses the same response model.

## Optional documentation

Basic routes need no extra annotations. The CLI extracts parameter names,
paths and verbs. Use `@Operation` for a short summary, `@Description` for
details and one `@Tag` per group. `@Hidden` omits the route from the
document only. It does not restrict HTTP access.

Use `@Param("name", "description")` on an actual path, query, form or body
input. The optional third argument supplies a quoted example. A single
struct body also supports overrides by top-level input key. The override
applies to this operation only. Omitting the example keeps the field
example. Unknown parameter names fail startup when Swagger is enabled.

Struct fields support `doc` and `example` independently of `json`. Without
a JSON tag the request uses `id` for `Id`, and Go responses keep `Id`.
Explicit JSON names take precedence. The generator skips `json:"-"`.
Examples use the field type, preserving string identifiers, numbers and
booleans. Supply JSON for arrays or objects. Invalid scalar examples fail
generation with the route and field name.

Repeat `@Response` for distinct status codes. A documented 2xx replaces
the default 200. The inferred response body applies to successful statuses
except 204 and 205. Errors get the supplied description. These annotations
do not set runtime status codes or validate input. Rebuild after changes.
See the [runnable example](https://github.com/gblgo/examples/tree/main/microservices/swagger).

The documentation routes use the application's guards. A browser needs
access to the page and assets before it can show the Authorize button.
For public documentation on a **development** server, put these exact
paths in the `exclude` list of each enabled JWT and Casbin guard.

```yaml
exclude:
  - /swagger
  - /swagger/swagger-ui.css
  - /swagger/swagger-ui-bundle.js
  - /openapi.json
```

Adjust these paths if you change the defaults. Keep documentation disabled
in environments where the route inventory should stay private.
