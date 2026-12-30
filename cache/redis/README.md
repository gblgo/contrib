# Redis for GBL · Redis 缓存

Import `github.com/gblgo/contrib/cache/redis` and start with `gbl.Run()`. Choose **one** configuration below. The [official example](https://github.com/gblgo/examples/tree/main/microservices/redis) switches between these deployments with Boot profiles.

导入 `github.com/gblgo/contrib/cache/redis` 后用 `gbl.Run()` 启动。以下四份配置任选一份写入 `application.yaml`。[官方示例](https://github.com/gblgo/examples/tree/main/microservices/redis)提供对应的环境配置，切换部署方式无需改业务代码。

## Standalone · 单机

Existing configurations with only `addr` still work. The values below are the defaults except for the opt-in `enabled` switch.

旧版单地址配置继续生效。除需显式开启的 `enabled` 外，下列均为默认值。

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

## Fixed primary and replicas · 固定主从

Configure replication on Redis first. Reads rotate through the listed replicas. If roles change, update the addresses and restart the application.

先在 Redis 侧建好复制关系。普通读取轮询指定的副本。固定地址无法跟随主从切换，角色变化后需更新地址并重启应用。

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

## Redis Sentinel · 哨兵

List Sentinel endpoints and the monitored primary group. The SDK follows promotions and discovers replicas. Use `GBL_CACHE_REDIS_SENTINEL_USERNAME` and `GBL_CACHE_REDIS_SENTINEL_PASSWORD` for Sentinel authentication.

`addrs` 填哨兵地址，`master-name` 填监控组名。客户端跟随哨兵切主并发现副本。哨兵凭据使用 `sentinel-username` 和 `sentinel-password`，可通过上面的环境变量注入。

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

## Redis Cluster · 集群

Supply at least one seed, preferably several. Clients must reach the advertised nodes. Only `db: 0` is allowed. Use a common hash tag for multi-key commands, e.g. `redis.Del("user:{42}:name", "user:{42}:email")`.

`addrs` 至少配置一个种子节点，建议配置多个。应用必须能访问集群公布的节点地址。仅允许 `db: 0`。多键操作需落在同一哈希槽，可像上例一样使用相同的 `{42}` 标签。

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

### 验证 Redis Cluster 自动切主

用 `CLUSTER KEYSLOT gbl:demo:users:42` 和 `CLUSTER NODES` 找到[示例键](https://github.com/gblgo/examples/tree/main/microservices/redis)所属的主节点和副本。在隔离的 [Redis Cluster](https://redis.io/docs/latest/operate/oss_and_stack/management/scaling/) 中写入并确认已复制后，再停止持有该槽的主节点。

本次使用 Redis 8.12.2 的 Windows MSYS2 社区构建版。三主三从实测，槽 6145 从 7001 转到其副本 7003。应用未重启，强制读主返回 `user-42`，删除返回 `1`，再次读主返回 404。重新回填成功，旧主恢复后作为副本加入。节点分配和选举时间以现场为准，故障前尚未复制的写入可能丢失。

## Read and write routing · 读写路由

```go
if err := redis.Set("demo:user:42", "Ava", time.Minute); err != nil {
    return err
}
name, err := redis.GetPrimary("demo:user:42")
```

| API | Behavior | 行为 |
| --- | --- | --- |
| `redis.Get(key)` | Reads the primary by default. With `read-from-replicas: true`, prefers replicas and can return stale data. | 默认读主，开启分离后优先读副本，可能读到旧值。 |
| `redis.GetPrimary(key)` | Reads the primary directly, including immediately after a write. | 强制读主，适合写后立即读取。 |
| `redis.Set(key, value, ttl)` | Writes to the primary. Zero TTL persists, negative TTL is invalid. | 写主节点，零表示持久保存，拒绝负值。 |
| `redis.Del(keys...)` | Deletes on the primary and returns the number removed. | 在主节点删除并返回删除数量。 |
| `redis.PrimaryClient()` | Shared `sdk.UniversalClient` for writes and primary reads in every mode. | 所有模式通用的原生主节点客户端。 |
| `redis.ReadClient()` | Selects a native client for read-only commands. Direct calls bypass the helper's extra fallback. | 按策略选择原生客户端，仅用于读命令。直接调用不经过快捷方法的额外回退。 |
| `redis.Client()` | Legacy `*redis.Client` for standalone and Sentinel. Returns `redis.ErrClusterMode` in Cluster. | 保留单机和哨兵原生接口。集群请使用上面两个通用接口。 |

Helpers inherit the request context. On a replica transport failure, `Get` tries the primary once if the context is still active. A miss (`errors.Is(err, redis.Nil)`) is final. Authentication and command errors propagate. An inactive component returns `redis.ErrUnavailable`. Never close shared clients yourself.

快捷方法继承请求上下文。副本读取发生网络错误且请求仍有效时，`Get` 会回主节点再读一次。未命中直接返回 `redis.Nil`，认证失败和命令错误原样返回。组件未就绪时返回 `redis.ErrUnavailable`。共享客户端由 Boot 关闭。

## Operations · 运维

- Use `GBL_CACHE_REDIS_USERNAME` and `GBL_CACHE_REDIS_PASSWORD` for data nodes. `tls: true` requires TLS 1.2+ with a valid certificate for each contacted host, including Sentinel.
- `pool-size` and `min-idle` apply per pool. Read splitting adds separate pools. `timeout` covers dial, read, write, pool wait and readiness PING. Restart to change settings.
- Boot checks the primary or every known Cluster primary before publishing clients and on readiness probes. Replicas are optional. SDK diagnostics and fallback events go through the GBL logger. Redis server logs stay with Redis.

数据节点凭据使用 `GBL_CACHE_REDIS_USERNAME`、`GBL_CACHE_REDIS_PASSWORD`。开启 TLS 后，所有连接（含哨兵）最低使用 TLS 1.2，分别验证目标主机证书。连接数与最小空闲数按池计算，读写分离会增加独立连接池。超时覆盖建连、读写、等候连接和健康检查。修改配置后重启生效。

启动和就绪检查会对主节点执行 PING，集群检查所有已知主节点。副本不阻塞启动。适配器与 go-redis SDK 诊断走 GBL 日志，Redis 服务端自行管理日志。

## Local checks · 本地验证

If you have the local test files, run `go test -race ./...` in this module. Set `GBL_REDIS_TEST_ADDR` to an isolated loopback instance and optionally `GBL_REDIS_TEST_PASSWORD` for the single-node integration check. For live routing and failover checks, follow the [example guide](https://github.com/gblgo/examples/tree/main/microservices/redis).

单机集成检查需要本地测试文件，使用上述环境变量指定隔离的本机实例。主从、哨兵和集群的联调步骤见官方示例。
