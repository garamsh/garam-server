package integration_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// mintedIn records a token for the fixture's bot, minted by its
// controller through the store, and answers it.
func (f fence) mintedIn(t *testing.T) *bot.AccessToken {
	t.Helper()
	return f.mintedFor(t, nil)
}

// mintedFor is mintedIn for audience: garam's where it is nil.
func (f fence) mintedFor(t *testing.T, audience *grn.GRN) *bot.AccessToken {
	t.Helper()
	var b [32]byte
	_, err := rand.Read(b[:])
	require.NoError(t, err)
	now := time.Now()
	token := &bot.AccessToken{Value: bot.AccessTokenPrefix + hex.EncodeToString(b[:]), Bot: f.bot,
		Audience: audience, IssuedAt: now.Add(-time.Minute), ExpiresAt: now.Add(time.Hour)}
	require.NoError(t, f.bots.MintAccessToken(context.Background(), f.controller, token))
	return token
}

// presented is the credential the execution fence is handed for a
// token: its serial and dates, as the listener answers them.
func presented(token *bot.AccessToken) bot.Credential {
	return bot.Credential{Serial: token.Serial(), NotBefore: token.IssuedAt, NotAfter: token.ExpiresAt}
}

// TestBotAccessToken_TheFenceRefusesAReassignedTokenOnItsOwn calls the
// execution fence (ADR-0080) directly, as a protected write does inside
// its own transaction, with no listener read before it — the case of a
// reassignment that commits between the listener's resolve and the
// write. The token is admitted before the reassignment and fenced
// after it. The bot is reassigned to the controller already holding
// it, which raises the epoch and moves nothing else, and activated
// again; a token minted at the new epoch is admitted under that
// activation, so what fences the first is the epoch it was minted at
// and not the reassignment fencing everything.
func TestBotAccessToken_TheFenceRefusesAReassignedTokenOnItsOwn(t *testing.T) {
	ctx := context.Background()
	f, ended := newLineageFence(t)
	token := f.mintedIn(t)
	a1, t1 := f.activate(t, "r1", generation(1), &ended, f.valid(t, "1"))
	require.Equal(t, bot.AdmissionAdmitted, f.admit(t, &t1, presented(token)))

	_, err := f.bots.Assign(ctx, f.bot, f.controller)
	require.NoError(t, err)
	_, t2 := f.activate(t, "r2", generation(2), &a1.ID, f.valid(t, "2"))

	assert.Equal(t, bot.AdmissionCredentialFenced, f.admit(t, &t2, presented(token)),
		"the fence refuses a token minted at the earlier assignment")
	assert.Equal(t, bot.AdmissionAdmitted, f.admit(t, &t2, presented(f.mintedIn(t))),
		"control: a token minted at the current assignment is admitted")
}

// TestBotAccessToken_ARecoveryFencesTheTokensOfTheLineageItReplaces is
// ADR-0078's recovery reaching a token: one minted in the lineage a
// recovery opened is admitted, and fenced once a second recovery
// replaces that lineage — by the fence and by the listener's read
// alike. A token minted in the new lineage is the control.
func TestBotAccessToken_ARecoveryFencesTheTokensOfTheLineageItReplaces(t *testing.T) {
	ctx := context.Background()
	f := newFence(t)
	a1, _ := f.activate(t, "r1", generation(1), nil, f.valid(t, "1"))
	first := f.recovery("rec-1", "ref-1", 1)
	first.Epoch = f.epoch(t)
	_, err := f.exec.Recover(ctx, first)
	require.NoError(t, err)

	token := f.mintedIn(t)
	require.NotNil(t, token.Lineage)
	assert.Equal(t, first.Lineage, *token.Lineage, "the token is minted in the lineage the recovery opened")
	a2, t2 := f.activate(t, "r2", generation(1), &a1.ID, f.valid(t, "2"))
	require.Equal(t, bot.AdmissionAdmitted, f.admit(t, &t2, presented(token)))
	_, err = f.bots.ResolveAccessToken(ctx, token.Hash())
	require.NoError(t, err)

	second := f.recovery("rec-2", "ref-2", 2)
	second.Epoch = f.epoch(t)
	_, err = f.exec.Recover(ctx, second)
	require.NoError(t, err)
	_, t3 := f.activate(t, "r3", generation(3), &a2.ID, f.valid(t, "3"))

	assert.Equal(t, bot.AdmissionCredentialFenced, f.admit(t, &t3, presented(token)),
		"the fence refuses a token of the replaced lineage")
	_, err = f.bots.ResolveAccessToken(ctx, token.Hash())
	assert.ErrorIs(t, err, bot.ErrAccessTokenInvalid, "and so does the listener's read")

	fresh := f.mintedIn(t)
	assert.Equal(t, bot.AdmissionAdmitted, f.admit(t, &t3, presented(fresh)),
		"control: a token minted in the new lineage is admitted")
}

// TestBotAccessToken_DeletingTheBotTakesItsTokens holds the cascade: a
// bot goes with its organization, and its tokens go with it, so the
// listener's read finds none. The read before the deletion is the
// control.
func TestBotAccessToken_DeletingTheBotTakesItsTokens(t *testing.T) {
	ctx := context.Background()
	f, _ := newLineageFence(t)
	token := f.mintedIn(t)
	_, err := f.bots.ResolveAccessToken(ctx, token.Hash())
	require.NoError(t, err)

	require.NoError(t, deleteOrg(ctx, orgpg.New(f.p).WithKeys(keySpace(t, f.p)), orgRootGRN("acme")))

	_, err = f.bots.ResolveAccessToken(ctx, token.Hash())
	assert.ErrorIs(t, err, bot.ErrAccessTokenInvalid)
	assert.Equal(t, 0, countRows(t, f.p, `SELECT count(*) FROM bot_access_tokens WHERE bot_grn = $1`, f.bot.String()))
}
