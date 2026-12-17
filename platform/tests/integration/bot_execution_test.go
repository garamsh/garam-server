package integration_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// fence is one bot assigned to a controller, with the execution
// store over it. minted holds the credential valid answers for each
// label, where the fence keeps them.
type fence struct {
	p          *pgxpool.Pool
	bots       *botpg.ExecutionStore
	exec       *botpg.ExecutionStore
	bot        grn.GRN
	controller grn.GRN
	minted     map[string]bot.Credential
}

// newFence is a bot assigned to the controller in a lineage of its
// own and never activated: what every test below starts from.
func newFence(t *testing.T) fence {
	t.Helper()
	p := pool(t)
	require.NoError(t, orgpg.New(p).CreateOrg(context.Background(), org.NewOrganization(orgRootGRN("acme"), "acme")))
	bots := botpg.NewExecutionStore(p)
	g := seedBot(t, bots, orgRootGRN("acme"))
	controller := scopedGRN("acme", bot.ServiceTypeOperator, "controller")
	_, err := bots.Assign(context.Background(), g, controller)
	require.NoError(t, err)
	openedLineage(t, p, g)
	return fence{p: p, bots: bots, exec: botpg.NewExecutionStore(p), bot: g, controller: controller,
		minted: map[string]bot.Credential{}}
}

// newLineageFence is newFence once it has been activated and a
// recovery has opened the lineage its tokens are minted in, as a
// managed creation opens one: a bot with no lineage is minted no
// token (ADR-0100). It answers the activation the recovery ended, which
// the next activation replaces.
func newLineageFence(t *testing.T) (fence, bot.ActivationID) {
	t.Helper()
	f := newFence(t)
	return f, f.openLineage(t)
}

// openLineage activates f's bot once and recovers it, which opens a
// lineage and ends that activation, and answers the activation it
// ended.
func (f fence) openLineage(t *testing.T) bot.ActivationID {
	t.Helper()
	ended, _ := f.activate(t, "fixture-r0", generation(1000), nil, presented(f.mintedIn(t)))
	rec := f.recovery("fixture-rec", "fixture-ref-"+f.bot.Identifier, 0xff)
	rec.Epoch = f.epoch(t)
	_, err := f.exec.Recover(context.Background(), rec)
	require.NoError(t, err)
	return ended.ID
}

func generation(n int) bot.Generation { return bot.Generation(fmt.Sprintf("%032x", n)) }

// valid is the credential the fence is handed for a token of the bot
// inside its validity now: the one minted for label the first time it
// is asked for, in the lineage and at the epoch the execution holds
// then, and the same one each time after, so two labels are two tokens
// a recovery can tell apart. A fence that keeps none mints one each
// time.
func (f fence) valid(t *testing.T, label string) bot.Credential {
	t.Helper()
	if c, ok := f.minted[label]; ok {
		return c
	}
	c := presented(f.mintedIn(t))
	if f.minted != nil {
		f.minted[label] = c
	}
	return c
}

func authority(assignee grn.GRN) bot.Lifecycle {
	return bot.Lifecycle{Assignee: assignee, GrantExpiresAt: time.Now().Add(time.Hour)}
}

// activation is a request the authority admitted, minting the token it
// carries.
func (f fence) activation(t *testing.T, requestID string, gen bot.Generation, replaces *bot.ActivationID, c bot.Credential) (bot.ActivationRequest, bot.Token) {
	t.Helper()
	token, err := bot.NewToken()
	require.NoError(t, err)
	return bot.ActivationRequest{
		Bot:        f.bot,
		RequestID:  bot.RequestID(requestID),
		Generation: gen,
		Epoch:      f.epoch(t),
		Replaces:   replaces,
		Audience:   scopedGRN("acme", bot.ServiceTypeOperator, "control"),
		GrantID:    "grant-1",
		Authority:  authority(f.controller),
		Credential: c,
		TokenHash:  token.Hash(),
	}, token
}

func (f fence) epoch(t *testing.T) int {
	t.Helper()
	a, err := f.bots.GetAssignment(context.Background(), f.bot)
	require.NoError(t, err)
	return a.Epoch
}

// activate applies a fresh activation and answers it with its token.
func (f fence) activate(t *testing.T, requestID string, gen bot.Generation, replaces *bot.ActivationID, c bot.Credential) (*bot.Activation, bot.Token) {
	t.Helper()
	req, token := f.activation(t, requestID, gen, replaces, c)
	a, created, err := f.exec.Activate(context.Background(), req)
	require.NoError(t, err)
	require.True(t, created)
	return a, token
}

