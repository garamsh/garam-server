package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	livechannelpg "github.com/garamsh/garam-server/platform/internal/livechannel/postgres"
	"github.com/garamsh/garam-server/platform/internal/preview"
	previewpg "github.com/garamsh/garam-server/platform/internal/preview/postgres"
)

// TestLiveChannelHolders_ANewerHolderOutlivesTheOlderOnesEnd holds ADR
// 0344 against the schema: a channel opened again replaces its record's
// holder, and the older channel's end leaves the newer holder in place.
func TestLiveChannelHolders_ANewerHolderOutlivesTheOlderOnesEnd(t *testing.T) {
	ctx := context.Background()
	store := livechannelpg.New(pool(t))
	record := grnOf("instance", "livehold").String()

	_, ok, err := store.Holder(ctx, record)
	require.NoError(t, err)
	assert.False(t, ok, "no channel was opened")

	require.NoError(t, store.Hold(ctx, record, "https://10.0.0.1:8445"))
	require.NoError(t, store.Hold(ctx, record, "https://10.0.0.2:8445"))
	require.NoError(t, store.Release(ctx, record, "https://10.0.0.1:8445"))
	relay, ok, err := store.Holder(ctx, record)
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "https://10.0.0.2:8445", relay, "the older channel's end leaves the newer one's holder")

	require.NoError(t, store.Release(ctx, record, "https://10.0.0.2:8445"))
	_, ok, err = store.Holder(ctx, record)
	require.NoError(t, err)
	assert.False(t, ok)

	assert.Error(t, store.Hold(ctx, record, "https://10.0.0.3:8445/path"), "a relay is an origin alone")
}

// TestPreviewSessions_ACodeIsTakenOnceWithinItsMinuteAtItsOneHost holds
// garam root ADR-0343 decision 2 against the schema: a code starts a
// session at the one host it was answered for, once, within its minute;
// the session lasts its hour at that host alone; and a session goes
// with its person.
func TestPreviewSessions_ACodeIsTakenOnceWithinItsMinuteAtItsOneHost(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "previewflow")
	store := previewpg.New(w.pool)
	sessions := preview.NewSessions(store)
	target := preview.Target{Sandbox: "0123456789abcdef0123456789abcdef", Port: 5173}
	other := preview.Target{Sandbox: target.Sandbox, Port: 8080}

	code, err := sessions.Start(ctx, preview.Session{User: w.owner, Org: w.org, Bot: "reviewer", Workspace: "work", Target: target})
	require.NoError(t, err)

	_, _, ok, err := sessions.Redeem(ctx, code, other)
	require.NoError(t, err)
	assert.False(t, ok, "a code is taken only at the host it was answered for")

	token, s, ok, err := sessions.Redeem(ctx, code, target)
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, w.owner, s.User)
	assert.Equal(t, w.org, s.Org)
	assert.Equal(t, "reviewer", s.Bot)
	assert.Equal(t, "work", s.Workspace)
	assert.Equal(t, target, s.Target)
	assert.WithinDuration(t, time.Now().Add(preview.SessionLifetime), s.ExpiresAt, time.Minute)

	_, _, ok, err = sessions.Redeem(ctx, code, target)
	require.NoError(t, err)
	assert.False(t, ok, "a code is taken once")

	found, ok, err := sessions.Find(ctx, token, target)
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, s.User, found.User)
	_, ok, err = sessions.Find(ctx, token, other)
	require.NoError(t, err)
	assert.False(t, ok, "a session opens one host alone")
	_, ok, err = sessions.Find(ctx, code, target)
	require.NoError(t, err)
	assert.False(t, ok, "the code is no session token")

	now := time.Now()
	lapsedCode := []byte("lapsed-code-hash-0000000000000000")
	require.NoError(t, store.Create(ctx, lapsedCode, []byte("lapsed-token-hash-000000000000000"), now.Add(-time.Second),
		preview.Session{User: w.owner, Org: w.org, Bot: "reviewer", Workspace: "work", Target: target, ExpiresAt: now.Add(time.Hour)}))
	_, ok, err = store.Redeem(ctx, lapsedCode, []byte("any-token-hash-00000000000000000"), target, now)
	require.NoError(t, err)
	assert.False(t, ok, "a code past its minute is not taken")

	_, err = w.pool.Exec(ctx, `DELETE FROM users WHERE grn = $1`, w.owner.String())
	require.NoError(t, err)
	_, ok, err = sessions.Find(ctx, token, target)
	require.NoError(t, err)
	assert.False(t, ok, "a session goes with its person")
}
