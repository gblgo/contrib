# Redis for GBL

Import `github.com/gblgo/contrib/cache/redis` and start with `gbl.Run()`. Choose **one** configuration below for `application.yaml`. The [official example](https://github.com/gblgo/examples/tree/main/microservices/redis) switches between these deployments with Boot profiles.

## Standalone

Existing configurations with only `addr` still work. The values below are the defaults except for the opt-in `enabled` switch.

```yaml
gbl:
  cache:
    redis:
      enabled: true
      mode: standalone
      addr: 127.0.0.1:6379
      db: 0
      pool-size: 16
      min-idle: 0
      timeout: 3s
      tls: false
```

## Fixed primary and replicas

Configure replication on Redis first. Reads rotate through the listed replicas. If roles change, update the addresses and restart the application.

```yaml
gbl:
  cache:
    redis:
      enabled: true
      mode: standalone
      addr: 127.0.0.1:6379
      replica-addrs:
        - 127.0.0.1:6380
        - 127.0.0.1:6381
      read-from-replicas: true
```

## Redis Sentinel

List Sentinel endpoints in `addrs` and the monitored group in `master-name`. The SDK follows promotions and discovers replicas. Set `sentinel-username` and `sentinel-password` through `GBL_CACHE_REDIS_SENTINEL_USERNAME` and `GBL_CACHE_REDIS_SENTINEL_PASSWORD`.

```yaml
gbl:
  cache:
    redis:
      enabled: true
      mode: sentinel
      master-name: mymaster
      addrs:
        - 127.0.0.1:26379
        - 127.0.0.1:26380
        - 127.0.0.1:26381
      read-from-replicas: true
```

## Redis Cluster

List at least one seed in `addrs`, preferably several. Clients must reach the advertised nodes. Only `db: 0` is allowed. Use a common hash tag such as `{42}` for multi-key commands, e.g. `redis.Del("user:{42}:name", "user:{42}:email")`.

```yaml
gbl:
  cache:
    redis:
      enabled: true
      mode: cluster
      addrs:
        - 127.0.0.1:7000
        - 127.0.0.1:7001
        - 127.0.0.1:7002
      read-from-replicas: true
```

### Verify Redis Cluster promotion

Use `CLUSTER KEYSLOT gbl:demo:users:42` and `CLUSTER NODES` to locate the primary and replica for the [example key](https://github.com/gblgo/examples/tree/main/microservices/redis). Write the key and confirm replication before stopping the owner in a disposable [Redis Cluster](https://redis.io/docs/latest/operate/oss_and_stack/management/scaling/).

In a six-process run with the community Windows MSYS2 build of Redis 8.12.2, slot 6145 moved from port 7001 to its replica at 7003. The application stayed up. A primary read returned `user-42`, deletion returned `1` and a subsequent primary read returned 404. Refilling succeeded and the original owner rejoined as a replica. Addresses and election time vary. Check replication before failover because recent writes can be lost.

## Read and write routing

```go
if err := redis.Set("demo:user:42", "Ava", time.Minute); err != nil {
    return err
}
name, err := redis.GetPrimary("demo:user:42")
```

| API | Behavior |
| --- | --- |
| `redis.Get(key)` | Reads the primary by default. With `read-from-replicas: true`, prefers replicas and can return stale data. |
| `redis.GetPrimary(key)` | Reads the primary directly, including immediately after a write. |
| `redis.Set(key, value, ttl)` | Writes to the primary. Zero TTL persists, negative TTL is invalid. |
| `redis.Del(keys...)` | Deletes on the primary and returns the number removed. |
| `redis.PrimaryClient()` | Shared `sdk.UniversalClient` for writes and primary reads in every mode. |
| `redis.ReadClient()` | Selects a native client for read-only commands. Direct calls bypass the helper's extra fallback. |
| `redis.Client()` | Legacy `*redis.Client` for standalone and Sentinel. Returns `redis.ErrClusterMode` in Cluster. |

Helpers inherit the request context. On a replica transport failure, `Get` tries the primary once if the context is still active. A miss (`errors.Is(err, redis.Nil)`) is final. Authentication and command errors propagate. An inactive component returns `redis.ErrUnavailable`. Never close shared clients yourself.

## Operations

- Use `GBL_CACHE_REDIS_USERNAME` and `GBL_CACHE_REDIS_PASSWORD` for data nodes. `tls: true` requires TLS 1.2+ with a valid certificate for each contacted host, including Sentinel.
- `pool-size` and `min-idle` apply per pool. Read splitting adds separate pools. `timeout` covers dial, read, write, pool wait and readiness PING. Restart to change settings.
- Boot checks the primary or every known Cluster primary before publishing clients and on readiness probes. Replicas are optional. SDK diagnostics and fallback events go through the GBL logger. Redis server logs stay with Redis.

## Local checks

If you have the local test files, run `go test -race ./...` in this module. Set `GBL_REDIS_TEST_ADDR` to an isolated loopback instance and optionally `GBL_REDIS_TEST_PASSWORD` for the single-node integration check. For live routing and failover checks, follow the [example guide](https://github.com/gblgo/examples/tree/main/microservices/redis).
