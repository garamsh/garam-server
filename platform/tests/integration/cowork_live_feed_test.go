package integration_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
)

const liveFeedAppName = "garam-live-feed-integration"

// liveWorld is a page an editor's process keeps updates of and a second
// process whose streams follow it, on one database.
type liveWorld struct {
	w      registrationWorld
	engine document.Engine
	store  *documentpg.Store
	feed   *documentpg.Feed
	page   document.Node
}

// newLiveWorld makes a page and a feed on its own pool, as another
// garam-server process holds, listening before it returns.
func newLiveWorld(t *testing.T, name string) liveWorld {
	t.Helper()
	ctx := context.Background()
	w := newRegistrationWorld(t, name)
	engine := yjsEngine(t)
	store := documentpg.New(w.pool, engine, spaceKeys(t))
	page, err := store.CreateNode(ctx, w.org, w.owner.String(), document.NodeDraft{Title: "Plan", Kind: document.NodePage, Body: text("one\n\ntwo\n")})
	require.NoError(t, err)

	other := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) {
		cfg.ConnConfig.RuntimeParams["application_name"] = liveFeedAppName
	})
	feed := documentpg.NewFeed(other, spaceKeys(t))
	// Stopping the feed is registered after the pool is, so it runs
	// first and releases the connection the pool waits for on close.
	received, stopFeed := context.WithCancel(ctx)
	done := make(chan struct{})
	t.Cleanup(func() { stopFeed(); <-done })
	go func() { defer close(done); _ = feed.Receive(received) }()
	requireListenerSessions(t, w.pool, liveFeedAppName, documentpg.LiveChannel, 1)
	return liveWorld{w: w, engine: engine, store: store, feed: feed, page: page}
}

// editor joins the page as an editor does and answers its open copy.
func (l liveWorld) editor(t *testing.T) document.LiveDoc {
	t.Helper()
	joined, err := l.store.JoinLive(context.Background(), l.w.org, l.page.ID)
	require.NoError(t, err)
	doc, err := l.engine.Open(joined.Update)
	require.NoError(t, err)
	t.Cleanup(doc.Close)
	return doc
}

func next(t *testing.T, events <-chan document.LiveEvent) document.LiveEvent {
	t.Helper()
	select {
	case e := <-events:
		return e
	case <-time.After(10 * time.Second):
		require.FailNow(t, "no update reached the stream")
		return document.LiveEvent{}
	}
}

// TestCoworkLiveFeed_TwoEditorsOfOneParagraphAreBothKeptAndReachTheOtherProcessesStream
// holds that two editors who join the same page and each edit the same
// paragraph at once are both kept once their updates are pushed, and
// that a stream open in another process receives each update with its
// revision.
func TestCoworkLiveFeed_TwoEditorsOfOneParagraphAreBothKeptAndReachTheOtherProcessesStream(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "livetwo")
	events, stop := l.feed.Follow(ctx, l.page.ID)
	defer stop()
	ada, bob := l.w.owner.String(), l.w.sender.String()
	adaDoc, bobDoc := l.editor(t), l.editor(t)

	fromAda, err := adaDoc.Edit([]document.Op{{Retain: 3}, {Insert: " by Ada"}})
	require.NoError(t, err)
	fromBob, err := bobDoc.Edit([]document.Op{{Retain: 3}, {Insert: " by Bob"}})
	require.NoError(t, err)

	pushed, err := l.store.PushLive(ctx, l.w.org, ada, l.page.ID, fromAda)
	require.NoError(t, err)
	assert.Equal(t, int64(1), pushed.Revision)
	pushed, err = l.store.PushLive(ctx, l.w.org, bob, l.page.ID, fromBob)
	require.NoError(t, err)
	assert.Equal(t, int64(2), pushed.Revision)
	assert.Contains(t, pushed.Node.Body, "by Ada")
	assert.Contains(t, pushed.Node.Body, "by Bob")

	first, second := next(t, events), next(t, events)
	assert.Equal(t, int64(1), first.Revision)
	assert.Equal(t, fromAda, first.Update)
	assert.Equal(t, int64(2), second.Revision)
	assert.Equal(t, fromBob, second.Update)
}

