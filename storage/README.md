# Object storage adapters

Choose [Alibaba Cloud OSS](oss/README.md), [MinIO](minio/README.md) or both.
This directory groups two independent Go modules. Each owns its SDK, client,
bucket, credentials, transport and Boot lifecycle. Both use the GBL logger and
inherit request cancellation. The package you call selects the bucket.

| Module | Boot configuration | Next tag |
| --- | --- | --- |
| `github.com/gblgo/contrib/storage/oss` | `gbl.storage.oss` | `storage/oss/v0.3.0` |
| `github.com/gblgo/contrib/storage/minio` | `gbl.storage.minio` | `storage/minio/v0.3.0` |

Use the [source workspace](https://github.com/gblgo/examples/tree/main/microservices#run-from-sibling-checkouts)
until the new tags are published. See the [dual-client example](https://github.com/gblgo/examples/tree/main/microservices/storage)
for independent requests to the same object key.

## Migrating from v0.2.0

1. Change the blank import of each adapter you use to a regular import. Remove the parent `github.com/gblgo/contrib/storage` import.
2. Replace `storage.Put`, `Get`, `Stat`, `Delete`, `PresignGet` and `PresignPut` calls with the corresponding `oss.` or `minio.` calls. Use that package's `ObjectInfo` and `ErrUnavailable`.
3. Keep your existing YAML sections. Enable both to access both buckets in one process. Each disabled adapter returns its own `ErrUnavailable` for valid keys.
4. Remove the parent module from local workspace entries. After publication, upgrade the adapters you use and run `go mod tidy` and `go mod verify`.

The original `storage/v0.2.0`, `storage/oss/v0.2.0` and `storage/minio/v0.2.0`
tags remain available. Keep the old modules together at `v0.2.0` until you
migrate. The new adapters do not register with the old shared API.
