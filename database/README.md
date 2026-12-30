# GBL data source

The `github.com/gblgo/contrib/database` module lets Boot manage a default `*sql.DB` pool, named sources and optional read replicas. For direct SQL access, import the driver you need. With [GORM](../orm/gorm/README.md), importing the appropriate dialect also registers the driver.

```go
import (
    "github.com/gblgo/contrib/database"
    "github.com/gblgo/gbl"
    _ "github.com/go-sql-driver/mysql"
)

func main() { gbl.Run() }

// Call this inside a request handler or a service function.
func count(c *gbl.Context) (int64, error) {
    pool, err := database.DB()
    if err != nil {
        return 0, err
    }
    var n int64
    err = pool.QueryRowContext(c.Context(), "SELECT COUNT(*) FROM users").Scan(&n)
    return n, err
}
```

## Configuration

```yaml
gbl:
  datasource:
    enabled: true
    driver: mysql
    dsn: "${MYSQL_DSN}"
    max-open-conns: 30
    max-idle-conns: 5
    conn-max-lifetime: 30m
    conn-max-idle-time: 5m
    timeout: 3s
```

Set `driver` to the name the driver registers with `database/sql`. Use the driver's connection string format. To read the entire DSN from an environment variable, set it to `${MYSQL_DSN}`. You can also override the configuration with `GBL_DATASOURCE_DSN`. Keep real credentials out of version control.

| Database | Driver name | Native driver import path |
| --- | --- | --- |
| MySQL | `mysql` | `github.com/go-sql-driver/mysql` |
| PostgreSQL | `pgx` | `github.com/jackc/pgx/v5/stdlib` |
| SQLite | `sqlite3` | `github.com/mattn/go-sqlite3` (requires CGO and a C compiler) |

