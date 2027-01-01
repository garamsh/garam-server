package integration_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	operatorpg "github.com/garamsh/garam-server/platform/internal/operator/postgres"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// botAccessTokenRow is a bot access token a test writes directly for the
// fixture's bot: the audience it names if any, and when it was issued
// and expires, as SQL intervals from now.
type botAccessTokenRow struct {
	hash                string
	audience            *grn.GRN
	issuedAt, expiresAt string
}

// insertBotAccessTokenRow records row for f's bot at its assignee and
// epoch now.
func insertBotAccessTokenRow(t *testing.T, f fence, row botAccessTokenRow) {
	t.Helper()
	var serial [16]byte
	_, err := rand.Read(serial[:])
	require.NoError(t, err)
	var audience *string
	if row.audience != nil {
		a := row.audience.String()
		audience = &a
	}
	_, err = f.p.Exec(context.Background(), `INSERT INTO bot_access_tokens
		(token_hash, serial, bot_grn, assignee_grn, epoch, audience_grn, issued_at, expires_at)
		SELECT $1, $2, a.bot_grn, a.assignee_grn, a.epoch, $3, now() + $4::interval, now() + $5::interval
		FROM bot_assignments a WHERE a.bot_grn = $6`,
		row.hash, "t"+hex.EncodeToString(serial[:]), audience, row.issuedAt, row.expiresAt, f.bot.String())
	require.NoError(t, err)
}

// requireBotAccessTokenHeapOrder fails unless the bot access tokens sit in the
// heap in the order given.
func requireBotAccessTokenHeapOrder(t *testing.T, p *pgxpool.Pool, hashes ...string) {
	t.Helper()
	var ordered bool
	require.NoError(t, p.QueryRow(context.Background(),
		`SELECT array_agg(token_hash ORDER BY ctid) = $1 FROM bot_access_tokens WHERE token_hash = ANY($1)`, hashes).Scan(&ordered))
	require.True(t, ordered, "the tokens sit in the heap in the order %v", hashes)
}

// mintFor mints a token of f's bot by its controller through bots,
// for audience, and answers it with the mint's error.
func mintFor(ctx context.Context, bots *botpg.ExecutionStore, f fence, audience *grn.GRN) (*bot.AccessToken, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return nil, err
	}
	now := time.Now()
	token := &bot.AccessToken{Value: bot.AccessTokenPrefix + hex.EncodeToString(b[:]), Bot: f.bot,
		Audience: audience, IssuedAt: now.Add(-time.Minute), ExpiresAt: now.Add(time.Hour)}
	return token, bots.MintAccessToken(ctx, f.controller, token)
}

// minted is what a mint under test answered.
type minted struct {
	token *bot.AccessToken
	err   error
}

// TestBotAccessTokenLockOrder_AnAudiencesDeletionAndAMintSweepingTokensNamingItBothComplete
// is #1434's audience cascade against a mint. Deleting the audience
// took the bot's access tokens naming it in heap order, holding only the
// audience's registration; the bot's mint swept its expired tokens in
// issue order; two expired tokens naming the audience sit in opposite
// orders in the two. Parked between them, each needed the token the
// other held. Both now take them in token_hash order.
func TestBotAccessTokenLockOrder_AnAudiencesDeletionAndAMintSweepingTokensNamingItBothComplete(t *testing.T) {
	ctx := context.Background()
	f, _ := newLineageFence(t)
	p := indexScanPool(t)
	bots := botpg.NewExecutionStore(p)
	audience := registerOperator(t, f.p, scopedGRN("acme", bot.ServiceTypeOperator, "hosted"))
	emptyHeap(t, f.p, "bot_access_tokens")
	// Heap order, which a scan for the audience's tokens takes, is late,
	// park-deletion, early. Issue order, which the mint's sweep takes,
	// is early, park-mint, late.
	for _, row := range []botAccessTokenRow{
		{hash: "late", audience: &audience, issuedAt: "-2 hours", expiresAt: "-1 hour"},
		{hash: "park-deletion", audience: &audience, issuedAt: "-1 hour", expiresAt: "1 hour"},
		{hash: "early", audience: &audience, issuedAt: "-4 hours", expiresAt: "-3 hours"},
		{hash: "park-mint", issuedAt: "-3 hours", expiresAt: "-2 hours"},
	} {
		insertBotAccessTokenRow(t, f, row)
	}
	requireBotAccessTokenHeapOrder(t, f.p, "late", "park-deletion", "early")
	requirePlanUses(t, p, "bot_access_tokens_bot_grn_issued_at_idx",
		`DELETE FROM bot_access_tokens WHERE bot_grn = $1 AND expires_at <= now()`, f.bot.String())

	parked, err := f.p.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = parked.Rollback(ctx) }()
	_, err = parked.Exec(ctx, `SELECT 1 FROM bot_access_tokens WHERE token_hash = ANY($1) FOR UPDATE`,
		[]string{"park-deletion", "park-mint"})
	require.NoError(t, err)
	deleted := make(chan error, 1)
	go func() { deleted <- operatorpg.New(p).Delete(ctx, audience) }()
	awaitSettled(t, f.p, []pgx.Tx{parked}, 1, returned(deleted))
	mints := make(chan minted, 1)
	go func() {
		token, err := mintFor(ctx, bots, f, nil)
		mints <- minted{token, err}
	}()
	awaitSettled(t, f.p, []pgx.Tx{parked}, 2, returned(deleted), returned(mints))
	require.NoError(t, parked.Rollback(ctx))

	require.NoError(t, receive(t, deleted), "the audience's deletion completes")
	done := receive(t, mints)
	require.NoError(t, done.err, "the mint completes rather than deadlocking")
	assert.Equal(t, 0, countRows(t, f.p, `SELECT count(*) FROM bot_access_tokens WHERE audience_grn = $1`, audience.String()))
	_, err = f.bots.ResolveAccessToken(ctx, done.token.Hash())
	assert.NoError(t, err, "the control: the minted token resolves")
}

