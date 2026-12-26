package integration_test

import (
	"bytes"
	"context"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/ca"
	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
)

const caretFeedAppName = "garam-caret-feed-integration"

// TestCoworkCursorFeed_APlaceReachesAnotherProcessSealedAndFiveASecond
// holds that a place announced by one process reaches a stream of
// another without its name on the channel in the clear, and that a
// process hands its followers five a second of one connection.
func TestCoworkCursorFeed_APlaceReachesAnotherProcessSealedAndFiveASecond(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "caretfeed")
	sealer, err := ca.NewAESGCMSealer(bytes.Repeat([]byte{7}, ca.KeySize))
	require.NoError(t, err)

	heard, err := l.w.pool.Acquire(ctx)
	require.NoError(t, err)
	defer heard.Release()
	_, err = heard.Exec(ctx, "LISTEN "+documentpg.LiveChannel)
	require.NoError(t, err)

	receiver := documentpg.NewFeed(connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) {
		cfg.ConnConfig.RuntimeParams["application_name"] = caretFeedAppName
	}), spaceKeys(t)).WithCursorSealer(sealer)
	received, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	t.Cleanup(func() { stop(); <-done })
	go func() { defer close(done); _ = receiver.Receive(received) }()
	requireListenerSessions(t, l.w.pool, caretFeedAppName, documentpg.LiveChannel, 1)
	events, unfollow := receiver.Follow(ctx, l.page.ID)
	defer unfollow()

	sender := documentpg.NewFeed(l.w.pool, spaceKeys(t)).WithCursorSealer(sealer)
	mine := document.Caret{Connection: "one", Person: "grn:root/iam/user/kim", Name: "Kim Seoyeon", Color: 3, At: []byte("here")}
	require.NoError(t, sender.AnnounceCaret(ctx, l.page.ID, mine))

	got := next(t, events)
	require.NotNil(t, got.Caret)
	assert.Equal(t, mine, *got.Caret)
	waiting, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	raw, err := heard.Conn().WaitForNotification(waiting)
	require.NoError(t, err)
	assert.NotContains(t, raw.Payload, "Seoyeon", "the channel carries the place sealed")

	for range 9 {
		require.NoError(t, sender.AnnounceCaret(ctx, l.page.ID, mine))
	}
	// Another connection's, sent after them, marks that they have all
	// been told.
	require.NoError(t, sender.AnnounceCaret(ctx, l.page.ID, document.Caret{Connection: "two"}))
	passed := 1
	for e := next(t, events); e.Caret.Connection != "two"; e = next(t, events) {
		passed++
	}
	assert.Equal(t, 5, passed)
}

// TestCoworkCursorFeed_AFollowerThatIsBehindLosesPlacesBeforeUpdates
// holds that places fill half of what a follower holds unread at most,
// so an update still finds room.
func TestCoworkCursorFeed_AFollowerThatIsBehindLosesPlacesBeforeUpdates(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "caretbehind")
	sealer, err := ca.NewAESGCMSealer(bytes.Repeat([]byte{7}, ca.KeySize))
	require.NoError(t, err)
	l.feed.WithCursorSealer(sealer)
	events, unfollow := l.feed.Follow(ctx, l.page.ID)
	defer unfollow()

	for i := range 50 {
		require.NoError(t, l.feed.AnnounceCaret(ctx, l.page.ID, document.Caret{Connection: strconv.Itoa(i)}))
	}
	doc := l.editor(t)
	update, err := doc.Edit([]document.Op{{Insert: "more\n"}})
	require.NoError(t, err)
	_, err = l.store.PushLive(ctx, l.w.org, l.w.owner.String(), l.page.ID, update)
	require.NoError(t, err)

	require.Eventually(t, func() bool { return len(events) == 33 }, 10*time.Second, 10*time.Millisecond)
	for range 32 {
		require.NotNil(t, next(t, events).Caret)
	}
	assert.NotNil(t, next(t, events).Update)
}
