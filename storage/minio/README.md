# MinIO

Register the official MinIO Go SDK adapter and use the
[shared storage API](../README.md).

```go
import _ "github.com/gblgo/contrib/storage/minio"
```

```yaml
gbl:
  storage:
    minio:
      enabled: true
      endpoint: localhost:9000
      bucket: shop-assets
      region: us-east-1
      secure: false
```

Use a host with an optional port and no scheme. HTTPS is the default.
The example disables TLS for a local HTTP server. Omit `region` to allow
SDK bucket location discovery.

Set `MINIO_ACCESS_KEY` and `MINIO_SECRET_KEY` in the environment. Temporary
credentials also use `MINIO_SESSION_TOKEN`. Alternatively, supply `access-key`,
`secret-key` and optional `session-token` through Boot's configuration
sources. Provide the pair together. Keep secrets out of tracked files.

Start with `gbl run`. The adapter checks configuration locally and opens
the existing bucket on demand. Failed SDK requests generate a GBL warning.
Raw HTTP trace data is discarded to protect headers, query strings and bodies.