// TestBotAccessTokenLockOrder_AnAudiencesDeletionAndAMintNamingItBothComplete
// is the audience cascade against a mint naming that audience. The mint
// swept an expired token naming the audience and only then, at its
// insert's foreign key, waited on the audience's registration, which
// the deletion held while its cascade headed for the swept token. The
// mint now writes its token before it deletes any, so it waits on the
// registration holding none, and finds its audience gone.
func TestBotAccessTokenLockOrder_AnAudiencesDeletionAndAMintNamingItBothComplete(t *testing.T) {
	ctx := context.Background()
	f, _ := newLineageFence(t)
	audience := registerOperator(t, f.p, scopedGRN("acme", bot.ServiceTypeOperator, "hosted"))
	emptyHeap(t, f.p, "bot_access_tokens")
	// a-park comes first in heap order and in token_hash order, so the
	// deletion reaches it before b-swept either way.
	for _, row := range []botAccessTokenRow{
		{hash: "a-park", audience: &audience, issuedAt: "-1 hour", expiresAt: "1 hour"},
		{hash: "b-swept", audience: &audience, issuedAt: "-3 hours", expiresAt: "-2 hours"},
	} {
		insertBotAccessTokenRow(t, f, row)
	}
	requireBotAccessTokenHeapOrder(t, f.p, "a-park", "b-swept")

	parked, err := f.p.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = parked.Rollback(ctx) }()
	_, err = parked.Exec(ctx, `SELECT 1 FROM bot_access_tokens WHERE token_hash = 'a-park' FOR UPDATE`)
	require.NoError(t, err)
	deleted := make(chan error, 1)
	go func() { deleted <- operatorpg.New(f.p).Delete(ctx, audience) }()
	awaitSettled(t, f.p, []pgx.Tx{parked}, 1, returned(deleted))
	mints := make(chan minted, 1)
	go func() {
		token, err := mintFor(ctx, f.bots, f, &audience)
		mints <- minted{token, err}
	}()
	awaitSettled(t, f.p, []pgx.Tx{parked}, 2, returned(deleted), returned(mints))
	require.NoError(t, parked.Rollback(ctx))

	require.NoError(t, receive(t, deleted), "the audience's deletion completes rather than deadlocking")
	assert.ErrorIs(t, receive(t, mints).err, bot.ErrAccessTokenAudience,
		"the mint waited for the deletion and found its audience gone")
	assert.Equal(t, 0, countRows(t, f.p, `SELECT count(*) FROM bot_access_tokens WHERE audience_grn = $1`, audience.String()))
}

