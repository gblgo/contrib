# Redis for GBL

This optional Boot adapter manages one go-redis/v9 client for a single endpoint. Use the [working example](https://github.com/lutme/examples/tree/main/microservices/redis/) and the matching workspace modules.

```yaml
gbl:
  cache:
    redis:
      enabled: true
      addr: 127.0.0.1:6379
      db: 0
      pool-size: 16
      min-idle: 0
      timeout: 3s
      tls: false
```

Import `github.com/gblgo/contrib/cache/redis` and keep `gbl.Run()`. Configure credentials using `GBL_CACHE_REDIS_USERNAME` and `GBL_CACHE_REDIS_PASSWORD` if required. Boot pings the endpoint before publishing the pool, includes it in readiness checks and closes it after drain. A failed startup ping fails startup. A disabled component creates no pool. Settings are fixed until restart.

```go
if err := redis.Set("demo:user:42", "Ava", time.Minute); err != nil {
    return err
}
name, err := redis.Get("demo:user:42")
```

Use `errors.Is(err, redis.Nil)` for a miss and `errors.Is(err, redis.ErrUnavailable)` for an inactive component. `redis.Del(keys...)` reports the removal count. These functions use the current handler context when available. A zero TTL stores a persistent value. For explicit contexts, pipelines or native data structures use `c, err := redis.Client()` and the native SDK methods. Leave pool shutdown to Boot.

Run `go test -race ./...` in this module. Set `GBL_REDIS_TEST_ADDR` to an isolated loopback server and optionally set `GBL_REDIS_TEST_PASSWORD` to enable the integration test. It uses a unique short-lived key. Local checks ran against Memurai for Redis 8.2.0.0 with go-redis v9.24.1. Cluster and Sentinel failover are outside this single-endpoint adapter.
