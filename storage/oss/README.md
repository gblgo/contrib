# Alibaba Cloud OSS

Register the official Alibaba Cloud OSS Go SDK v2 adapter and use the
[shared storage API](../README.md).

```go
import _ "github.com/gblgo/contrib/storage/oss"
```

```yaml
gbl:
  storage:
    oss:
      enabled: true
      region: cn-hangzhou
      bucket: shop-assets
```

Set `OSS_ACCESS_KEY_ID` and `OSS_ACCESS_KEY_SECRET` in the environment.
Temporary credentials also use `OSS_SESSION_TOKEN`. Alternatively, supply
`access-key-id`, `access-key-secret` and optional `session-token` through
Boot's configuration sources. Provide the pair together. Keep secrets out
of tracked files.

The SDK selects the endpoint from the region. Optional `endpoint` accepts a
host or an HTTP(S) origin. A host defaults to HTTPS. Use `path-style: true`
for a compatible endpoint that requires bucket names in the path. The SDK
logger forwards warnings and errors through GBL. Operation failures report
the operation and status without object keys, signatures or response bodies.

Start with `gbl run`. Startup validates local configuration and credentials.
Bucket access is checked by the requested storage operation.
