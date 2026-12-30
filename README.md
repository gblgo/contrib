# GBL Contrib

Optional integrations and extensions for GBL.

Each integration is a separate Go module. Open its guide for import paths,
configuration and examples.

The original `v0.2.0` tags remain available. [OSS and MinIO](storage/README.md) now publish independently at `v0.3.0` (pending). The new [RocketMQ adapter](mq/rocketmq/README.md) uses the separate tag `mq/rocketmq/v0.2.0`. Until it is published, use the [shared workspace](https://github.com/gblgo/examples/tree/main/microservices#run-from-sibling-checkouts) and the matching CLI.

| Module | Features |
| --- | --- |
| [RocketMQ](mq/rocketmq/README.md) | Apache RocketMQ 5 publishing, typed consumers, redelivery and multi-proxy connections |
| [Zap](logging/zap/README.md) | Structured logging, rotating files, access logs and trace correlation |
| [Redis](cache/redis/README.md) | Standalone, Sentinel, Cluster, replica reads and readiness checks |
| [Database](database/README.md) | Native SQL pools, health and dbresolver/v2 · [PostgreSQL sources and read replicas](https://github.com/gblgo/examples/tree/main/microservices/database/postgres) |
| [GORM](orm/gorm/README.md) | GORM DBResolver and mapper transactions |
| [Observability](observability/README.md) | OpenTelemetry tracing and Prometheus metrics for HTTP servers and clients |
| [JWT](security/jwt/README.md) | RS256 token issuance, Bearer authentication and request claims |
| [Casbin](security/casbin/README.md) | File policies and Casbin GORM adapter |
| [Alibaba Cloud OSS](storage/oss/README.md) | Independent OSS SDK v2 client, streaming, metadata and signed URLs |
| [MinIO](storage/minio/README.md) | Independent MinIO Go SDK client, streaming, metadata and signed URLs |
| [Swagger](swagger/README.md) | Schema generation, OpenAPI validation with kin-openapi and embedded Swagger UI |

Import the required adapters, enable their sections in `application.yaml` and
start with `gbl run`. All adapters use the application logger. In a source
checkout, include the matching local GBL, Boot and adapter modules in your Go
workspace. Import only the storage adapters you use. Both can run at the same time.