// TestBotAccessTokenLockOrder_AnOrganizationDeletionAndAMintNamingAnAudienceBothComplete
// is a mint naming an audience against its organization's deletion. The
// mint holds its bot's execution row and then, at its insert's
// foreign key, waits on the audience's registration. 000046 had the
// deletion hold every operator's registration before its cascade
// reached the bot's execution, the opposite order. The deletion now
// holds the bots' execution rows before the operators', so the mint
// waits for it holding nothing and finds its bot gone.
func TestBotAccessTokenLockOrder_AnOrganizationDeletionAndAMintNamingAnAudienceBothComplete(t *testing.T) {
	ctx := context.Background()
	f, _ := newLineageFence(t)
	audience := registerOperator(t, f.p, scopedGRN("acme", bot.ServiceTypeOperator, "hosted"))

	parked, err := f.p.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = parked.Rollback(ctx) }()
	_, err = parked.Exec(ctx, `SELECT grn FROM operators WHERE grn = $1 FOR UPDATE`, audience.String())
	require.NoError(t, err)
	deleted := make(chan error, 1)
	go func() { deleted <- deleteOrg(ctx, orgpg.New(f.p).WithKeys(keySpace(t, f.p)), orgRootGRN("acme")) }()
	awaitSettled(t, f.p, []pgx.Tx{parked}, 1, returned(deleted))
	mints := make(chan minted, 1)
	go func() {
		token, err := mintFor(ctx, f.bots, f, &audience)
		mints <- minted{token, err}
	}()
	awaitSettled(t, f.p, []pgx.Tx{parked}, 2, returned(deleted), returned(mints))
	require.NoError(t, parked.Rollback(ctx))

	require.NoError(t, receive(t, deleted), "the organization's deletion completes rather than deadlocking")
	assert.ErrorIs(t, receive(t, mints).err, bot.ErrNotAssigned,
		"the mint waited for the deletion and found its bot gone")
	assert.Equal(t, 0, countRows(t, f.p, `SELECT count(*) FROM bot_access_tokens`))
}

// TestBotAccessTokenLockOrder_AnAudiencesDeletionAndAMintTrimmingTokensNamingItBothComplete
// holds a mint's trim to the token_hash order the audience's deletion
// takes the tokens naming it in (000047). The trim reaches the bot's
// expired tokens by issue order through the bot's index; two of them
// naming the audience sit in that order opposite to their token_hash
// order, either side of the deletion's parked token, so a trim walking
// the index would hold the one the deletion needs next.
func TestBotAccessTokenLockOrder_AnAudiencesDeletionAndAMintTrimmingTokensNamingItBothComplete(t *testing.T) {
	ctx := context.Background()
	f, _ := newLineageFence(t)
	p := indexScanPool(t)
	bots := botpg.NewExecutionStore(p)
	audience := registerOperator(t, f.p, scopedGRN("acme", bot.ServiceTypeOperator, "hosted"))
	// Issue order, which the bot's index walks, is c-late, park-mint,
	// a-early; token_hash order is a-early, b-park, c-late.
	for _, row := range []botAccessTokenRow{
		{hash: "c-late", audience: &audience, issuedAt: "-4 hours", expiresAt: "-3 hours"},
		{hash: "park-mint", issuedAt: "-3 hours", expiresAt: "-2 hours"},
		{hash: "a-early", audience: &audience, issuedAt: "-2 hours", expiresAt: "-1 hour"},
		{hash: "b-park", audience: &audience, issuedAt: "-1 hour", expiresAt: "1 hour"},
	} {
		insertBotAccessTokenRow(t, f, row)
	}
	requirePlanUses(t, p, "bot_access_tokens_bot_grn_issued_at_idx",
		`SELECT token_hash FROM bot_access_tokens WHERE bot_grn = $1 FOR UPDATE`, f.bot.String())

	parked, err := f.p.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = parked.Rollback(ctx) }()
	_, err = parked.Exec(ctx, `SELECT 1 FROM bot_access_tokens WHERE token_hash = ANY($1) FOR UPDATE`,
		[]string{"b-park", "park-mint"})
	require.NoError(t, err)
	deleted := make(chan error, 1)
	go func() { deleted <- operatorpg.New(f.p).Delete(ctx, audience) }()
	awaitSettled(t, f.p, []pgx.Tx{parked}, 1, returned(deleted))
	mints := make(chan minted, 1)
	go func() {
		token, err := mintFor(ctx, bots, f, nil)
		mints <- minted{token, err}
	}()
	awaitSettled(t, f.p, []pgx.Tx{parked}, 2, returned(deleted), returned(mints))
	require.NoError(t, parked.Rollback(ctx))

	require.NoError(t, receive(t, deleted), "the audience's deletion completes")
	done := receive(t, mints)
	require.NoError(t, done.err, "the mint completes rather than deadlocking")
	assert.Equal(t, 0, countRows(t, f.p, `SELECT count(*) FROM bot_access_tokens WHERE expires_at <= now()`),
		"the trim took every expired token the deletion left")
	_, err = f.bots.ResolveAccessToken(ctx, done.token.Hash())
	assert.NoError(t, err, "the control: the minted token resolves")
}