// TestCoworkLiveFeed_AStreamThatWasCutReceivesWhatItMissedByCatchUp holds
// that an editor whose stream ended while others kept updates asks for
// what it lacks by its state vector, and then follows again from there.
func TestCoworkLiveFeed_AStreamThatWasCutReceivesWhatItMissedByCatchUp(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "livecut")
	ada, bob := l.w.owner.String(), l.w.sender.String()
	adaDoc, bobDoc := l.editor(t), l.editor(t)

	events, stop := l.feed.Follow(ctx, l.page.ID)
	live, err := bobDoc.Edit([]document.Op{{Insert: "A "}})
	require.NoError(t, err)
	_, err = l.store.PushLive(ctx, l.w.org, bob, l.page.ID, live)
	require.NoError(t, err)
	require.Equal(t, int64(1), next(t, events).Revision)
	stop()

	missed1, err := adaDoc.Edit([]document.Op{{Retain: 9}, {Insert: "three\n"}})
	require.NoError(t, err)
	_, err = l.store.PushLive(ctx, l.w.org, ada, l.page.ID, missed1)
	require.NoError(t, err)
	missed2, err := adaDoc.Edit([]document.Op{{Retain: 15}, {Insert: "four\n"}})
	require.NoError(t, err)
	_, err = l.store.PushLive(ctx, l.w.org, ada, l.page.ID, missed2)
	require.NoError(t, err)

	vector, err := bobDoc.StateVector()
	require.NoError(t, err)
	since, err := l.store.LiveSince(ctx, l.w.org, l.page.ID, vector)
	require.NoError(t, err)
	assert.Equal(t, int64(3), since.Revision)
	require.NoError(t, bobDoc.Apply(since.Update))
	got, err := bobDoc.Text()
	require.NoError(t, err)
	assert.Contains(t, got, "three")
	assert.Contains(t, got, "four")
	assert.Contains(t, got, "A ", "what the editor sent itself is kept")

	events, stop = l.feed.Follow(ctx, l.page.ID)
	defer stop()
	more, err := adaDoc.Edit([]document.Op{{Retain: 20}, {Insert: "five\n"}})
	require.NoError(t, err)
	_, err = l.store.PushLive(ctx, l.w.org, ada, l.page.ID, more)
	require.NoError(t, err)
	assert.Equal(t, int64(4), next(t, events).Revision, "the stream follows on from the revision caught up to")
}

// TestCoworkLiveFeed_ABotsWholeTextWriteSendsOneUpdateToAnOpenStream holds
// that a bot that writes a page's whole body reaches the streams open on
// it as one update, in another process than the one that wrote it.
func TestCoworkLiveFeed_ABotsWholeTextWriteSendsOneUpdateToAnOpenStream(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "livebot")
	doc := l.editor(t) // gives the page Yjs state, as an open editor does
	events, stop := l.feed.Follow(ctx, l.page.ID)
	defer stop()

	changed, err := l.store.ChangeNode(ctx, l.w.org, l.w.sender.String(), l.page.ID,
		document.NodeChange{Body: text("ONE\n\ntwo\n\nthree\n"), Version: l.page.Version})
	require.NoError(t, err)

	got := next(t, events)
	assert.Equal(t, int64(1), got.Revision)
	require.NoError(t, doc.Apply(got.Update))
	body, err := doc.Text()
	require.NoError(t, err)
	assert.Equal(t, changed.Body, body)
	select {
	case extra := <-events:
		assert.Failf(t, "a second update arrived", "revision %d", extra.Revision)
	case <-time.After(500 * time.Millisecond):
	}
}
