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

## Signed URL verification · 预签名验收

The local MinIO exercise uploaded `hello` (5 bytes), downloaded it through a signed GET, then overwrote the same key through a signed PUT with `GBL 海蓝` (10 UTF-8 bytes). Both the application and the signed GET returned the new content. After deletion the SDK reported `NoSuchKey`. Use a disposable private bucket and keep the signed links out of logs. See the [MinIO example](https://github.com/gblgo/examples/tree/main/microservices/storage) for the PowerShell commands.

本机 MinIO 实测先上传 `hello`（5 字节），通过预签名 GET 下载，再用预签名 PUT 将同一个对象覆盖为 `GBL 海蓝`（UTF-8 编码 10 字节）。应用和预签名 GET 均能读到新内容，删除后 SDK 返回 `NoSuchKey`。请使用专用私有桶，避免把签名链接写入日志。操作步骤见[官方示例](https://github.com/gblgo/examples/tree/main/microservices/storage)。
