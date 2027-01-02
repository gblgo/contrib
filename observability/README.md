# GBL HTTP observability

Import the packages that the application uses. Both register with Boot and stay disabled until configured. Keep the existing `gbl.Run()` entry point.

```go
import (
    _ "github.com/gblgo/contrib/observability/otel"
    _ "github.com/gblgo/contrib/observability/prometheus"
)
```

```yaml
gbl:
  application:
    name: order-service
  observability:
    otel:
      enabled: true
      endpoint: http://127.0.0.1:4318/v1/traces
    prometheus:
      enabled: true
      listen: 127.0.0.1:9090
```

OpenTelemetry uses an application-owned tracer provider and batches OTLP/HTTP protobuf spans. Configure an HTTP(S) endpoint, including its path for nonstandard collectors. The exporter uses the application name as `service.name`. W3C Trace Context connects each server span with its outgoing client spans. A client span covers the logical call including retries. Only detached span identifiers travel with a captured task. Use the matching CLI and import the adapter directly in scanned application code for async propagation without `@BeforeRequest`.

Prometheus uses a private registry and a dedicated `GET /metrics` listener. Use a distinct management address per process and restrict access to trusted scrapers. A bind conflict fails startup. Metrics include `gbl_http_requests_total`, `gbl_http_duration_seconds`, `gbl_http_response_bytes_total`, `gbl_http_blocked_total` and `gbl_http_retries_total`. Labels identify direction, method, route template and target service. Request counts include the final HTTP status, or 0 when no response arrived. Response bytes measure the server write or the final client read. HEAD contributes zero body bytes even when the corresponding GET has a nonempty representation. Unmatched requests and CORS preflights have fixed labels.

The adapters omit raw paths, query strings, headers and error messages from telemetry. When constructing a low-level client call directly, use a static service name and route template. Restart to change the listener, exporter or component switches.

See the [two-service example](https://github.com/lutme/examples/blob/main/microservices/governance/README.md) for local replacements and integration tests.
