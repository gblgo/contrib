# GBL Contrib

Optional integrations and extensions for GBL.

Each integration is a separate Go module. Open its guide for import paths,
configuration and examples.

All 11 modules target `v0.2.0`. Use the [shared workspace](https://github.com/gblgo/examples/tree/main/microservices#run-from-sibling-checkouts) until their [individual tags](https://github.com/gblgo/examples/tree/main/microservices#planned-module-tags) are published. For example, Redis uses `cache/redis/v0.2.0`.

11 个模块计划发布 `v0.2.0`，各自按模块目录打标签，例如 Redis 对应 `cache/redis/v0.2.0`。发布前请使用[本地工作区](https://github.com/gblgo/examples/tree/main/microservices#run-from-sibling-checkouts)。

| Module | Features |
| --- | --- |
| [Zap](logging/zap/README.md) | Structured logging, rotating files, access logs and trace correlation |
| [Redis](cache/redis/README.md) | Standalone, Sentinel, Cluster, replica reads and readiness checks · 单机、哨兵、集群、读写分离与健康检查 |
| [Database](database/README.md) | Native SQL pools, health and dbresolver/v2 · [PostgreSQL 多数据源与主从读写分离](https://github.com/gblgo/examples/tree/main/microservices/database/postgres) |
| [GORM](orm/gorm/README.md) | GORM DBResolver and mapper transactions · 官方读写分离插件与事务主库绑定 |
| [Observability](observability/README.md) | OpenTelemetry tracing and Prometheus metrics for HTTP servers and clients |
| [JWT](security/jwt/README.md) | RS256 token issuance, Bearer authentication and request claims |
| [Casbin](security/casbin/README.md) | File policies and Casbin GORM adapter · 文件策略与官方数据库适配器 |
| [Object storage](storage/README.md) | Streaming reads and writes, metadata, deletion and signed URLs |
| [Alibaba Cloud OSS](storage/oss/README.md) | OSS SDK v2 provider for object storage |
| [MinIO](storage/minio/README.md) | MinIO Go SDK provider for object storage |
| [Swagger](swagger/README.md) | kin-openapi and embedded Swagger UI · 模型生成与 OpenAPI 校验 |

Import the required adapters, enable their sections in `application.yaml` and
start with `gbl run`. All adapters use the application logger. In a source
checkout, include the matching local GBL, Boot and adapter modules in your Go
workspace. The storage providers also need the shared storage module.
