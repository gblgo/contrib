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

## Database policies · 数据库策略

Use the [Casbin GORM adapter](https://github.com/casbin/gorm-adapter) with `gbl.security.casbin.policy: database`. It reuses the default primary pool even when a request selects another source. The adapter creates its own GORM session and leaves automatic migration off. You only need `gbl.datasource`. Enabling the business GORM component is optional. Supported dialects are MySQL, PostgreSQL, SQLite and SQL Server. Grant the application read access to an existing `casbin_rule` table. Casbin handles ordering and role links.

配置 `gbl.security.casbin.policy: database` 后使用 [Casbin 官方 GORM 适配器](https://github.com/casbin/gorm-adapter)。适配器复用默认主库连接池，单独创建 GORM 会话，关闭自动迁移。即使请求切换到其他数据源，权限仍从默认主库加载。只需启用 `gbl.datasource`，无需额外启用业务 GORM 组件。支持 MySQL、PostgreSQL、SQLite 和 SQL Server。请给应用已有 `casbin_rule` 表的读取权限，排序和角色关联由 Casbin 处理。

```yaml
gbl:
  datasource:
    enabled: true
    driver: sqlite
    dsn: "file:.local/policy.db?mode=ro"
  security:
    casbin:
      enabled: true
      model: model.conf
      policy: database
      exclude: [/login]
```

The [security example](https://github.com/gblgo/examples/tree/main/microservices/security) includes a `database` profile. Prepare the signing keys, passwords and table first. Run `gbl run . --gbl.profiles.active=database` and repeat the file policy checks.

[安全示例](https://github.com/gblgo/examples/tree/main/microservices/security) 提供 `database` 配置。准备签名密钥、登录密码和策略表后，执行 `gbl run . --gbl.profiles.active=database`，复用文件策略的验证步骤。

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

在 `casbin_rule` 表中按 `id` 保存 `ptype` 和 `v0` 至 `v5`，未使用的列可以为 NULL 或空字符串。更新文件或数据库后，调用 `casbin.Reload()`。加载失败会保留上一版策略。GBL 日志只记录操作结果，不打印用户标识和原始策略。
