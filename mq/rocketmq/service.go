// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package rocketmq

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gblgo/gbl"
	"github.com/gblgo/gbl/boot"
	"github.com/gblgo/gbl/requestscope"
)

type producer interface {
	send(context.Context, string, string, []byte) error
	close() error
}

type delivery struct {
	Metadata
	body []byte
	ack  func(context.Context) error
}

type consumer interface {
	receive(context.Context, time.Duration) (*delivery, error)
	close() error
}

type opener func(options, []string) (producer, consumer, error)

type service struct {
	opts     options
	handlers map[string]handler
	topics   map[string]bool
	producer producer
	consumer consumer

	mu                   sync.Mutex
	closing              bool
	sends                sync.WaitGroup
	stopPoll, cancelWork context.CancelFunc
	drained              chan struct{}
	unhealthy            atomic.Bool
	closeOnce            sync.Once
	closed               chan struct{}
	closeErr             error
}

func component(o options, handlers map[string]handler, open opener) (boot.Component, error) {
	if err := o.validate(handlers); err != nil {
		return boot.Component{}, err
	}
	s := &service{opts: o, handlers: handlers, topics: make(map[string]bool), closed: make(chan struct{})}
	for _, t := range o.Topics {
		s.topics[t] = true
	}
	return boot.Component{
		RequestContext: len(o.Topics) > 0,
		Start:          func(ctx context.Context) error { return s.start(ctx, open) },
		Ready:          s.ready,
		Stopping:       s.stop,
		Close:          s.close,
		Check: func(ctx context.Context) error {
			if s.unhealthy.Load() {
				return errors.New("rocketmq: receiving messages failed")
			}
			return ctx.Err()
		},
	}, nil
}

// SDK Start has no context. Transfer ownership only after both clients have
// started. A canceled startup leaves cleanup with the opener goroutine.
func (s *service) start(ctx context.Context, open opener) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, s.opts.Timeout)
	defer cancel()
	type result struct {
		p   producer
		c   consumer
		err error
	}
	opened := make(chan result)
	go func() {
		var x result
		completed := false
		defer func() {
			if !completed {
				_ = recover()
				x.err = errors.New("rocketmq: SDK startup panicked")
			}
			select {
			case opened <- x:
			case <-ctx.Done():
				_ = release(x.p, x.c)
			}
		}()
		x.p, x.c, x.err = open(s.opts, slices.Sorted(maps.Keys(s.handlers)))
		completed = true
	}()
	select {
	case <-ctx.Done():
		return fmt.Errorf("rocketmq: startup: %w", ctx.Err())
	case x := <-opened:
		s.producer, s.consumer = x.p, x.c
		if x.err != nil {
			return x.err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if s.producer != nil && !active.CompareAndSwap(nil, s) {
			return errors.New("rocketmq: producer already running")
		}
		// Report only the active roles and counts. Proxy URLs and credentials stay private.
		gbl.Info("RocketMQ adapter started", "component", "mq.rocketmq",
			"producer", s.producer != nil, "consumer", s.consumer != nil,
			"subscriptions", len(s.handlers))
		return nil
	}
}

func (s *service) beginSend() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return false
	}
	s.sends.Add(1)
	return true
}

func (s *service) ready(ctx context.Context, _ net.Addr) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.consumer == nil {
		return nil
	}
	poll, stop := context.WithCancel(context.Background())
	work, cancel := context.WithCancel(context.Background())
	s.stopPoll, s.cancelWork = stop, cancel
	s.drained = make(chan struct{})
	var wg sync.WaitGroup
	for range s.opts.Workers {
		wg.Go(func() { s.run(poll, work) })
	}
	go func() { wg.Wait(); close(s.drained) }()
	return nil
}

