// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package rocketmq

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	rmq "github.com/apache/rocketmq-clients/golang/v5"
	"github.com/apache/rocketmq-clients/golang/v5/credentials"
	v2 "github.com/apache/rocketmq-clients/golang/v5/protocol/v2"
	"github.com/gblgo/gbl/boot/sdklog"
)

type publisher struct{ rmq.Producer }
type subscriber struct{ rmq.SimpleConsumer }

func openSDK(o options, topics []string) (producer, consumer, error) {
	// One SDK target lets both clients use the native resolver. Never fan
	// out a send or replay an ambiguous publish against the next proxy.
	proxies := o.proxies()
	base := rmq.Config{Endpoint: strings.Join(proxies, ";"), NameSpace: o.Namespace}
	sdklog.Logger("rocketmq").Infof("Configured %d RocketMQ proxy endpoint(s)", len(proxies))
	if o.AccessKey != "" {
		base.Credentials = &credentials.SessionCredentials{AccessKey: o.AccessKey, AccessSecret: o.SecretKey}
	}
	var sender producer
	if len(o.Topics) > 0 {
		cfg := base
		p, err := rmq.NewProducer(&cfg, rmq.WithTopics(o.Topics...), rmq.WithMaxAttempts(1))
		if err != nil {
			return nil, nil, err
		}
		// Both SDK Start methods roll back their own failed startup.
		if err = p.Start(); err != nil {
			return nil, nil, fmt.Errorf("rocketmq: start producer: %w", err)
		}
		sender = publisher{p}
	}
	if len(topics) == 0 {
		return sender, nil, nil
	}
	cfg := base
	cfg.ConsumerGroup = o.Group
	filters := make(map[string]*rmq.FilterExpression, len(topics))
	for _, topic := range topics {
		filters[topic] = rmq.SUB_ALL
	}
	c, err := rmq.NewSimpleConsumer(&cfg, rmq.WithSimpleSubscriptionExpressions(filters), rmq.WithSimpleAwaitDuration(5*time.Second))
	if err != nil {
		return sender, nil, err
	}
	if err = c.Start(); err != nil {
		return sender, nil, fmt.Errorf("rocketmq: start consumer: %w", err)
	}
	return sender, subscriber{c}, nil
}

func (p publisher) send(ctx context.Context, topic, key string, body []byte) error {
	msg := &rmq.Message{Topic: topic, Body: body}
	msg.SetKeys(key)
	receipts, err := p.Send(ctx, msg)
	if err != nil {
		return fmt.Errorf("rocketmq: send %s: %w", topic, err)
	}
	if len(receipts) == 0 {
		return errors.New("rocketmq: missing send receipt")
	}
	return nil
}

func (c subscriber) receive(ctx context.Context, invisible time.Duration) (*delivery, error) {
	// Fetch one message per worker so queued messages cannot lose their
	// invisibility interval while another delivery is being processed.
	messages, err := c.Receive(ctx, 1, invisible)
	if err != nil {
		var status *rmq.ErrRpcStatus
		if errors.As(err, &status) && status.GetCode() == int32(v2.Code_MESSAGE_NOT_FOUND) {
			return nil, nil
		}
		return nil, err
	}
	if len(messages) == 0 {
		return nil, nil
	}
	m := messages[0]
	return &delivery{
		Metadata: Metadata{Id: m.GetMessageId(), Topic: m.GetTopic(), Keys: slices.Clone(m.GetKeys()), Attempt: m.GetDeliveryAttempt()},
		body:     m.GetBody(),
		ack:      func(ctx context.Context) error { return c.Ack(ctx, m) },
	}, nil
}
func (p publisher) close() error  { return p.GracefulStop() }
func (c subscriber) close() error { return c.GracefulStop() }