// admitIn runs the fence inside tx, as a protected write runs it
// first in its own transaction; the lock it takes is held until tx
// ends.
func (f fence) admitIn(t *testing.T, tx pgx.Tx, token *bot.Token, c bot.Credential) bot.ExecutionAdmission {
	t.Helper()
	var hash []byte
	if token != nil {
		h := token.Hash()
		hash = h[:]
	}
	var answer string
	require.NoError(t, tx.QueryRow(context.Background(),
		`SELECT bot_execution_admit($1, $2, $3, $4, $5)`,
		f.bot.String(), hash, c.Serial, c.NotBefore, c.NotAfter).Scan(&answer))
	return bot.ExecutionAdmission(answer)
}

// admit runs the fence in a transaction of its own.
func (f fence) admit(t *testing.T, token *bot.Token, c bot.Credential) bot.ExecutionAdmission {
	t.Helper()
	tx, err := f.p.Begin(context.Background())
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(context.Background()) }()
	return f.admitIn(t, tx, token, c)
}

// awaitLockWaiter returns once some session of this database is
// waiting on a lock: the condition a paused writer or a queued
// replacement is in.
func awaitLockWaiter(t *testing.T, p *pgxpool.Pool) {
	t.Helper()
	require.Eventually(t, func() bool {
		var n int
		err := p.QueryRow(context.Background(),
			`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n)
		return err == nil && n > 0
	}, 10*time.Second, 10*time.Millisecond)
}

// TestExecution_ABotNeverActivatedAdmitsNoWrite holds that every
// bot's writes wait for an activation (ADR-0118): with no legacy
// mode, a write offering no token is refused as one that needs it, and
// one offering a token the bot was never activated with is refused
// as stale. The activation's own token is the control.
func TestExecution_ABotNeverActivatedAdmitsNoWrite(t *testing.T) {
	f := newFence(t)
	e, err := f.exec.GetExecution(context.Background(), f.bot)
	require.NoError(t, err)
	require.Nil(t, e.Current, "the bot was never activated")

	stranger, err := bot.NewToken()
	require.NoError(t, err)
	assert.Equal(t, bot.AdmissionTokenRequired, f.admit(t, nil, f.valid(t, "1")))
	assert.Equal(t, bot.AdmissionTokenStale, f.admit(t, &stranger, f.valid(t, "1")))

	_, token := f.activate(t, "r1", generation(1), nil, f.valid(t, "1"))
	assert.Equal(t, bot.AdmissionAdmitted, f.admit(t, &token, f.valid(t, "1")), "control: its activation's token is admitted")
}

func TestExecution_ActivationFencesEveryOtherToken(t *testing.T) {
	f := newFence(t)

	a1, t1 := f.activate(t, "r1", generation(1), nil, f.valid(t, "1"))
	assert.Equal(t, bot.AdmissionAdmitted, f.admit(t, &t1, f.valid(t, "1")))
	assert.Equal(t, bot.AdmissionTokenRequired, f.admit(t, nil, f.valid(t, "1")))

	_, t2 := f.activate(t, "r2", generation(2), &a1.ID, f.valid(t, "1"))
	assert.Equal(t, bot.AdmissionTokenStale, f.admit(t, &t1, f.valid(t, "1")))
	assert.Equal(t, bot.AdmissionAdmitted, f.admit(t, &t2, f.valid(t, "1")), "control: the replacement's token is admitted")

	e, err := f.exec.GetExecution(context.Background(), f.bot)
	require.NoError(t, err)
	require.NotNil(t, e.Current)
	assert.Equal(t, generation(2), e.Current.Generation)
}

// TestExecution_ReplacementIsOrderedAgainstAdmittedWrites pauses a
// write after admission and before its commit, at a replacement of the
// first activation. The replacement waits for the write to
// commit, and the same token is refused on the next write: no write of
// the old generation commits after its replacement did.
func TestExecution_ReplacementIsOrderedAgainstAdmittedWrites(t *testing.T) {
	ctx := context.Background()
	f := newFence(t)

	// replace pauses a write of token after its admission, activates
	// generation over latest meanwhile, and answers the replacement and
	// its token once the paused write has committed.
	replace := func(t *testing.T, token *bot.Token, gen bot.Generation, latest *bot.ActivationID) (*bot.ActivationID, bot.Token) {
		tx, err := f.p.Begin(ctx)
		require.NoError(t, err)
		defer func() { _ = tx.Rollback(ctx) }()
		require.Equal(t, bot.AdmissionAdmitted, f.admitIn(t, tx, token, f.valid(t, "1")))

		req, next := f.activation(t, "ordered-"+string(gen), gen, latest, f.valid(t, "1"))
		done := make(chan error, 1)
		go func() {
			_, _, err := f.exec.Activate(ctx, req)
			done <- err
		}()
		awaitLockWaiter(t, f.p)
		select {
		case err := <-done:
			t.Fatalf("activation returned while an admitted write was open: %v", err)
		default:
		}
		_, err = tx.Exec(ctx, `UPDATE bots SET runtime_state = 'connected' WHERE grn = $1`, f.bot.String())
		require.NoError(t, err)
		require.NoError(t, tx.Commit(ctx))
		require.NoError(t, <-done)

		e, err := f.exec.GetExecution(ctx, f.bot)
		require.NoError(t, err)
		return e.Latest, next
	}

	activated, first := f.activate(t, "r1", generation(1), nil, f.valid(t, "1"))
	latest := &activated.ID
	assert.Equal(t, bot.AdmissionAdmitted, f.admit(t, &first, f.valid(t, "1")), "control: the activation is admitted")

	_, second := replace(t, &first, generation(2), latest)
	assert.Equal(t, bot.AdmissionTokenStale, f.admit(t, &first, f.valid(t, "1")), "replacement: the old token is refused after it")
	assert.Equal(t, bot.AdmissionAdmitted, f.admit(t, &second, f.valid(t, "1")), "control: the replacement is admitted")
}

// TestExecution_AWriteWaitingOnAReplacementIsRefusedWhenItCommits
// pauses the replacement instead: a write arriving while the execution
// row is held FOR UPDATE waits, and reads the replaced token once the
// replacement commits.
func TestExecution_AWriteWaitingOnAReplacementIsRefusedWhenItCommits(t *testing.T) {
	ctx := context.Background()
	f := newFence(t)
	a1, t1 := f.activate(t, "r1", generation(1), nil, f.valid(t, "1"))

	// Deactivating through the store cannot be paused, so the test
	// holds the row as the store does and writes what it writes.
	replacing, err := f.p.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = replacing.Rollback(ctx) }()
	_, err = replacing.Exec(ctx, `SELECT 1 FROM bot_executions WHERE bot_grn = $1 FOR UPDATE`, f.bot.String())
	require.NoError(t, err)

	answer := make(chan bot.ExecutionAdmission, 1)
	go func() { answer <- f.admit(t, &t1, f.valid(t, "1")) }()
	awaitLockWaiter(t, f.p)
	_, err = replacing.Exec(ctx, `UPDATE bot_executions SET activation_id = NULL, token_hash = NULL WHERE bot_grn = $1`, f.bot.String())
	require.NoError(t, err)
	_, err = replacing.Exec(ctx, `UPDATE bot_activations SET ended_reason = 'deactivated', ended_at = now() WHERE id = $1`, a1.ID.String())
	require.NoError(t, err)
	require.NoError(t, replacing.Commit(ctx))

	assert.Equal(t, bot.AdmissionTokenStale, <-answer)
}

func TestExecution_RetriesAnswerOneActivationAndRacesHaveOneWinner(t *testing.T) {
	ctx := context.Background()
	f := newFence(t)
	a1, _ := f.activate(t, "r1", generation(1), nil, f.valid(t, "1"))

	t.Run("identical retries return the same activation with rising token versions", func(t *testing.T) {
		req, _ := f.activation(t, "r2", generation(2), &a1.ID, f.valid(t, "1"))
		const retries = 4
		type outcome struct {
			a       *bot.Activation
			created bool
			token   bot.Token
			err     error
		}
		outcomes := make([]outcome, retries)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i := range retries {
			wg.Add(1)
			go func() {
				defer wg.Done()
				token, err := bot.NewToken()
				if err != nil {
					outcomes[i].err = err
					return
				}
				r := req
				r.TokenHash = token.Hash()
				<-start
				a, created, err := f.exec.Activate(ctx, r)
				outcomes[i] = outcome{a: a, created: created, token: token, err: err}
			}()
		}
		close(start)
		wg.Wait()

		created := 0
		versions := map[int64]bool{}
		var newest int64
		for _, o := range outcomes {
			require.NoError(t, o.err)
			if o.created {
				created++
			}
			assert.Equal(t, outcomes[0].a.ID, o.a.ID)
			versions[o.a.TokenVersion] = true
			newest = max(newest, o.a.TokenVersion)
		}
		assert.Equal(t, 1, created)
		assert.Len(t, versions, retries)
		for _, o := range outcomes {
			want := bot.AdmissionTokenStale
			if o.a.TokenVersion == newest {
				want = bot.AdmissionAdmitted
			}
			assert.Equal(t, want, f.admit(t, &o.token, f.valid(t, "1")), "only the highest token version is admitted")
		}
	})

	e, err := f.exec.GetExecution(ctx, f.bot)
	require.NoError(t, err)

	t.Run("a changed request under the same identifier conflicts", func(t *testing.T) {
		req, _ := f.activation(t, "r2", generation(3), &a1.ID, f.valid(t, "1"))
		_, _, err := f.exec.Activate(ctx, req)
		assert.ErrorIs(t, err, bot.ErrActivationConflict)
	})

	t.Run("different requests on one anchor: one wins, the rest are stale", func(t *testing.T) {
		const contenders = 4
		errs := make([]error, contenders)
		reqs := make([]bot.ActivationRequest, contenders)
		for i := range contenders {
			reqs[i], _ = f.activation(t, fmt.Sprintf("race-%d", i), generation(10+i), e.Latest, f.valid(t, "1"))
		}
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i := range contenders {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, _, errs[i] = f.exec.Activate(ctx, reqs[i])
			}()
		}
		close(start)
		wg.Wait()
		won := 0
		for _, err := range errs {
			if err == nil {
				won++
				continue
			}
			assert.ErrorIs(t, err, bot.ErrActivationStale)
		}
		assert.Equal(t, 1, won)
	})

	t.Run("an ended activation is never revived by a retry", func(t *testing.T) {
		req, _ := f.activation(t, "r2", generation(2), &a1.ID, f.valid(t, "1"))
		_, _, err := f.exec.Activate(ctx, req)
		assert.ErrorIs(t, err, bot.ErrActivationEnded)
	})
}

func TestExecution_AGenerationIsActivatedOncePerLineage(t *testing.T) {
	ctx := context.Background()
	f := newFence(t)
	a1, _ := f.activate(t, "r1", generation(1), nil, f.valid(t, "1"))
	a2, _ := f.activate(t, "r2", generation(2), &a1.ID, f.valid(t, "1"))

	req, _ := f.activation(t, "r3", generation(1), &a2.ID, f.valid(t, "1"))
	_, _, err := f.exec.Activate(ctx, req)
	assert.ErrorIs(t, err, bot.ErrGenerationUsed)

	control, _ := f.activation(t, "r4", generation(3), &a2.ID, f.valid(t, "1"))
	_, created, err := f.exec.Activate(ctx, control)
	require.NoError(t, err, "control: a new generation on the same anchor activates")
	assert.True(t, created)
}

func TestExecution_DeactivationEndsOnlyTheActivationItNames(t *testing.T) {
	ctx := context.Background()
	f := newFence(t)
	a1, t1 := f.activate(t, "r1", generation(1), nil, f.valid(t, "1"))

	ended, err := f.exec.Deactivate(ctx, f.bot, a1.ID, authority(f.controller))
	require.NoError(t, err)
	assert.True(t, ended)
	assert.Equal(t, bot.AdmissionTokenStale, f.admit(t, &t1, f.valid(t, "1")))

	// The anchor stays the deactivated activation, so a replay of the
	// first activation's anchor is stale.
	stale, _ := f.activation(t, "r-stale", generation(9), nil, f.valid(t, "1"))
	_, _, err = f.exec.Activate(ctx, stale)
	assert.ErrorIs(t, err, bot.ErrActivationStale)

	a2, t2 := f.activate(t, "r2", generation(2), &a1.ID, f.valid(t, "1"))
	ended, err = f.exec.Deactivate(ctx, f.bot, a1.ID, authority(f.controller))
	require.NoError(t, err)
	assert.False(t, ended, "a replay of an ended activation is a no-op")
	assert.Equal(t, bot.AdmissionAdmitted, f.admit(t, &t2, f.valid(t, "1")), "the successor survives the replay")

	_, err = f.exec.Deactivate(ctx, f.bot, bot.ActivationID{1}, authority(f.controller))
	assert.ErrorIs(t, err, bot.ErrActivationNotFound)

	other := seedBot(t, f.bots, orgRootGRN("acme"))
	_, err = f.bots.Assign(ctx, other, f.controller)
	require.NoError(t, err)
	_, err = f.exec.Deactivate(ctx, other, a2.ID, authority(f.controller))
	assert.ErrorIs(t, err, bot.ErrActivationNotFound, "another bot's activation is not found")

	_, err = f.exec.Deactivate(ctx, f.bot, a2.ID, authority(scopedGRN("acme", bot.ServiceTypeOperator, "elsewhere")))
	assert.ErrorIs(t, err, bot.ErrNotAssigned)
	assert.Equal(t, bot.AdmissionAdmitted, f.admit(t, &t2, f.valid(t, "1")))
}

func (f fence) recovery(requestID, ref string, digest byte) bot.RecoveryRequest {
	return bot.RecoveryRequest{
		Bot:            f.bot,
		RequestID:      bot.RequestID(requestID),
		Authority:      authority(f.controller),
		TokenExpiresAt: time.Now().Add(5 * time.Minute),
		OperationRef:   ref,
		BodySHA256:     [32]byte{digest},
		Lineage:        bot.NewLineage(),
	}
}

// TestExecution_RecoveryFencesEveryOlderLineage recovers an activated
// bot twice. Each recovery ends the current activation and moves the
// execution to a new lineage, so a token minted in the one before is
// fenced from then on, while one minted in the new lineage is admitted
// with the next activation's token, which is the control. A lost
// response is answered with the recorded lineage, a changed body is
// refused, and a reference recovers once.
func TestExecution_RecoveryFencesEveryOlderLineage(t *testing.T) {
	ctx := context.Background()
	f := newFence(t)
	a1, t1 := f.activate(t, "r1", generation(1), nil, f.valid(t, "1"))
	require.Equal(t, bot.AdmissionAdmitted, f.admit(t, &t1, f.valid(t, "1")))

	first := f.recovery("rec-1", "ref-1", 1)
	first.Epoch = f.epoch(t)
	recovered, err := f.exec.Recover(ctx, first)
	require.NoError(t, err)
	assert.Equal(t, first.Lineage, recovered.Lineage)
	assert.Equal(t, bot.AdmissionTokenStale, f.admit(t, &t1, f.valid(t, "1")), "recovery ends the current activation")

	// The same generation activates again in the new lineage.
	a2, t2 := f.activate(t, "r2", generation(1), &a1.ID, f.valid(t, "2"))
	assert.Equal(t, bot.AdmissionCredentialFenced, f.admit(t, &t2, f.valid(t, "1")), "the older lineage's token is fenced")
	assert.Equal(t, bot.AdmissionAdmitted, f.admit(t, &t2, f.valid(t, "2")), "control: the new lineage's token is admitted")

	old, err := f.exec.CredentialCurrent(ctx, f.bot, f.valid(t, "1"))
	require.NoError(t, err)
	assert.False(t, old)

	t.Run("a lost response is answered with the recorded lineage", func(t *testing.T) {
		retry := first
		retry.Lineage = bot.NewLineage()
		got, err := f.exec.Recover(ctx, retry)
		require.NoError(t, err)
		assert.Equal(t, first.Lineage, got.Lineage)
		stored, err := f.exec.GetRecovery(ctx, f.bot, first.RequestID)
		require.NoError(t, err)
		assert.Equal(t, first.Lineage, stored.Lineage)
	})
	t.Run("a changed body is refused", func(t *testing.T) {
		changed := first
		changed.BodySHA256 = [32]byte{2}
		_, err := f.exec.Recover(ctx, changed)
		assert.ErrorIs(t, err, bot.ErrRecoveryConflict)
	})
	t.Run("a reference recovers once", func(t *testing.T) {
		again := f.recovery("rec-2", "ref-1", 1)
		again.Epoch = f.epoch(t)
		_, err := f.exec.Recover(ctx, again)
		assert.ErrorIs(t, err, bot.ErrRecoveryConflict)
	})

	second := f.recovery("rec-3", "ref-2", 3)
	second.Epoch = f.epoch(t)
	_, err = f.exec.Recover(ctx, second)
	require.NoError(t, err)
	_, t3 := f.activate(t, "r3", generation(3), &a2.ID, f.valid(t, "3"))
	assert.Equal(t, bot.AdmissionCredentialFenced, f.admit(t, &t3, f.valid(t, "2")), "an older lineage is fenced")
	assert.Equal(t, bot.AdmissionAdmitted, f.admit(t, &t3, f.valid(t, "3")))
}

// fencing is what a request of botGRN presenting c and token offers
// the execution fence.
func fencing(botGRN grn.GRN, token *bot.Token, c bot.Credential) bot.Fencing {
	f := bot.Fencing{Bot: botGRN, Credential: c}
	if token != nil {
		h := token.Hash()
		f.Token = &h
	}
	return f
}

func TestExecution_ReassignmentEndsTheActivationAndIsOrderedAgainstWrites(t *testing.T) {
	ctx := context.Background()
	f := newFence(t)
	_, t1 := f.activate(t, "r1", generation(1), nil, f.valid(t, "1"))
	staleEpoch := f.epoch(t)

	tx, err := f.p.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	require.Equal(t, bot.AdmissionAdmitted, f.admitIn(t, tx, &t1, f.valid(t, "1")))

	successor := scopedGRN("acme", bot.ServiceTypeOperator, "successor")
	done := make(chan error, 1)
	go func() {
		_, err := f.bots.Assign(ctx, f.bot, successor)
		done <- err
	}()
	awaitLockWaiter(t, f.p)
	require.NoError(t, tx.Commit(ctx))
	require.NoError(t, <-done)

	assert.Equal(t, bot.AdmissionTokenStale, f.admit(t, &t1, f.valid(t, "1")))

	e, err := f.exec.GetExecution(ctx, f.bot)
	require.NoError(t, err)
	req, _ := f.activation(t, "r2", generation(2), e.Latest, f.valid(t, "1"))
	_, _, err = f.exec.Activate(ctx, req)
	assert.ErrorIs(t, err, bot.ErrNotAssigned, "the replaced assignee no longer activates")

	req.Authority = authority(successor)
	req.Epoch = staleEpoch
	_, _, err = f.exec.Activate(ctx, req)
	assert.ErrorIs(t, err, bot.ErrStaleEpoch)

	// The credential the control forwards is a token the new assignee
	// minted at the current epoch.
	held := f
	held.controller, held.minted = successor, nil
	req.Epoch = f.epoch(t)
	req.Credential = held.valid(t, "successor")
	_, created, err := f.exec.Activate(ctx, req)
	require.NoError(t, err, "control: the new assignee at the current epoch activates")
	assert.True(t, created)
}

// TestExecution_ValidityIsJudgedWhenTheLockIsGranted holds the
// execution row while a write and an activation wait on it, and lets
// the certificate and the grant they carry expire in between. Both are
// refused when the lock is granted, though both were valid when they
// started; the same waits with time to spare are admitted.
func TestExecution_ValidityIsJudgedWhenTheLockIsGranted(t *testing.T) {
	ctx := context.Background()
	f := newFence(t)
	_, t1 := f.activate(t, "r1", generation(1), nil, f.valid(t, "1"))

	expired := f.valid(t, "1")
	expired.NotAfter = time.Now().Add(-time.Second)
	assert.Equal(t, bot.AdmissionCredentialFenced, f.admit(t, &t1, expired))
	notYet := f.valid(t, "1")
	notYet.NotBefore = time.Now().Add(time.Minute)
	assert.Equal(t, bot.AdmissionCredentialFenced, f.admit(t, &t1, notYet))

	hold := func(t *testing.T) pgx.Tx {
		tx, err := f.p.Begin(ctx)
		require.NoError(t, err)
		_, err = tx.Exec(ctx, `SELECT 1 FROM bot_executions WHERE bot_grn = $1 FOR UPDATE`, f.bot.String())
		require.NoError(t, err)
		return tx
	}

	for _, tc := range []struct {
		name   string
		margin time.Duration
		want   bot.ExecutionAdmission
	}{
		{name: "expires while waiting", margin: 300 * time.Millisecond, want: bot.AdmissionCredentialFenced},
		{name: "control: valid after the wait", margin: time.Hour, want: bot.AdmissionAdmitted},
	} {
		t.Run("write: "+tc.name, func(t *testing.T) {
			tx := hold(t)
			defer func() { _ = tx.Rollback(ctx) }()
			c := f.valid(t, "1")
			c.NotAfter = time.Now().Add(tc.margin)
			answer := make(chan bot.ExecutionAdmission, 1)
			go func() { answer <- f.admit(t, &t1, c) }()
			awaitLockWaiter(t, f.p)
			waitPast(c.NotAfter, tc.margin)
			require.NoError(t, tx.Rollback(ctx))
			assert.Equal(t, tc.want, <-answer)
		})
	}

	for i, tc := range []struct {
		name   string
		margin time.Duration
		want   error
	}{
		{name: "grant expires while waiting", margin: 300 * time.Millisecond, want: bot.ErrAuthorityExpired},
		{name: "control: grant valid after the wait", margin: time.Hour},
	} {
		t.Run("activation: "+tc.name, func(t *testing.T) {
			e, err := f.exec.GetExecution(ctx, f.bot)
			require.NoError(t, err)
			req, _ := f.activation(t, fmt.Sprintf("late-%d", i), generation(20+i), e.Latest, f.valid(t, "1"))
			req.Authority.GrantExpiresAt = time.Now().Add(tc.margin)
			tx := hold(t)
			defer func() { _ = tx.Rollback(ctx) }()
			done := make(chan error, 1)
			go func() {
				_, _, err := f.exec.Activate(ctx, req)
				done <- err
			}()
			awaitLockWaiter(t, f.p)
			waitPast(req.Authority.GrantExpiresAt, tc.margin)
			require.NoError(t, tx.Rollback(ctx))
			err = <-done
			if tc.want == nil {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, tc.want)
		})
	}
}

// waitPast lets deadline pass when the case is the one that expires;
// a control with an hour to spare does not wait.
func waitPast(deadline time.Time, margin time.Duration) {
	if margin < time.Minute {
		time.Sleep(time.Until(deadline) + 50*time.Millisecond)
	}
}

// TestExecution_NoPathHoldsALockWhileAwaitingAnotherConnection runs
// every operation that changes an execution over a pool of one
// connection. A path that held the execution lock and asked the pool
// for a second connection would wait on itself until the deadline.
func TestExecution_NoPathHoldsALockWhileAwaitingAnotherConnection(t *testing.T) {
	f := newFence(t)
	cfg := f.p.Config().Copy()
	cfg.MaxConns = 1
	single, err := pgxpool.NewWithConfig(context.Background(), cfg)
	require.NoError(t, err)
	t.Cleanup(single.Close)
	exec := botpg.NewExecutionStore(single)
	bots := botpg.NewExecutionStore(single)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	req, _ := f.activation(t, "r1", generation(1), nil, f.valid(t, "1"))
	a1, _, err := exec.Activate(ctx, req)
	require.NoError(t, err)
	_, _, err = exec.Activate(ctx, req)
	require.NoError(t, err, "a retry reminting the token")
	_, err = exec.Deactivate(ctx, f.bot, a1.ID, authority(f.controller))
	require.NoError(t, err)
	rec := f.recovery("rec-1", "ref-1", 1)
	rec.Epoch = f.epoch(t)
	_, err = exec.Recover(ctx, rec)
	require.NoError(t, err)
	_, err = exec.GetExecution(ctx, f.bot)
	require.NoError(t, err)
	_, err = exec.CredentialCurrent(ctx, f.bot, f.valid(t, "3"))
	require.NoError(t, err)
	_, err = bots.Assign(ctx, f.bot, f.controller)
	require.NoError(t, err)
	assert.NoError(t, ctx.Err())
}

func TestExecution_ABotNobodyHoldsIsUnknownToTheFence(t *testing.T) {
	f := newFence(t)
	stranger := fence{p: f.p, bot: scopedGRN("acme", bot.ServiceType, "nobody")}
	assert.Equal(t, bot.AdmissionUnknownBot, stranger.admit(t, nil, f.valid(t, "1")))
	assert.Equal(t, bot.AdmissionTokenRequired, f.admit(t, nil, f.valid(t, "1")),
		"control: the fence knows a held bot, and asks it for its activation's token")
	_, err := f.exec.GetExecution(context.Background(), stranger.bot)
	assert.True(t, errorx.IsKind(err, errorx.KindNotFound))
}
