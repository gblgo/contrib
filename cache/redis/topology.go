// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package redis

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	sdk "github.com/redis/go-redis/v9"
)

type options struct {
	Mode                     string
	Addr, Username, Password string
	Addrs                    []string
	MasterName               string   `yaml:"master-name"`
	SentinelUsername         string   `yaml:"sentinel-username"`
	SentinelPassword         string   `yaml:"sentinel-password"`
	ReplicaAddrs             []string `yaml:"replica-addrs"`
	ReadFromReplicas         bool     `yaml:"read-from-replicas"`
	DB                       int
	TLS                      bool
	PoolSize                 int `yaml:"pool-size"`
	MinIdle                  int `yaml:"min-idle"`
	Timeout                  time.Duration
}

// validate resolves the legacy single-address defaults before Boot opens sockets.
func (o *options) validate() error {
	if o.DB < 0 || o.Timeout <= 0 || o.PoolSize < 1 || o.MinIdle < 0 || o.MinIdle > o.PoolSize {
		return errors.New("redis: invalid db, timeout, pool-size or min-idle")
	}
	if o.Mode != "sentinel" && (o.MasterName != "" || o.SentinelUsername != "" || o.SentinelPassword != "") {
		return errors.New("redis: master-name and Sentinel credentials require sentinel mode")
	}
	switch o.Mode {
	case "", "standalone":
		o.Mode = "standalone"
		if len(o.Addrs) != 0 {
			return errors.New("redis: standalone mode uses addr, not addrs")
		}
		if o.Addr == "" {
			o.Addr = "127.0.0.1:6379"
		}
		if o.ReadFromReplicas && len(o.ReplicaAddrs) == 0 {
			return errors.New("redis: standalone replica reads require replica-addrs")
		}
		return validateAddresses("addr and replica-addrs", append([]string{o.Addr}, o.ReplicaAddrs...))
	case "cluster", "sentinel":
		if o.Addr != "" || len(o.ReplicaAddrs) != 0 {
			return fmt.Errorf("redis: remove addr and replica-addrs in %s mode", o.Mode)
		}
		if len(o.Addrs) == 0 {
			return fmt.Errorf("redis: %s mode requires at least one endpoint in addrs", o.Mode)
		}
		if o.Mode == "cluster" && o.DB != 0 {
			return errors.New("redis: cluster mode requires db 0")
		}
		if o.Mode == "sentinel" && strings.TrimSpace(o.MasterName) == "" {
			return errors.New("redis: sentinel mode requires master-name")
		}
		return validateAddresses("addrs", o.Addrs)
	default:
		return errors.New("redis: mode must be standalone, sentinel or cluster")
	}
}

// Never include a raw endpoint in errors because it may contain credentials.
func validateAddresses(field string, addrs []string) error {
	seen := make(map[string]bool, len(addrs))
	for _, addr := range addrs {
		host, p, err := net.SplitHostPort(addr)
		port, parseErr := strconv.ParseUint(p, 10, 16)
		if err != nil || parseErr != nil || host == "" || port == 0 || strings.ContainsAny(host, "/@ \t\r\n") {
			return fmt.Errorf("redis: %s must use host:port", field)
		}
		if seen[addr] {
			return fmt.Errorf("redis: duplicate address in %s", field)
		}
		seen[addr] = true
	}
	return nil
}

// Each target keeps its own warning state so a healthy replica cannot mask
// a different replica's outage during round-robin reads.
type target struct {
	client sdk.UniversalClient
	failed atomic.Bool
}

type clients struct {
	primary target
	readers []target
	next    atomic.Uint64
}

// open keeps the primary route separate so explicit primary reads still follow
// Cluster redirects and Sentinel promotions without consulting a replica.
func (o options) open() *clients {
	opts := sdk.UniversalOptions{
		Addrs: o.Addrs, MasterName: o.MasterName, DB: o.DB,
		Username: o.Username, Password: o.Password,
		SentinelUsername: o.SentinelUsername, SentinelPassword: o.SentinelPassword,
		PoolSize: o.PoolSize, MinIdleConns: o.MinIdle, MaxActiveConns: o.PoolSize,
		DialTimeout: o.Timeout, ReadTimeout: o.Timeout, WriteTimeout: o.Timeout, PoolTimeout: o.Timeout,
		// Disable per-node command retries. Cluster still handles MOVED and ASK.
		ContextTimeoutEnabled: true, MaxRetries: -1,
	}
	if o.TLS {
		// The SDK's TLS dialer verifies each discovered host independently.
		opts.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	c := &clients{}
	switch o.Mode {
	case "cluster":
		// Explicit construction also supports clusters with just one seed.
		c.primary.client = sdk.NewClusterClient(opts.Cluster())
		if o.ReadFromReplicas {
			opts.ReadOnly = true
			c.readers = []target{{client: sdk.NewClusterClient(opts.Cluster())}}
		}
	case "sentinel":
		c.primary.client = sdk.NewFailoverClient(opts.Failover())
		if o.ReadFromReplicas {
			// The failover cluster client tracks Sentinel's changing replica set.
			opts.ReadOnly = true
			c.readers = []target{{client: sdk.NewFailoverClusterClient(opts.Failover())}}
		}
	case "standalone":
		opts.Addrs = []string{o.Addr}
		c.primary.client = sdk.NewClient(opts.Simple())
		if o.ReadFromReplicas {
			for _, addr := range o.ReplicaAddrs {
				opts.Addrs = []string{addr}
				c.readers = append(c.readers, target{client: sdk.NewClient(opts.Simple())})
			}
		}
	}
	return c
}

// reader rotates static replicas. Dynamic topologies delegate node selection to go-redis.
func (c *clients) reader() *target {
	switch len(c.readers) {
	case 0:
		return &c.primary
	case 1:
		return &c.readers[0]
	default:
		return &c.readers[(c.next.Add(1)-1)%uint64(len(c.readers))]
	}
}

// ping checks the write path. Losing an optional replica must not mark a
// service unready while its primaries are still available.
func (c *clients) ping(ctx context.Context) error {
	if cluster, ok := c.primary.client.(*sdk.ClusterClient); ok {
		var found atomic.Bool
		err := cluster.ForEachMaster(ctx, func(ctx context.Context, node *sdk.Client) error {
			found.Store(true)
			return node.Ping(ctx).Err()
		})
		if err == nil && !found.Load() {
			return errors.New("cluster has no primaries")
		}
		return err
	}
	return c.primary.client.Ping(ctx).Err()
}

// close releases every pool even if an earlier close fails.
func (c *clients) close() error {
	var err error
	for i := range c.readers {
		err = errors.Join(err, c.readers[i].client.Close())
	}
	return errors.Join(err, c.primary.client.Close())
}
