# Swagger UI and OpenAPI

The adapter generates an OpenAPI 3.0.3 document at startup from the GBL
CLI's registered routes. The executable includes the Swagger UI scripts
and styles. No external asset host or online validator is required.

```go
package main

import (
    _ "github.com/gblgo/contrib/swagger"
    "github.com/gblgo/gbl"
)

type User struct {
    ID int `json:"id"`
}

// @Get("/users/:id")
func user(id int) User { return User{ID: id} }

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

Route metadata provides HTTP methods, path and query parameters, request
bodies and response types. The generator converts `:id` to `{id}`, follows
JSON field names, describes recursive models with references and adds Bearer
authentication for JWT-protected operations. Custom validation, dynamic
response codes and manually written response bodies cannot be inferred
from a Go signature.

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
