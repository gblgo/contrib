# GBL logging with Zap

Import the adapter alongside GBL and start with `gbl run`.

```go
package main

import (
    _ "github.com/gblgo/contrib/logging/zap"
    "github.com/gblgo/gbl"
)

func main() { gbl.Run() }

// @Get("/hello")
func Hello() string {
    gbl.Info("hello")
    return "ok"
}
```

Use local YAML or a remote configuration document.

```yaml
gbl:
  logging:
    enabled: true
    level: info
    format: json
    console: true
    file:
      enabled: true
      path: logs/app.log
      max-size: 100
      max-backups: 10
      max-age: 30
      compress: true
    access-log:
      enabled: true
    redact-fields: [email]
```

Only `enabled: true` is required. Console output defaults to JSON on stderr with a plain startup banner. Files and HTTP access logging are opt-in. For JSON-only output set `console: false` and enable a file. The file includes the banner as one record. Each process should use its own file. Rotation uses MiB and days.

GBL buffers up to 1,024 early events within a 1 MiB budget while reading configuration. It reports overflow through the chosen logger. A manually installed `gbl.SetLogger` takes precedence. Otherwise the selected logger starts before ordinary components, replays buffered events, and closes after shutdown or rollback. If configuration or logger setup fails before selection, GBL reports the failure through its default logger.

Reload supports level (debug, info, warn, error), access logging and redaction keys. Restart to change other options. Access logs use route templates and include active OpenTelemetry IDs. Redaction covers named key/value pairs. Keep secrets out of message strings and nested objects.

Enabled adapters use public in-process SDK logging hooks where available. SDK-wide hooks can affect other clients sharing the same SDK. Seata may emit its own initialization messages. RocketMQ's internal logger stays SDK-owned. Server-side logging and the default Go log and slog settings are unchanged.
