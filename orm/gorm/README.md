# GBL GORM

导入适配器和应用实际使用的方言，在 [数据源配置](../../database/README.md) 的基础上启用 `gbl.orm.gorm.enabled`。GORM 复用数据源的 `*sql.DB`，无需再次填写 DSN 或配置连接池。

```go
import (
    orm "github.com/gblgo/contrib/orm/gorm"
    _ "github.com/gblgo/contrib/orm/gorm/mysql"
    "github.com/gblgo/gbl"
)

func main() { gbl.Run() }

type User struct {
    ID   int64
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

| driver | 方言导入路径 |
| --- | --- |
| `mysql` | `github.com/gblgo/contrib/orm/gorm/mysql` |
| `pgx` | `github.com/gblgo/contrib/orm/gorm/postgres` |
| `sqlite3` | `github.com/gblgo/contrib/orm/gorm/sqlite` |

## BaseMapper 和自定义 SQL

用当前版本的 `gbl run .`、`gbl build .` 或 `gbl test .`。CLI 在 Go overlay 中初始化包级变量，原始文件保持不变。若配置了 `@Scan`，请包含 Mapper 和事务函数所在的目录。直接使用 Go 工具链时注解无效，可手动调用 `orm.NewMapper[User, int64]()` 和 `orm.Transaction(fn)`。

`BaseMapper[T, K]` 的 T 是实体值类型，K 是单列主键类型。表名和主键沿用 GORM 模型配置。适配器不会自动建表。

| 调用 | 结果 |
| --- | --- |
| `users.Insert(&u)`、`users.InsertBatch(rows)` | 返回 `error`，批量参数为 `[]User` |
| `users.UpdateByID(&u)` | 按主键更新，包括零值，不补插缺失记录 |
| `users.DeleteByID(id)` | 使用 GORM 的删除规则，返回 `error` |
| `users.GetByID(id)` | 返回 `(*User, error)`，未找到返回 `nil, nil` |
| `users.List()`、`users.Page(1, 20)` | 返回 `([]User, error)`，按主键升序，页码从 1 开始 |
| `users.Count()` | 返回 `(int64, error)` |

需要自定义 SQL 时，用以下代码替换上面的变量声明。接口和包级变量放在同一文件，只有自定义 SQL 时可以省略嵌入的 BaseMapper。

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

SQL 使用 GORM 命名参数，`@name` 与形参同名，可重复使用，值由驱动绑定。不要在占位符外加引号。表名、列名固定写在 SQL 中。`@Select` 返回一个值，可追加 `error`。单条查询无结果时返回零值，指针为 nil，列表为空切片。`@Insert`、`@Update`、`@Delete` 支持无返回值、`error`、`int64` 或 `(int64, error)`，数字表示影响行数。

## 事务规则

在普通包级函数上加 `// @Transactional`。同步调用链里的 Mapper 和 `orm.DB()` 都会复用同一个 GORM 事务，嵌套调用使用 GORM 保存点。函数可正常返回业务值。最后一个返回值为 `error` 时，非 nil 触发回滚。panic 会先回滚再原样向上抛出。

自定义方法声明了 `error` 时，业务可以处理后继续、返回错误或 `panic(err)`。未声明 `error` 时，SQL 执行失败会自动 panic。正常返回时框架尝试提交，数据库本身已中止的事务仍可能提交失败。例如 PostgreSQL 的语句错误需要回退到保存点之后才能继续。更新零行本身不构成 SQL 错误，业务有要求时请检查影响行数。

异步任务不继承事务，`database.DB()` 返回的原生连接池也不等于当前本地事务。可通过 `orm.DB()` 在同一事务内执行原生 GORM 操作。会话继承当前请求的取消信号和截止时间，不要跨请求缓存。跨服务写入见 [Seata 全局事务](https://github.com/lutme/cloud-alibaba/blob/main/seata/README.md)。

运行 `go test -count=1 -v ./...` 验证共享池、事务、取消、就绪和关闭。集成测试需要 CGO，默认使用 SQLite。设置 `GBL_TEST_MYSQL_DSN` 或 `GBL_TEST_POSTGRES_DSN` 可追加对应数据库测试。请提供有建临时表权限的独立测试库。

[数据库示例](https://github.com/lutme/examples/blob/main/microservices/database/README.md) 附带通过 CLI 运行的 Mapper 和事务验收。
