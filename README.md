# GBL Contrib

Optional integrations and extensions for GBL.

Each integration is a separate Go module. Open its guide for import paths,
configuration and examples.

| Module | Features |
| --- | --- |
| [Redis](cache/redis/README.md) | Shared go-redis client, key operations and readiness checks |
| [Database](database/README.md) | Shared `database/sql` pool, connection limits and health checks |
| [GORM](orm/gorm/README.md) | MySQL, PostgreSQL and SQLite adapters, typed mappers and local transactions |
| [Observability](observability/README.md) | OpenTelemetry tracing and Prometheus metrics for HTTP servers and clients |
