// Package pglisten hears the Postgres LISTEN/NOTIFY channels of a
// process over one connection of its own, outside the pool. A listener
// holds its connection for as long as the process runs, so one taken
// from the pool is one no request ever has again: enough of them and
// every request waits.
package pglisten

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam/lib/errorx"
)

// Channel is one LISTEN channel and what is done with what is announced
// on it.
type Channel struct {
	// Name is the channel. It is written into the statement as it is, so
	// it is a constant of the caller's and never input.
	Name string
	// Connected is called each time the channel begins to be heard: what
	// was announced while nothing listened is lost. May be nil.
	Connected func()
	// Notified is called with each payload, in the order announced. An
	// error reopens the connection, or is only logged where Aside.
	Notified func(ctx context.Context, payload string) error
	// Wanted, where set, leaves out the payloads of an Aside channel that
	// nothing here waits for, before they take a place in its queue.
	Wanted func(payload string) bool
	// Aside runs Notified on a goroutine of this channel's own, so that
	// one that reads the database delays no other channel.
	Aside bool
}

// How long Listen waits before reopening a connection: short at first,
// because every stream that follows a channel is silent until it
// reconnects, and capped so a database that is down is not retried into
// an outage.
const (
	reconnectMin = 100 * time.Millisecond
	reconnectMax = 30 * time.Second
)

// asideQueue is how many payloads wait for a channel heard aside before
// the connection waits for it.
const asideQueue = 256

// Listen hears every one of channels over one connection opened as pool
// opens its own, and reopens one that is lost, until ctx ends.
func Listen(ctx context.Context, pool *pgxpool.Pool, channels ...Channel) error {
	heard := map[string]func(context.Context, string) error{}
	var asides sync.WaitGroup
	defer asides.Wait()
	ctx, end := context.WithCancel(ctx)
	defer end()
	for _, c := range channels {
		heard[c.Name] = c.Notified
		if c.Aside {
			heard[c.Name] = aside(ctx, &asides, c)
		}
	}
	config := pool.Config().ConnConfig
	delay := reconnectMin
	for {
		connected, err := hear(ctx, config, channels, heard)
		if ctx.Err() != nil {
			return errorx.Wrap(ctx.Err(), "listener: stopped", errorx.KindUnavailable)
		}
		if connected {
			delay = reconnectMin
		}
		slog.WarnContext(ctx, "listener reconnecting",
			slog.String("error", err.Error()), slog.Duration("in", delay))
		select {
		case <-ctx.Done():
			return errorx.Wrap(ctx.Err(), "listener: stopped", errorx.KindUnavailable)
		case <-time.After(delay):
		}
		delay = min(delay*2, reconnectMax)
	}
}

// aside starts the goroutine that handles c and answers what hands it a
// payload.
func aside(ctx context.Context, running *sync.WaitGroup, c Channel) func(context.Context, string) error {
	queue := make(chan string, asideQueue)
	running.Go(func() {
		for {
			select {
			case <-ctx.Done():
				return
			case payload := <-queue:
				if err := c.Notified(ctx, payload); err != nil {
					slog.WarnContext(ctx, "notification not handled",
						slog.String("channel", c.Name), slog.String("error", err.Error()))
				}
			}
		}
	})
	return func(ctx context.Context, payload string) error {
		if c.Wanted != nil && !c.Wanted(payload) {
			return nil
		}
		select {
		case queue <- payload:
		case <-ctx.Done():
		}
		return nil
	}
}

// hear holds one connection for as long as it lasts and reports whether
// every channel was heard on it, which is what tells a database that is
// down from one that dropped a live connection.
func hear(ctx context.Context, config *pgx.ConnConfig, channels []Channel, heard map[string]func(context.Context, string) error) (bool, error) {
	conn, err := pgx.ConnectConfig(ctx, config.Copy())
	if err != nil {
		return false, errorx.Wrap(err, "listener: connect", errorx.KindUnavailable)
	}
	defer func() {
		closing, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		_ = conn.Close(closing)
	}()
	for _, c := range channels {
		if _, err := conn.Exec(ctx, "LISTEN "+c.Name); err != nil {
			return false, errorx.Wrap(err, "listener: listen "+c.Name, errorx.KindUnavailable)
		}
	}
	for _, c := range channels {
		if c.Connected != nil {
			c.Connected()
		}
	}
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return true, errorx.Wrap(err, "listener: wait", errorx.KindUnavailable)
		}
		if handle := heard[n.Channel]; handle != nil {
			if err := handle(ctx, n.Payload); err != nil {
				return true, errorx.Wrap(err, "listener: "+n.Channel, errorx.KindInternal)
			}
		}
	}
}
