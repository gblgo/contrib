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
- For [Seata](https://github.com/gblgo/cloud-alibaba/blob/main/seata/README.md), keep `driver: mysql` or `driver: pgx` and set `GBL_DATASOURCE_DSN`. Set `gbl.cloud.seata.mode` to select the AT or XA driver for the default primary. AT requires an `undo_log` table in each participating database. PostgreSQL XA requires prepared transactions. Use `seata.Branch` for SQL under the current XID. TCC and Saga use native pools and business-managed compensation.
- Seata Go v2.2.0 can retain a rollback flag when an XA connection is reused. In the MySQL drill, repeated rollbacks left a branch `ACTIVE` and the next order returned 503. For `mode: xa`, GBL retires each connection on return to the shared default primary pool or standalone Seata pool. This overrides the idle count and lifetime for that pool and adds connection setup cost. The open connection limit still applies. A checked-out transaction keeps its connection. Replicas, named sources and other modes retain their pool settings.

## Named sources and read replicas

Boot owns every `database/sql` pool. [health](https://github.com/alexliesenfeld/health) checks the primaries for readiness and probes replicas every 10 seconds. `database.ReadDB()` uses the [dbresolver/v2](https://pkg.go.dev/github.com/bxcodec/dbresolver/v2) round-robin policy over healthy replicas. With no healthy replica, new reads use the primary. GBL logs availability changes without DSNs and never replays a failed statement.

The top-level `driver` and `dsn` define the `default` source. Without replicas or additional sources, the adapter still opens one pool. `replicas` enables round-robin reads across healthy replicas. Each entry under `sources` is a separate database with its own required `dsn` and optional `driver` and `replicas`.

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

`database.DB()` returns the selected primary. `database.ReadDB()` chooses a read pool. Get a handle per operation and leave closing to Boot. `database.WithSource("reporting", fn)` selects a source only in the synchronous callback and restores the previous source on return. `database.WithPrimary(fn)` pins reads to the primary. For native transactions, execute every statement through the `*sql.Tx` returned by `BeginTx`. Direct pool calls cannot join an existing GORM transaction.

## PostgreSQL · Multiple sources and standby reads

Use `pgx` with `github.com/jackc/pgx/v5/stdlib` for native SQL. The [PostgreSQL example](https://github.com/gblgo/examples/tree/main/microservices/database/postgres) also imports the GORM PostgreSQL dialect. Its `postgres-multi` profile uses only `PG_PRIMARY_DSN` and `PG_REPORTING_DSN`. For `postgres-cluster` add both standby DSNs under the default source. Omit the `orm` block for native SQL alone.

```yaml
gbl:
  datasource:
    enabled: true
    driver: pgx
    dsn: "${PG_PRIMARY_DSN}"
    conn-max-lifetime: 30s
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

When the demo is built with the `postgres_demo` tag, repeat `GET /postgres/route/sql` to inspect the actual server selected by `ReadDB()`. Compare `/sql/count` with `/reporting/count`. On PostgreSQL 17.7, reads alternated across two live standbys, fell back to the primary after both were marked down and resumed rotation on recovery. A reachable standby can still lag. Use `WithPrimary` for immediate read-after-write.

## Database failover checks

**MySQL 8.0.46.** The [cluster example](https://github.com/gblgo/examples/tree/main/microservices/database) used one source and two `super_read_only` replicas with GTID auto-positioning. With no other traffic, four calls to `/count` and then four to `/sql/count` each split 2+2. Pausing each applier preserved Ada on the replicas while the transaction and forced primary read returned Grace. After the next health check, one offline replica shifted all reads to the other. With both offline, new reads used the primary. After restart and GTID catch-up, the 2+2 split returned. Use the [status queries](https://github.com/gblgo/examples/blob/main/microservices/database/mysql/replication-status.sql) to check the result. The MySQL source stayed online.

**PostgreSQL 17.7.** In the [promotion exercise](https://github.com/gblgo/examples/tree/main/microservices/database/postgres), the pgx primary DSN listed both candidates with `target_session_attrs=primary`. After stopping port 15432, PostgreSQL promoted 15433 and the remaining standby followed it. The same GBL process read the new primary, committed an update and inserted a row. Both reached 15434. GBL never promotes a database or replays a failed write.

pgx checks roles at connection time. A former standby can serve reads over an existing connection after promotion. The sample sets `conn-max-lifetime: 30s` and gives the first reader a second standby candidate. Both read paths converged on 15434 after pool renewal. This limit applies to every pool in the example. Size it for your deployment. For strict reader isolation, use a role-aware database endpoint and drain old sessions.
