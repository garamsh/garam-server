package integration_test

import (
	"context"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam/lib/grn"
)

const personalUser = "grn:root/iam/user/pat"

func seedPerson(t *testing.T, p *pgxpool.Pool) grn.GRN {
	t.Helper()
	execSQL(t, p, `INSERT INTO users (grn, nickname, created_at, updated_at) VALUES ($1, 'pat', now(), now())`, personalUser)
	g, err := grn.Parse(personalUser)
	require.NoError(t, err)
	return g
}

// TestPersonalDefaultCluster_ManyFirstPlacementsMakeOnePair holds
// ADR-0250 decision 2: callers racing on a person's first placement
// all get the one instance, and one installation stands behind it.
func TestPersonalDefaultCluster_ManyFirstPlacementsMakeOnePair(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	user := seedPerson(t, p)
	s := apppg.New(p)

	const callers = 16
	got := make([]grn.GRN, callers)
	errs := make([]error, callers)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			inst, err := s.EnsurePersonalDefaultInstance(ctx, user)
			errs[i] = err
			if err == nil {
				got[i] = inst.GRN
			}
		}()
	}
	close(start)
	wg.Wait()
	for i := range callers {
		require.NoError(t, errs[i])
		assert.Equal(t, got[0], got[i])
	}
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM installations WHERE user_grn = $1`, personalUser))
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM instances WHERE user_grn = $1`, personalUser))

	again, err := s.EnsurePersonalDefaultInstance(ctx, user)
	require.NoError(t, err)
	assert.Equal(t, got[0], again.GRN)
	read, err := s.PersonalDefaultInstance(ctx, user)
	require.NoError(t, err)
	assert.Equal(t, got[0], read.GRN)
}

// TestPersonalDefaultCluster_AnInstallationLeftWithoutItsInstanceGetsOneAgain
// holds the repair in ensure: the installation is kept and not doubled.
func TestPersonalDefaultCluster_AnInstallationLeftWithoutItsInstanceGetsOneAgain(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	user := seedPerson(t, p)
	s := apppg.New(p)
	_, err := s.EnsurePersonalDefaultInstance(ctx, user)
	require.NoError(t, err)
	execSQL(t, p, `DELETE FROM instances WHERE user_grn = $1`, personalUser)
	_, err = s.PersonalDefaultInstance(ctx, user)
	require.Error(t, err)

	inst, err := s.EnsurePersonalDefaultInstance(ctx, user)
	require.NoError(t, err)
	assert.NotEqual(t, grn.GRN{}, inst.GRN)
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM installations WHERE user_grn = $1`, personalUser))
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM instances WHERE user_grn = $1`, personalUser))
}

// TestPersonalDefaultCluster_AnOwnerIsOneOfTwo holds the CHECKs and the
// unique index of migration 000108.
func TestPersonalDefaultCluster_AnOwnerIsOneOfTwo(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	user := seedPerson(t, p)
	_, err := apppg.New(p).EnsurePersonalDefaultInstance(ctx, user)
	require.NoError(t, err)

	_, err = p.Exec(ctx, `UPDATE installations SET org_grn = 'grn:root/iam/org/x' WHERE user_grn = $1`, personalUser)
	require.Error(t, err, "both owners are refused")
	_, err = p.Exec(ctx, `UPDATE installations SET user_grn = NULL WHERE user_grn = $1`, personalUser)
	require.Error(t, err, "neither owner is refused")
	_, err = p.Exec(ctx, `UPDATE instances SET user_grn = NULL WHERE user_grn = $1`, personalUser)
	require.Error(t, err, "an instance with neither owner is refused")
	_, err = p.Exec(ctx, `INSERT INTO instances
		SELECT (jsonb_populate_record(NULL::instances, to_jsonb(i) || jsonb_build_object('grn', 'grn:user-pat/iam/instance/dup'))).*
		FROM instances i WHERE user_grn = $1`, personalUser)
	require.Error(t, err, "a second instance of the one installation is refused")
}

// TestPersonalDefaultCluster_RaisesNoPolicyMark holds the migration's
// rule that a person's rows reach no policy entity, on the triggers
// and on the backfill alike.
func TestPersonalDefaultCluster_RaisesNoPolicyMark(t *testing.T) {
	ctx := context.Background()
	t.Run("triggers", func(t *testing.T) {
		p := pool(t)
		seedWithFeedOn(t, p)
		user := seedPerson(t, p)
		execSQL(t, p, `DELETE FROM policy_outbox`)
		inst, err := apppg.New(p).EnsurePersonalDefaultInstance(ctx, user)
		require.NoError(t, err)
		_, _, err = botpg.New(p).Declare(ctx, inst.GRN, "reviewer", object(t, "reviewer"))
		require.NoError(t, err)
		for key := range outboxMarks(t, p) {
			assert.NotContains(t, key, "Iam::Installation", key)
			assert.NotContains(t, key, "Iam::Instance", key)
			assert.NotContains(t, key, "Bot", key)
		}
	})
	t.Run("backfill", func(t *testing.T) {
		p := pool(t)
		user := seedPerson(t, p)
		inst, err := apppg.New(p).EnsurePersonalDefaultInstance(ctx, user)
		require.NoError(t, err)
		_, _, err = botpg.New(p).Declare(ctx, inst.GRN, "reviewer", object(t, "reviewer"))
		require.NoError(t, err)
		startFeed(t, p)
		for key := range outboxMarks(t, p) {
			assert.NotContains(t, key, "user-", key)
		}
	})
}