- The pool uses standard library defaults for omitted settings. `max-open-conns: 0` allows unlimited open connections. `max-idle-conns: 0` keeps no idle connections. Setting either connection lifetime or idle time to zero disables that limit.
- SQLite `:memory:` uses one persistent connection. Expiring the connection or closing it while idle destroys the in-memory database.
- `timeout` defaults to 3 seconds and applies to `PingContext` during startup and readiness checks. Use the request context or an explicit context to limit query time. Configure connection and network I/O timeouts in the driver.
- Boot creates the pool only when the component is enabled. After the startup check passes, `database.DB()` returns the shared pool. Otherwise it returns `database.ErrUnavailable`. Inspect the pool with `pool.Stats()`. Boot closes the pool on shutdown or failed startup. Restart the service after changing connection settings.
- Use `BeginTx` for local transactions with native SQL. [GORM](../orm/gorm/README.md) binds `@Transactional` to synchronous GORM sessions and mappers. Calls made directly on the pool run outside that local transaction.
- For [Seata](https://github.com/gblgo/cloud-alibaba/blob/main/seata/README.md), keep `driver: mysql` or `driver: pgx` and set `GBL_DATASOURCE_DSN`. The adapter selects the official AT or XA driver only for the default primary. Use `seata.Branch` for SQL under the current XID. TCC and Saga use native pools and business-managed compensation.
- 启用 Seata 时，保留 `mysql` 或 `pgx` 方言。由 `gbl.cloud.seata.mode` 选择默认主库的 AT 或 XA 驱动。AT 需要每个库的 `undo_log`，PostgreSQL XA 需要预备事务。TCC 和 Saga 保留普通连接池，由业务实现补偿。
- Seata Go v2.2.0 can retain a rollback flag when an XA connection is reused. In the MySQL drill, repeated rollbacks left a branch `ACTIVE` and the next order returned 503. For `mode: xa`, GBL retires each connection on return to the shared default primary pool or standalone Seata pool. This overrides the idle count and lifetime for that pool and adds connection setup cost. The open connection limit still applies. A checked-out transaction keeps its connection. Replicas, named sources and other modes retain their pool settings.
- Seata Go v2.2.0 复用 XA 连接时可能保留上一次的回滚标记。MySQL 实测连续回滚后分支仍为 `ACTIVE`，下一笔订单返回 503。配置 `mode: xa` 时，GBL 在连接归还时关闭它，范围仅限共享数据源的默认主库或 Seata 独立连接池。此策略覆盖该池的空闲连接数和连接寿命设置，增加建连开销。最大连接数仍生效，已借出的事务连接不会被中断。读库、命名数据源和其他模式保留原池配置。

## Named sources and read replicas · 命名数据源和只读副本

Boot owns every `database/sql` pool. [health](https://github.com/alexliesenfeld/health) checks the primaries for readiness and probes replicas every 10 seconds. `database.ReadDB()` uses the [dbresolver/v2](https://pkg.go.dev/github.com/bxcodec/dbresolver/v2) round-robin policy over healthy replicas. With no healthy replica, new reads use the primary. GBL logs availability changes without DSNs and never replays a failed statement.

Boot 统一管理 `database/sql` 连接池。[health](https://github.com/alexliesenfeld/health) 在就绪检查时探测主库，每 10 秒检查副本。`database.ReadDB()` 使用 [dbresolver/v2](https://pkg.go.dev/github.com/bxcodec/dbresolver/v2) 的轮询策略选择健康副本。全部副本离线时，新读取回到主库。GBL 记录状态变化，日志省略连接串，失败的 SQL 不会自动重放。

The top-level `driver` and `dsn` define the `default` source. Without replicas or additional sources, the adapter still opens one pool. `replicas` enables round-robin reads across healthy replicas. Each entry under `sources` is a separate database with its own required `dsn` and optional `driver` and `replicas`.

顶层 `driver` 和 `dsn` 定义默认数据源 `default`。只配置这两项时仍然使用单个连接池。添加 `replicas` 即可让普通读取轮询健康副本。`sources` 下的每个名称表示一个独立数据库，必须指定自己的 `dsn`，可指定 `driver` 和 `replicas`。

```yaml
gbl:
  datasource:
    enabled: true
    driver: mysql
    dsn: "${MYSQL_PRIMARY_DSN}"
    replicas:
      - "${MYSQL_REPLICA_1_DSN}"
      - "${MYSQL_REPLICA_2_DSN}"
    max-open-conns: 8
    max-idle-conns: 2
    sources:
      reporting:
        dsn: "${REPORTING_DSN}"
  orm:
    gorm:
      enabled: true
```

Set up replication on the servers and use read-only credentials for replica DSNs. `${...}` resolves an entire environment value. Named sources inherit the default driver unless overridden. Connection limits apply per pool. Every primary must pass startup and readiness checks. Replicas are also checked at startup.

提前在数据库服务器上配置复制，并给副本连接使用只读账号。`${...}` 引用完整的环境变量值。每个数据源单独维护读写池，未指定驱动时继承默认驱动。连接限制按池计算。所有主库必须通过启动和就绪检查。副本在启动时也会接受检查。

`database.DB()` returns the selected primary. `database.ReadDB()` chooses a read pool. Get a handle per operation and leave closing to Boot. `database.WithSource("reporting", fn)` selects a source only in the synchronous callback and restores the previous source on return. `database.WithPrimary(fn)` pins reads to the primary. For native transactions, execute every statement through the `*sql.Tx` returned by `BeginTx`. Direct pool calls cannot join an existing GORM transaction.

`database.DB()` 返回当前数据源的主库，`database.ReadDB()` 按策略选择读连接。每次操作重新获取连接池，交给 Boot 关闭。`database.WithSource("reporting", fn)` 仅在回调的同步调用链内切换数据源，退出时恢复。`database.WithPrimary(fn)` 强制读主。原生 SQL 事务使用 `BeginTx` 返回的 `*sql.Tx` 执行全部语句，直接调用连接池无法加入已有 GORM 事务。

## PostgreSQL · Multiple sources and standby reads / 多数据源与主从读写分离

Use `pgx` with `github.com/jackc/pgx/v5/stdlib` for native SQL. The [PostgreSQL example](https://github.com/gblgo/examples/tree/main/microservices/database/postgres) also imports the GORM PostgreSQL dialect. Its `postgres-multi` profile uses only `PG_PRIMARY_DSN` and `PG_REPORTING_DSN`. For `postgres-cluster` add both standby DSNs under the default source. Omit the `orm` block for native SQL alone.

原生 SQL 使用 `pgx`，匿名导入 `github.com/jackc/pgx/v5/stdlib`。[PostgreSQL 示例](https://github.com/gblgo/examples/tree/main/microservices/database/postgres)同时使用 GORM 方言。`postgres-multi` 只需业务主库和报表库两个连接串，删除下方 `replicas` 段即可。`postgres-cluster` 在默认数据源下增加两个备库。只用原生 SQL 时可省略 `orm` 段。

```yaml
gbl:
  datasource:
    enabled: true
    driver: pgx
    dsn: "${PG_PRIMARY_DSN}"
    replicas:
      - "${PG_REPLICA_1_DSN}"
      - "${PG_REPLICA_2_DSN}"
    sources:
      reporting:
        dsn: "${PG_REPORTING_DSN}"
  orm:
    gorm:
      enabled: true
```

Set up [physical streaming replication](https://www.postgresql.org/docs/17/warm-standby.html#STREAMING-REPLICATION) first. Use `target_session_attrs=primary` for the primary and the independent reporting instance, and `target_session_attrs=standby` with read-only logins for both standbys. `reporting` inherits the driver, with its own pool and no replicas. Keep credentials in a private `PGPASSFILE` or a secret store.

提前建立[物理流复制](https://www.postgresql.org/docs/17/warm-standby.html#STREAMING-REPLICATION)。业务主库和独立报表实例的连接串使用 `target_session_attrs=primary`，两个备库使用 `target_session_attrs=standby` 和只读账号。`reporting` 继承驱动，拥有自己的连接池，不继承业务库的副本。通过私有 `PGPASSFILE` 或密钥服务提供凭据。

In the tagged demo, repeat `GET /postgres/route/sql` to inspect the actual server selected by `ReadDB()`. Compare `/sql/count` with `/reporting/count`. On PostgreSQL 17.7, reads alternated across two live standbys, fell back to the primary after both were marked down and resumed rotation on recovery. A reachable standby can still lag. Use `WithPrimary` for immediate read-after-write.

在带 `postgres_demo` 标签的示例中连续访问 `GET /postgres/route/sql`，查看 `ReadDB()` 实际选中的节点，再对比 `/sql/count` 和 `/reporting/count`。PostgreSQL 17.7 实测普通读轮询两台备库，两台都被标记离线后回主，恢复后重新轮询。能够连接的备库仍可能有回放延迟，要求写后立即可见时用 `WithPrimary`。
