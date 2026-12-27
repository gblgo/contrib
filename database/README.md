# GBL 数据源

`github.com/gblgo/contrib/database` 由 Boot 管理一个标准库 `*sql.DB`。只使用 SQL 时按需导入一个原生驱动。使用 [GORM](../orm/gorm/README.md) 时，导入对应方言就会带上驱动。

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

## 配置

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

`driver` 使用驱动向 `database/sql` 注册的名称。连接字符串遵循驱动自己的格式。可将整个 DSN 写成 `${MYSQL_DSN}` 引用环境变量，也可以直接设置 `GBL_DATASOURCE_DSN` 覆盖配置。避免把真实密码写入仓库。

| 数据库 | driver | 原生驱动导入路径 |
| --- | --- | --- |
| MySQL | `mysql` | `github.com/go-sql-driver/mysql` |
| PostgreSQL | `pgx` | `github.com/jackc/pgx/v5/stdlib` |
| SQLite | `sqlite3` | `github.com/mattn/go-sqlite3`，需 CGO 和 C 编译器 |

- 不配置连接池参数时采用标准库默认值。`max-open-conns: 0` 表示不限制连接总数，`max-idle-conns: 0` 表示不保留空闲连接。两项连接时长设为 0 时不按对应时长回收。
- SQLite `:memory:` 自动限制为一条连接。不要设置连接过期或关闭空闲连接，否则会丢失内存库。
- `timeout` 默认 3 秒，用于启动和就绪检查的 `PingContext`。查询超时通过请求上下文或显式传入的 context 控制。连接建立和网络读写超时还需按驱动设置。
- 未启用时不会创建连接池。启动检查通过后 `database.DB()` 返回共享池，其他时间返回 `database.ErrUnavailable`。可用 `pool.Stats()` 读取池状态。由 Boot 在停机或启动失败时关闭连接池。修改连接参数后需重启。
- `BeginTx` 管理原生 SQL 本地事务。[GORM](../orm/gorm/README.md) 的 `@Transactional` 只绑定同步的 GORM 会话和 Mapper。直接操作池不会加入该本地事务。
- MySQL 数据源和 [Seata](https://github.com/lutme/cloud-alibaba/blob/main/seata/README.md) 同时启用时，保留 `driver: mysql`，本模块使用 SDK 的 `seata-at-mysql` 驱动打开共享池。只设置 `GBL_DATASOURCE_DSN`，避免重复配置 Seata 专用池。原生 SQL 加入全局事务必须携带当前 XID 上下文，或使用 `seata.Branch`。
