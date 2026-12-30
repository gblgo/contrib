# GBL GORM

Import the adapter and the dialect your application uses. Enable `gbl.orm.gorm.enabled` alongside the [data source configuration](../../database/README.md). GORM reuses the pools owned by the data source module. Configure each DSN only once.

```go
import (
    orm "github.com/gblgo/contrib/orm/gorm"
    _ "github.com/gblgo/contrib/orm/gorm/mysql"
    "github.com/gblgo/gbl"
)

func main() { gbl.Run() }

type User struct {
    Id   int64
    Name string
}

var users orm.BaseMapper[User, int64]

// @Transactional
func addUser(u *User) error {
    return users.Insert(u)
}
```

```yaml
gbl:
  datasource:
    enabled: true
    driver: mysql
    dsn: "${MYSQL_DSN}"
  orm:
    gorm:
      enabled: true
```

| Driver name | Dialect import path |
| --- | --- |
| `mysql` | `github.com/gblgo/contrib/orm/gorm/mysql` |
| `pgx` | `github.com/gblgo/contrib/orm/gorm/postgres` |
| `sqlite3` | `github.com/gblgo/contrib/orm/gorm/sqlite` |

## BaseMapper and custom SQL

Run `gbl run .`, `gbl build .` or `gbl test .` from the package containing `func main()`. The CLI automatically discovers mappers and transaction functions in that package and its importable non-main subpackages in the same module. It initializes package variables through a Go build overlay and leaves your source files unchanged.

The standard Go toolchain skips these annotations. You can call `orm.NewMapper[User, int64]()` and `orm.Transaction(fn)` directly instead.

In `BaseMapper[T, K]`, `T` is the model value type and `K` is the type of its single-column primary key. GORM model settings determine the table name and primary key. Create the tables before using the adapter.

| Call | Result |
| --- | --- |
| `users.Insert(&u)`, `users.InsertBatch(rows)` | Returns `error`. The batch method accepts `[]User`. |
| `users.UpdateById(&u)` | Updates by primary key, including zero values. A missing row stays absent. |
| `users.DeleteById(id)` | Applies GORM's deletion rules and returns `error`. |
| `users.GetById(id)` | Returns `(*User, error)`, or `nil, nil` if no row matches. |
| `users.List()`, `users.Page(1, 20)` | Returns `([]User, error)` in ascending primary key order. Pages start at 1. |
| `users.Count()` | Returns `(int64, error)`. |

For custom SQL, replace the variable declaration above with the following code. Keep the interface and package variable in the same file. Omit the embedded `BaseMapper` if you only need custom SQL.

```go
// @Mapper
type UserMapper interface {
    orm.BaseMapper[User, int64]

    // @Select("SELECT id, name FROM users WHERE name = @name ORDER BY id")
    FindByName(name string) ([]User, error)

    // @Update("UPDATE users SET name = @name WHERE id = @id")
    UpdateName(id int64, name string)
}

var users UserMapper
```

Use GORM named parameters in SQL. A placeholder such as `@name` matches a method parameter and may appear more than once. The driver binds the value. Leave placeholders unquoted and specify table and column names directly in the SQL.

`@Select` returns one result and an optional `error`. When no rows match, a single result takes its zero value, a pointer is nil and a list is empty. `@Insert`, `@Update` and `@Delete` support no return value, `error`, `int64` or `(int64, error)`. The integer is the number of affected rows.

## Automatic routing for GORM and mappers · GORM 与 Mapper 的自动路由

