# GBL GORM

Import the adapter and the dialect your application uses. Enable `gbl.orm.gorm.enabled` alongside the [data source configuration](../../database/README.md). GORM reuses the data source's `*sql.DB`, so you only configure the DSN and pool once.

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

| Driver name | Dialect import path |
| --- | --- |
| `mysql` | `github.com/gblgo/contrib/orm/gorm/mysql` |
| `pgx` | `github.com/gblgo/contrib/orm/gorm/postgres` |
| `sqlite3` | `github.com/gblgo/contrib/orm/gorm/sqlite` |

## BaseMapper and custom SQL

Use the matching CLI to run `gbl run .`, `gbl build .` or `gbl test .`. The CLI initializes package variables in a Go build overlay and leaves your source files unchanged. If you use `@Scan`, include the directories containing mappers and transaction functions. The standard Go toolchain skips these annotations. You can call `orm.NewMapper[User, int64]()` and `orm.Transaction(fn)` directly instead.

In `BaseMapper[T, K]`, `T` is the model value type and `K` is the type of its single-column primary key. GORM model settings determine the table name and primary key. Create the tables before using the adapter.

| Call | Result |
| --- | --- |
| `users.Insert(&u)`, `users.InsertBatch(rows)` | Returns `error`. The batch method accepts `[]User`. |
| `users.UpdateByID(&u)` | Updates by primary key, including zero values. A missing row stays absent. |
| `users.DeleteByID(id)` | Applies GORM's deletion rules and returns `error`. |
| `users.GetByID(id)` | Returns `(*User, error)`, or `nil, nil` if no row matches. |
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

## Transactions

Add `// @Transactional` to a package-level function. Mapper calls and `orm.DB()` share the same GORM transaction throughout the synchronous call chain. Nested transactions use GORM savepoints. The function can return business values. A non-nil final `error` triggers rollback. A panic rolls back the transaction before propagating the original panic value.

If a custom method declares an `error` result, the caller can handle it and continue, return it or call `panic(err)`. Without an `error` result, SQL failures trigger a panic automatically. On a normal return, the framework attempts to commit. The commit may still fail if the database has aborted the transaction. For example, after a PostgreSQL statement error, roll back to a savepoint before continuing. Updating zero rows is a valid SQL result. Check the affected row count if your application requires a match.

Asynchronous tasks do not inherit the transaction. The native pool returned by `database.DB()` also runs outside it. Use `orm.DB()` for native GORM operations within the same transaction. Sessions inherit the current request's cancellation and deadline. Never cache a session across requests. For writes across services, see [Seata global transactions](https://github.com/lutme/cloud-alibaba/blob/main/seata/README.md).

Run `go test -count=1 -v ./...` to test pool sharing, transactions, cancellation, readiness and shutdown. Integration tests require CGO and use SQLite by default. Set `GBL_TEST_MYSQL_DSN` or `GBL_TEST_POSTGRES_DSN` to test another database. Use a dedicated test database with permission to create temporary tables.

The [database example](https://github.com/lutme/examples/blob/main/microservices/database/README.md) includes CLI acceptance tests for mappers and transactions.
