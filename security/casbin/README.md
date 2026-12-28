# Casbin authorization

Import `github.com/gblgo/contrib/security/casbin` and the [JWT adapter](../jwt/README.md).
Use blank imports when you only need the HTTP guards. Add the following
section alongside `gbl.security.jwt` and run with `gbl run`.

```yaml
gbl:
  security:
    casbin:
      enabled: true
      model: config/model.conf
      policy: config/policy.csv
      exclude: [/login]
```

An authenticated request is checked against the subject, the exact route
template and the uppercase HTTP method. A missing subject returns HTTP 401.
An explicit or implicit denial returns HTTP 403. A policy evaluation error
stops the request with HTTP 500. A custom Boot `Authenticate` callback can
set `c.Set("gbl.security.subject", verifiedId)` with a verified string identifier
before authorization. Ordinary application middleware runs after both guards.

## File policies

Use this RBAC model in `config/model.conf`.

```ini
[request_definition]
r = sub, obj, act

[policy_definition]
p = sub, obj, act

[role_definition]
g = _, _

[policy_effect]
e = some(where (p.eft == allow))

[matchers]
m = g(r.sub, p.sub) && r.obj == p.obj && r.act == p.act
```

Use the spelling from the route annotation in `config/policy.csv`.

```csv
p, reader, /users/:id, GET
g, alice, reader
```

This allows a token with subject `alice` to read `/users/7` through the
route `/users/:id`. A route declared as `/users/{id}` needs that spelling
in the policy. Exclusions are exact route templates for all methods. Keep
the public routes in sync with the authentication guard.

## Database policies

Set `policy: database` and enable the [shared datasource](../../database/README.md)
with its SQL driver. The adapter reads the existing `casbin_rule` table
ordered by `id`, using `ptype` and `v0` through `v5`. The example above uses
`('p', 'reader', '/users/:id', 'GET')` and `('g', 'alice', 'reader', NULL)`
in the first four policy columns. Leave unused values NULL or empty. The
application owns migrations and policy writes.

Call `casbin.Reload()` after updating a model, file or database. Load errors
leave the previous enforcer in service. Call `casbin.Enforce(subject, object,
action)` for additional business checks and handle its error before trusting
the result. SDK diagnostics use GBL and omit identities and raw rules.
