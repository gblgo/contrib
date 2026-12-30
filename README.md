# GBL Contrib

Optional integrations and extensions for GBL.

Each integration is a separate Go module. Open its guide for import paths,
configuration and examples.

All 11 modules target `v0.2.0`. Use the [shared workspace](https://github.com/gblgo/examples/tree/main/microservices#run-from-sibling-checkouts) until their [individual tags](https://github.com/gblgo/examples/tree/main/microservices#planned-module-tags) are published. For example, Redis uses `cache/redis/v0.2.0`.

| Module | Features |
| --- | --- |
| [Zap](logging/zap/README.md) | Structured logging, rotating files, access logs and trace correlation |
| [Redis](cache/redis/README.md) | Standalone, Sentinel, Cluster, replica reads and readiness checks |
| [Database](database/README.md) | Native SQL pools, health and dbresolver/v2 · [PostgreSQL sources and read replicas](https://github.com/gblgo/examples/tree/main/microservices/database/postgres) |
| [GORM](orm/gorm/README.md) | GORM DBResolver and mapper transactions |
| [Observability](observability/README.md) | OpenTelemetry tracing and Prometheus metrics for HTTP servers and clients |
| [JWT](security/jwt/README.md) | RS256 token issuance, Bearer authentication and request claims |
| [Casbin](security/casbin/README.md) | File policies and Casbin GORM adapter |
| [Object storage](storage/README.md) | Streaming reads and writes, metadata, deletion and signed URLs |
| [Alibaba Cloud OSS](storage/oss/README.md) | OSS SDK v2 provider for object storage |
| [MinIO](storage/minio/README.md) | MinIO Go SDK provider for object storage |
| [Swagger](swagger/README.md) | Schema generation, OpenAPI validation with kin-openapi and embedded Swagger UI |

Import the required adapters, enable their sections in `application.yaml` and
start with `gbl run`. All adapters use the application logger. In a source
checkout, include the matching local GBL, Boot and adapter modules in your Go
workspace. The storage providers also need the shared storage module.
