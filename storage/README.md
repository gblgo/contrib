# Object storage

Use `github.com/gblgo/contrib/storage` in business code. Register one provider
with a blank import and configure an existing bucket using the
[Alibaba Cloud OSS](oss/README.md) or [MinIO](minio/README.md) guide.
Both providers may be imported, but enabling both fails startup. Without
an enabled provider, operations on valid keys return `storage.ErrUnavailable`.

```go
import (
    "io"
    "time"

    "github.com/gblgo/contrib/storage"
    _ "github.com/gblgo/contrib/storage/oss"
)

func upload(key string, src io.Reader, size int64) (string, error) {
    if err := storage.Put(key, src, size); err != nil {
        return "", err
    }
    return storage.PresignGet(key, 10*time.Minute)
}

func download(key string, dst io.Writer) error {
    src, err := storage.Get(key)
    if err != nil {
        return err
    }
    defer src.Close()
    _, err = io.Copy(dst, src)
    return err
}
```

- `Put(key, reader)` also accepts a stream without an explicit length. Pass
  the exact byte count when known. The caller owns the reader.
- `Stat(key)` returns the key, byte size, content type, ETag and last modification time.
- `Delete(key)` removes the specified object.
- `PresignGet(key, ttl)` and `PresignPut(key, ttl)` issue temporary URLs for a
  single key. Use a lifetime between one second and seven days. Treat the URL
  as a credential and keep it out of logs.

Use UTF-8 keys such as `avatars/42.png` up to 1023 bytes. Empty segments,
backslashes, dot segments and line breaks are rejected. Authorize the key
before granting access. The SDK calls inherit request cancellation on the
serving goroutine. Close download streams before returning from the handler.
Boot releases the adapter's HTTP connections during shutdown.