// Stop polling before drain. Existing handlers may finish and acknowledge.
// The producer remains available to handlers until the HTTP server drains.
func (s *service) stop(ctx context.Context) error {
	if s.stopPoll == nil {
		return nil
	}
	s.stopPoll()
	select {
	case <-s.drained:
		return nil
	case <-ctx.Done():
		s.cancelWork()
		return ctx.Err()
	}
}

func release(p producer, c consumer) error {
	var err error
	if c != nil {
		err = closeSDK("consumer", c.close)
	}
	if p != nil {
		err = errors.Join(err, closeSDK("producer", p.close))
	}
	return err
}

// Both normal and late startup cleanup run outside Boot's panic boundary.
// Isolate each close so the other half of a shared service is still released.
func closeSDK(name string, close func() error) (err error) {
	completed := false
	defer func() {
		if !completed {
			_ = recover()
			err = fmt.Errorf("rocketmq: %s close panicked", name)
		}
	}()
	err = close()
	completed = true
	return err
}

func (s *service) close(ctx context.Context) error {
	s.closeOnce.Do(func() {
		active.CompareAndSwap(s, nil)
		s.mu.Lock()
		s.closing = true
		s.mu.Unlock()
		if s.stopPoll != nil {
			s.stopPoll()
			s.cancelWork()
		}
		go func() {
			defer close(s.closed)
			if s.drained != nil {
				<-s.drained
			}
			s.sends.Wait()
			s.closeErr = release(s.producer, s.consumer)
		}()
	})
	select {
	case <-s.closed:
		return s.closeErr
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Receive runs on a worker outside Boot's lifecycle recovery. Route SDK
// panics through the same backoff and health checks as transport errors.
func (s *service) receive(ctx context.Context) (msg *delivery, err error) {
	completed := false
	defer func() {
		if !completed {
			_ = recover()
			msg = nil
			err = errors.New("rocketmq: SDK receive panicked")
		}
	}()
	msg, err = s.consumer.receive(ctx, s.opts.InvisibleDuration)
	completed = true
	return msg, err
}

func (s *service) run(poll, work context.Context) {
	delay := 100 * time.Millisecond
	for poll.Err() == nil {
		msg, err := s.receive(poll)
		if poll.Err() != nil {
			return
		}
		if err != nil {
			if !s.unhealthy.Swap(true) {
				gbl.Warn("rocketmq: receive failed, backing off", "group", s.opts.Group, "error", err)
			}
			timer := time.NewTimer(delay)
			select {
			case <-poll.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			delay = min(2*delay, 5*time.Second)
			continue
		}
		s.unhealthy.Store(false)
		delay = 100 * time.Millisecond
		if msg == nil {
			continue
		}
		if err := s.process(work, msg); err != nil {
			gbl.Warn("rocketmq: delivery unconfirmed", "topic", msg.Topic, "id", msg.Id, "attempt", msg.Attempt, "error", err)
		}
	}
}

// An expired handler must never ACK, even if it ignored ctx and returned nil.
// The broker owns redelivery. No local republish or early acknowledgment.
func (s *service) process(work context.Context, m *delivery) (err error) {
	completed := false
	defer func() {
		if !completed {
			_ = recover()
			err = errors.New("rocketmq: consumer panicked")
		}
	}()
	err = s.handleDelivery(work, m)
	completed = true
	return err
}

func (s *service) handleDelivery(work context.Context, m *delivery) error {
	h := s.handlers[m.Topic]
	if h == nil {
		return errors.New("rocketmq: unexpected topic")
	}
	ctx, cancel := context.WithTimeout(context.WithValue(work, metadataKey{}, m.Metadata), s.opts.HandlerTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return err
	}
	// Inherit the delivery deadline and metadata only during synchronous
	// work. The ACK has a separate timeout and must not inherit handler state.
	var err error
	requestscope.Snapshot{}.RunRequest(func() context.Context { return ctx }, func() { err = h(ctx, m.body) })
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	ack, done := context.WithTimeout(work, s.opts.Timeout)
	defer done()
	return m.ack(ack)
}
