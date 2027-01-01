package integration_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/chat"
	chatpg "github.com/garamsh/garam-server/platform/internal/chat/postgres"
	"github.com/garamsh/garam-server/platform/internal/message"
	messagepg "github.com/garamsh/garam-server/platform/internal/message/postgres"
	"github.com/garamsh/garam-server/platform/internal/pglisten"
	"github.com/garamsh/garam/lib/grn"
)

const (
	// wakeWait is far past what an announcement takes, and noInterval an
	// interval no poll here lives to read again at: a claim was woken.
	wakeWait   = 20 * time.Second
	noInterval = time.Hour
)

// another is a process of its own: a pool of its own, which hears
// channels over a connection of its own.
func another(t *testing.T, channels ...pglisten.Channel) *pgxpool.Pool {
	t.Helper()
	p := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), nil)
	ready := make(chan struct{}, 8)
	for i, c := range channels {
		connected := c.Connected
		channels[i].Connected = func() {
			connected()
			ready <- struct{}{}
		}
	}
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		_ = pglisten.Listen(ctx, p, channels...)
	}()
	t.Cleanup(func() { stop(); <-ended })
	for range channels {
		<-ready
	}
	return p
}

// waits starts poll and answers what it answers, once it has read an
// empty queue: what comes after comes while it waits.
func waits[T any](t *testing.T, poll func() (T, error)) func() T {
	t.Helper()
	type answer struct {
		got T
		err error
	}
	answered := make(chan answer, 1)
	go func() {
		got, err := poll()
		answered <- answer{got, err}
	}()
	select {
	case a := <-answered:
		require.Fail(t, "answered an empty queue at once", "%+v", a)
	case <-time.After(300 * time.Millisecond):
	}
	return func() T {
		t.Helper()
		began := time.Now()
		a := <-answered
		require.NoError(t, a.err)
		assert.Less(t, time.Since(began), wakeWait/2, "the poll found it by itself")
		return a.got
	}
}

// mailboxPoll is a poll of to's mailbox as the process over p with wakes
// makes it for holder.
func mailboxPoll(t *testing.T, p *pgxpool.Pool, wakes *bot.Wakes, to grn.GRN, holder string, interval time.Duration) func() (string, error) {
	t.Helper()
	s, err := message.NewService(messagepg.New(p, keySpace(t, p)), message.Config{Wakes: wakes, Wait: wakeWait, PollInterval: interval})
	require.NoError(t, err)
	return func() (string, error) {
		c, _, err := s.Poll(context.Background(), to, to, holder, nil, unsigned{})
		if err != nil {
			return "", err
		}
		return c.Message.Body, nil
	}
}

// TestWaking_AMessageReachesAPollOfAnotherProcess has one process write
// what makes a message ready and another hold the poll, which reads
// again at no interval.
func TestWaking_AMessageReachesAPollOfAnotherProcess(t *testing.T) {
	ctx := context.Background()
	p := acmePool(t)
	store := messagepg.New(p, keySpace(t, p))
	to, from := grnOf("bot", "waiting"), grnOf("user", "ada")
	say := func(key string) *message.Message {
		m, err := message.New(to, from, key, key)
		require.NoError(t, err)
		return m
	}
	wakes := bot.NewWakes()
	elsewhere := another(t, messagepg.Listening(wakes))
	poll := mailboxPoll(t, elsewhere, wakes, to, "key-1", noInterval)
	done := func() {
		execSQL(t, p, `UPDATE messages SET completed_at = now(), body = NULL, body_sealed = NULL, key_version = 0`)
	}

	got := waits(t, poll)
	_, err := store.Enqueue(ctx, say("stored"), nil)
	require.NoError(t, err)
	assert.Equal(t, "stored", got())
	done()

	got = waits(t, poll)
	_, err = store.EnqueueWithinBudget(ctx, say("submitted"), time.Now().Add(-time.Second), nil)
	require.NoError(t, err)
	assert.Equal(t, "submitted", got())
	done()

	// Two that another process was handed and gives back.
	for _, key := range []string{"given back", "given back too"} {
		_, err = store.Enqueue(ctx, say(key), nil)
		require.NoError(t, err)
		_, err = store.ClaimHeld(ctx, to, "key-2", time.Hour, message.DefaultAttempts, nil)
		require.NoError(t, err)
	}
	got = waits(t, poll)
	require.NoError(t, store.Release(ctx, to, "key-2"))
	assert.Equal(t, "given back", got())
}

