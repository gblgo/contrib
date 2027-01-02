// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package rocketmq

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

type recoveringConsumer struct {
	calls, closed int
	acks          atomic.Int32
}

func (c *recoveringConsumer) receive(ctx context.Context, _ time.Duration) (*delivery, error) {
	c.calls++
	switch c.calls {
	case 1:
		panic("temporary receive failure")
	case 2:
		return &delivery{
			Metadata: Metadata{Topic: "orders"},
			body:     []byte("42"),
			ack: func(context.Context) error {
				c.acks.Add(1)
				return nil
			},
		}, nil
	default:
		<-ctx.Done()
		return nil, ctx.Err()
	}
}

func (c *recoveringConsumer) close() error {
	c.closed++
	return nil
}

func TestWorkerRecoversReceiveFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		broker := new(recoveringConsumer)
		o := defaults()
		o.Endpoint = "localhost:1"
		o.Group = "test"
		o.Workers = 1
		calls := 0
		handlers := map[string]handler{"orders": func(ctx context.Context, b []byte) error {
			if string(b) != "42" {
				t.Errorf("message=%q", b)
			}
			calls++
			return nil
		}}
		c, err := component(o, handlers, func(options, []string) (producer, consumer, error) { return nil, broker, nil })
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := c.Ready(t.Context(), nil); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if c.Check(t.Context()) == nil || broker.acks.Load() != 0 {
			t.Error("unexpected success after receive failure")
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if err := c.Check(t.Context()); err != nil || broker.acks.Load() != 1 || calls != 1 {
			t.Errorf("recovery: calls=%d acks=%d err=%v", calls, broker.acks.Load(), err)
		}
		if err := c.Stopping(t.Context()); err != nil {
			t.Error(err)
		}
		for range 2 {
			if err := c.Close(t.Context()); err != nil {
				t.Error(err)
			}
		}
		if broker.closed != 1 {
			t.Errorf("closed %d times", broker.closed)
		}
	})
}

type localSender struct {
	closed, sent int
	body         string
}

func (p *localSender) send(_ context.Context, topic, key string, data []byte) error {
	p.sent++
	p.body = topic + "/" + key + "/" + string(data)
	return nil
}
func (p *localSender) close() error { p.closed++; return nil }

func TestProducerLifetime(t *testing.T) {
	o := defaults()
	o.Topics = []string{"orders"}
	o.Endpoint = "localhost:1"
	p := new(localSender)
	c, err := component(o, nil, func(options, []string) (producer, consumer, error) { return p, nil, nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer c.Close(t.Context())
	if err := Send("orders", "id", 42); err != nil || p.body != "orders/id/42" {
		t.Fatal(p.body, err)
	}
	if err := Send("stock", "id", 1); !errors.Is(err, ErrTopic) {
		t.Error(err)
	}
	if err := Send("orders", "bad key", 1); err == nil {
		t.Error("invalid message key accepted")
	}
	if err := Send("orders", "id", make(chan int)); err == nil {
		t.Error("invalid payload accepted")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := SendContext(ctx, "orders", "id", 42); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	if err := c.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := Send("orders", "id", 1); !errors.Is(err, ErrUnavailable) || p.sent != 1 || p.closed != 1 {
		t.Error("send after closure", err)
	}
}

func TestConsumerOptionValidation(t *testing.T) {
	handlers := map[string]handler{"orders": func(context.Context, []byte) error { return nil }}
	for _, change := range []func(*options){
		func(o *options) { o.Endpoints = []string{"proxy:1"} },
		func(o *options) { o.Endpoint = "proxy:0" },
		func(o *options) { o.Endpoint = ""; o.Endpoints = []string{"proxy:1", "PROXY:01"} },
		func(o *options) { o.Workers = 0 },
		func(o *options) { o.Group = "" },
		func(o *options) { o.Topics = []string{"a", "a"} },
		func(o *options) { o.InvisibleDuration = o.Timeout + o.HandlerTimeout },
		func(o *options) { o.SecretKey = "unused" },
	} {
		o := defaults()
		o.Endpoint = "proxy:1"
		o.Group = "test"
		change(&o)
		if o.validate(handlers) == nil {
			t.Error("accepted invalid options")
		}
	}
}
