# MinIO

Use the official MinIO Go SDK through this independent Boot module.
The module works on its own or alongside OSS. It has its own credentials,
client and bucket. Use the [source workspace](https://github.com/gblgo/examples/tree/main/microservices#run-from-sibling-checkouts)
until `storage/minio/v0.3.0` is published. Then install it with
`go get github.com/gblgo/contrib/storage/minio@v0.3.0`.
See the [migration guide](../README.md#migrating-from-v020) for existing applications.

```go
import (
    "io"
    "time"

    "github.com/gblgo/contrib/storage/minio"
)

func upload(key string, src io.Reader, size int64) (string, error) {
    if err := minio.Put(key, src, size); err != nil {
        return "", err
    }
    return minio.PresignGet(key, 5*time.Minute)
}

func download(key string, dst io.Writer) error {
    src, err := minio.Get(key)
    if err != nil {
        return err
    }
    defer src.Close()
    _, err = io.Copy(dst, src)
    return err
}
```

- `minio.Put(key, reader)` also accepts streams of unknown length. The caller owns the reader.
- `minio.Stat(key)` returns `minio.ObjectInfo` with size, content type, ETag and modification time. `minio.Delete(key)` removes the object.
- `minio.PresignPut(key, ttl)` signs uploads. Signed links last one second to seven days. Keep them out of logs.
- Use authorized UTF-8 keys of up to 1023 bytes. Empty segments, dot segments, backslashes and line breaks are rejected.
- A valid operation with no active MinIO client returns `minio.ErrUnavailable`. Requests inherit cancellation. Boot closes this client's idle connections at shutdown.

## Configuration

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

## Signed URL verification

The local MinIO exercise uploaded `hello` (5 bytes), downloaded it through a signed GET, then overwrote the same key through a signed PUT with a 10-byte UTF-8 payload. Both the application and the signed GET returned the new content. After deletion the SDK reported `NoSuchKey`. Use a disposable private bucket and keep the signed links out of logs. See the [MinIO example](https://github.com/gblgo/examples/tree/main/microservices/storage) for the PowerShell commands.
