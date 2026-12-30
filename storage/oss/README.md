# Alibaba Cloud OSS

Use the official Alibaba Cloud OSS Go SDK v2 through this independent Boot module.
The module works on its own or alongside MinIO. It has its own credentials,
client and bucket. Use the [source workspace](https://github.com/gblgo/examples/tree/main/microservices#run-from-sibling-checkouts)
until `storage/oss/v0.3.0` is published. Then install it with
`go get github.com/gblgo/contrib/storage/oss@v0.3.0`.
See the [migration guide](../README.md#migrating-from-v020) for existing applications.

```go
import (
    "io"
    "time"

    "github.com/gblgo/contrib/storage/oss"
)

func upload(key string, src io.Reader, size int64) (string, error) {
    if err := oss.Put(key, src, size); err != nil {
        return "", err
    }
    return oss.PresignGet(key, 5*time.Minute)
}

func download(key string, dst io.Writer) error {
    src, err := oss.Get(key)
    if err != nil {
        return err
    }
    defer src.Close()
    _, err = io.Copy(dst, src)
    return err
}
```

- `oss.Put(key, reader)` also accepts streams of unknown length. The caller owns the reader.
- `oss.Stat(key)` returns `oss.ObjectInfo` with size, content type, ETag and modification time. `oss.Delete(key)` removes the object.
- `oss.PresignPut(key, ttl)` signs uploads. Signed links last one second to seven days. Keep them out of logs.
- Use authorized UTF-8 keys of up to 1023 bytes. Empty segments, dot segments, backslashes and line breaks are rejected.
- A valid operation with no active Alibaba Cloud OSS client returns `oss.ErrUnavailable`. Requests inherit cancellation. Boot closes this client's idle connections at shutdown.

## Configuration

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