// TestWaking_ATurnReachesAPollOfAnotherProcess is the same for a bot's
// chat.
func TestWaking_ATurnReachesAPollOfAnotherProcess(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "waking")
	to := placeClusterBot(t, w, "decl-waking-pong")
	store := chatpg.New(w.pool, keySpace(t, w.pool))
	arrivals := bot.NewWakes()
	elsewhere := another(t, chatpg.ArrivalsListening(arrivals))
	there := chatpg.New(elsewhere, keySpace(t, elsewhere)).WithArrivals(arrivals)
	cursor := ""
	poll := func() (chat.Turn, error) {
		return chat.PollTurn(ctx, there, to, "key-1", cursor, wakeWait, noInterval, admitAll)
	}
	say := func(body string) {
		_, err := store.Post(ctx, w.org, w.owner.String(), false, chat.Draft{To: to.String(), Body: body})
		require.NoError(t, err)
	}

	got := waits(t, poll)
	say("posted")
	turn := got()
	assert.Equal(t, "posted", turn.Body)
	require.NoError(t, store.CompleteTurn(ctx, to, turn.Cursor))

	say("released")
	_, err := store.ClaimTurn(ctx, to, "key-2")
	require.NoError(t, err)
	got = waits(t, poll)
	require.NoError(t, store.ReleaseTurns(ctx, to, "key-2"))
	turn = got()
	assert.Equal(t, "released", turn.Body)
	require.NoError(t, store.CompleteTurn(ctx, to, turn.Cursor))

	say("unclaimed")
	other, err := store.ClaimTurn(ctx, to, "key-2")
	require.NoError(t, err)
	got = waits(t, poll)
	require.NoError(t, store.UnclaimTurn(ctx, to, other.Cursor))
	assert.Equal(t, "unclaimed", got().Body)
}

// TestWaking_WhatNobodyAnnouncesIsFoundByReadingAgain has a lease run
// out, and a message stored that no process hears of.
func TestWaking_WhatNobodyAnnouncesIsFoundByReadingAgain(t *testing.T) {
	ctx := context.Background()
	p := acmePool(t)
	store := messagepg.New(p, keySpace(t, p))
	to := grnOf("bot", "waiting")
	m, err := message.New(to, grnOf("user", "ada"), "key", "once more")
	require.NoError(t, err)

	poll := mailboxPoll(t, p, bot.NewWakes(), to, "key-1", time.Second)
	got := waits(t, poll)
	_, err = store.Enqueue(ctx, m, nil)
	require.NoError(t, err)
	assert.Equal(t, "once more", got(), "unheard")

	require.NoError(t, store.Release(ctx, to, "key-1"))
	_, err = store.ClaimHeld(ctx, to, "key-2", 1500*time.Millisecond, message.DefaultAttempts, nil)
	require.NoError(t, err)
	assert.Equal(t, "once more", waits(t, poll)(), "its lease ran out")
}

// TestWaking_ALostConnectionHasEveryPollReadAgain drops the listener's
// connection as it is told of a message and of a turn: the polls, which
// read again at no interval, find both once it is back.
func TestWaking_ALostConnectionHasEveryPollReadAgain(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "wakinglost")
	lost := func(c pglisten.Channel) pglisten.Channel {
		c.Notified = func(context.Context, string) error { return errors.New("the connection is lost") }
		return c
	}
	to := placeClusterBot(t, w, "decl-wakinglost-pong")
	wakes, arrivals := bot.NewWakes(), bot.NewWakes()
	p := another(t, lost(messagepg.Listening(wakes)), lost(chatpg.ArrivalsListening(arrivals)))

	got := waits(t, mailboxPoll(t, p, wakes, to, "key-1", noInterval))
	m, err := message.New(to, w.owner, "key", "a message")
	require.NoError(t, err)
	_, err = messagepg.New(w.pool, keySpace(t, w.pool)).Enqueue(ctx, m, nil)
	require.NoError(t, err)
	assert.Equal(t, "a message", got())

	store := chatpg.New(p, keySpace(t, p)).WithArrivals(arrivals)
	turn := waits(t, func() (chat.Turn, error) {
		return chat.PollTurn(ctx, store, to, "key-1", "", wakeWait, noInterval, admitAll)
	})
	_, err = store.Post(ctx, w.org, w.owner.String(), false, chat.Draft{To: to.String(), Body: "a turn"})
	require.NoError(t, err)
	assert.Equal(t, "a turn", turn().Body)
}
