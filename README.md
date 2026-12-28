# GBL Contrib

Optional integrations and extensions for GBL.

Each integration is a separate Go module. Open its guide for import paths,
configuration and examples.

| Module | Features |
| --- | --- |
| [Zap](logging/zap/README.md) | Structured logging, rotating files, access logs and trace correlation |
| [Redis](cache/redis/README.md) | Shared go-redis client, key operations and readiness checks |
| [Database](database/README.md) | Shared `database/sql` pool, connection limits and health checks |
| [GORM](orm/gorm/README.md) | MySQL, PostgreSQL and SQLite adapters, typed mappers and local transactions |
| [Observability](observability/README.md) | OpenTelemetry tracing and Prometheus metrics for HTTP servers and clients |
| [JWT](security/jwt/README.md) | RS256 token issuance, Bearer authentication and request claims |
| [Casbin](security/casbin/README.md) | Route authorization with file or database policies |
| [Object storage](storage/README.md) | Streaming reads and writes, metadata, deletion and signed URLs |
| [Alibaba Cloud OSS](storage/oss/README.md) | OSS SDK v2 provider for object storage |
| [MinIO](storage/minio/README.md) | MinIO Go SDK provider for object storage |
| [Swagger](swagger/README.md) | OpenAPI 3 generation and an embedded Swagger UI |

Import the required adapters, enable their sections in `application.yaml` and
start with `gbl run`. All adapters use the application logger. In a source
checkout, include the matching local GBL, Boot and adapter modules in your Go
workspace. The storage providers also need the shared storage module.
