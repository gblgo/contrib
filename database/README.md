# GBL data source

The `github.com/gblgo/contrib/database` module lets Boot manage a shared `*sql.DB` pool from the Go standard library. For direct SQL access, import the driver you need. With [GORM](../orm/gorm/README.md), importing the appropriate dialect also registers the driver.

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
- When using MySQL with [Seata](https://github.com/lutme/cloud-alibaba/blob/main/seata/README.md), keep `driver: mysql`. The module opens the shared pool with the SDK's `seata-at-mysql` driver. Set only `GBL_DATASOURCE_DSN` to avoid creating a separate Seata pool. To join a global transaction with native SQL, pass the context carrying the current XID or use `seata.Branch`.