The adapter installs [GORM DBResolver](https://gorm.io/docs/dbresolver.html) when a source has replicas. Its policy reuses the same Boot pools and healthy-reader selection as native SQL. Do not register a second resolver. Use `database.WithPrimary` for read-after-write consistency. For a native transaction, start from a fresh `orm.DB()` on the primary.

配置副本后，适配器自动安装 [GORM DBResolver](https://gorm.io/zh_CN/docs/dbresolver.html)。插件按操作类型分配读写，与原生 SQL 共享 Boot 连接池和健康副本选择策略。无需再注册一个 DBResolver。需要写后立即可见时用 `database.WithPrimary`。手动开启事务时从新获取的 `orm.DB()` 主库会话开始。

Import `github.com/gblgo/contrib/database` and configure the primary, `replicas` and optional `sources` under `gbl.datasource`. Import the GORM dialect for each configured driver. A mapper can operate on different sources with matching schemas.

引入 `github.com/gblgo/contrib/database`，并在 `gbl.datasource` 中配置主库、`replicas` 和可选的 `sources`。每种驱动都要导入对应的 GORM 方言。同一个 Mapper 可以在不同数据源上复用，目标库需具备匹配的表结构。

```go
var count int64
err := database.WithSource("reporting", func() error {
    var err error
    count, err = users.Count()
    return err
})
```

`Find`, `First`, `Count`, BaseMapper reads and ordinary `@Select` queries prefer healthy replicas. Mutations, `Exec`, locking reads, CTEs and multi-statement SQL stay on the primary. Only plain `SELECT` statements qualify for raw read routing. Use `Exec` or `database.WithPrimary` for side effects. To avoid replication lag after a write, read inside `database.WithPrimary`.

`Find`、`First`、`Count`、BaseMapper 查询和普通 `@Select` 默认走健康副本。写入、`Exec`、锁定查询、CTE 和复杂多语句 SQL 保持在主库。`Raw` 只对普通 `SELECT` 做读路由。带副作用的查询请使用 `Exec` 或 `database.WithPrimary`。复制可能延迟，写后立即查询请用 `database.WithPrimary`。

`@Transactional` and `orm.Transaction` stay on the selected primary. Switching sources inside a transaction returns an error. Seata global transactions and trusted inbound XID branches use the default MySQL or PostgreSQL primary. Starting a global transaction on a named source is rejected. Obtain a fresh `orm.DB()` per request. See the MySQL `cluster` profile in the [official example](https://github.com/gblgo/examples/tree/main/microservices/database).

`@Transactional` 和 `orm.Transaction` 固定使用当前主库，事务内切换到其他数据源会报错。Seata 全局事务及携带受信任 XID 的分支使用默认 MySQL 或 PostgreSQL 主库，不允许在命名库上开启全局事务。不要跨请求缓存 `orm.DB()`。使用 Seata Go v2.2.0 时，XA 模式会禁用默认主库的连接复用，避免回滚状态影响后续分支。此策略覆盖空闲连接数和连接寿命设置，增加建连开销。见[官方示例](https://github.com/gblgo/examples/tree/main/microservices/database)的 MySQL `cluster` 配置。

## PostgreSQL · Verify Mapper routing / 验证 Mapper 路由

Import `_ "github.com/gblgo/contrib/orm/gorm/postgres"` and set `driver: pgx`. Follow the [database configuration](../../database/README.md) and [PostgreSQL setup](https://github.com/gblgo/examples/tree/main/microservices/database/postgres) to initialize the two databases. Start the example in `microservices/database` with one of these commands.

匿名导入 `github.com/gblgo/contrib/orm/gorm/postgres` 并设置 `driver: pgx`。参照[连接池配置](../../database/README.md)和 [PostgreSQL 示例](https://github.com/gblgo/examples/tree/main/microservices/database/postgres)准备两个数据库，在 `microservices/database` 目录按场景选择一条启动命令。

```sh
# Business and reporting databases / 业务库和报表库
gbl run -tags=postgres_demo . --gbl.profiles.active=postgres-multi
# Add two streaming standbys / 增加两个流复制备库
gbl run -tags=postgres_demo . --gbl.profiles.active=postgres-cluster
```

| Demo request / 示例请求 | Expected result / 预期结果 |
| --- | --- |
| `GET /postgres/route/mapper` | `@Select` uses the business primary in multi mode and alternates between healthy standbys in cluster mode · 多数据源模式读业务主库，集群模式轮询健康备库 |
| `GET /postgres/route/reporting` | The same Mapper queries `gbl_reports` inside `WithSource` · 在回调内复用同一个 Mapper 查询独立报表库 |
| `GET /postgres/route/transaction` | `@Transactional` pins the Mapper to the business primary · 事务读走业务主库 |
| `GET /postgres/route/primary` | `WithPrimary` forces the business primary outside a transaction · 事务外强制读主 |

The diagnostic endpoints expose PostgreSQL metadata and require the demo tag. With WAL replay paused on both PostgreSQL 17.7 standbys, renaming Ada to Grace via `PATCH /users/42/Grace` returned Grace inside the transaction. `GET /users/42/primary` also returned Grace while `GET /users/42` returned Ada until replay caught up.

诊断接口会返回 PostgreSQL 节点信息，仅限演示构建。实测暂停两台 PostgreSQL 17.7 备库的 WAL 回放后，`PATCH /users/42/Grace` 在事务中将 Ada 改名并读回 Grace。`GET /users/42/primary` 也返回 Grace，普通的 `GET /users/42` 在回放追平前仍返回 Ada。

### Reader and primary changes / 读库与主库切换

The [MySQL and PostgreSQL examples](https://github.com/gblgo/examples/tree/main/microservices/database) use Boot pools throughout. In MySQL 8.0.46, Mapper and native SQL reads both fell back to the primary after two GTID replicas went offline, then resumed rotation. In PostgreSQL 17.7, a multi-host pgx DSN let the same process start new transactions on a promoted primary. Role checks run on connect. Set an appropriate connection lifetime and allow old reader sessions to drain.

[MySQL 和 PostgreSQL 示例](https://github.com/gblgo/examples/tree/main/microservices/database)始终复用 Boot 的连接池。MySQL 8.0.46 两台 GTID 从库都离线后，Mapper 和原生 SQL 都回主，恢复后重新轮询。PostgreSQL 17.7 实测 pgx 多地址连接串让同一进程在新主库开启事务。角色校验发生在建连时，需合理配置连接寿命，并为旧读连接留出排空时间。

## Transactions

Add `// @Transactional` to a package-level function. Mapper calls and `orm.DB()` share the same GORM transaction throughout the synchronous call chain. Nested transactions use GORM savepoints. The function can return business values. A non-nil final `error` triggers rollback. A panic rolls back the transaction before propagating the original panic value.

If a custom method declares an `error` result, the caller can handle it and continue, return it or call `panic(err)`. Without an `error` result, SQL failures trigger a panic automatically. On a normal return, the framework attempts to commit. The commit may still fail if the database has aborted the transaction. For example, after a PostgreSQL statement error, roll back to a savepoint before continuing. Updating zero rows is a valid SQL result. Check the affected row count if your application requires a match.

Asynchronous tasks do not inherit the transaction. The native pool returned by `database.DB()` also runs outside it. Use `orm.DB()` for native GORM operations within the same transaction. Sessions inherit the current request's cancellation and deadline. Never cache a session across requests. With Seata Go v2.2.0, XA disables connection reuse on the default primary to isolate rollbacks. This overrides idle count and lifetime settings and adds connection setup cost. For PostgreSQL AT, prefer parameterized Mapper SQL with unquoted lowercase names. The SDK may reject GORM-generated quoted identifiers. For writes across services, see [Seata global transactions](https://github.com/lutme/cloud-alibaba/blob/main/seata/README.md).

If you have the local test files, run `go test -count=1 -v ./...` to test pool sharing, transactions, cancellation, readiness and shutdown. Integration tests require CGO and use SQLite by default. Set `GBL_TEST_MYSQL_DSN` or `GBL_TEST_POSTGRES_DSN` to test another database. Use a dedicated test database with permission to create temporary tables.

The [database example](https://github.com/lutme/examples/blob/main/microservices/database/README.md) includes CLI acceptance tests for mappers and transactions.

PostgreSQL AT 建议使用不带双引号的简单小写标识符和参数化 Mapper SQL。SDK 可能拒绝 GORM 自动生成的带引号标识符。XA 无需 AT 回滚日志表。参见[四种模式示例](https://github.com/gblgo/examples/tree/main/microservices/seata)。
