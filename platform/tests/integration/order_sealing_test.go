package integration_test

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	accountpg "github.com/garamsh/garam-server/platform/internal/account/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/product"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// erased has s erase the account of who placed the orders, which is due.
func (w wordWorld) erased(s wordServer) error {
	w.t.Helper()
	execSQL(w.t, w.pool, `UPDATE users SET deletion_requested_at = now() - interval '8 days', deletion_due_at = now() - interval '1 day' WHERE grn = $1`, w.buys)
	return accountpg.New(w.pool, s.docs).WithServices(erasuresOn(w.pool)).Erase(context.Background(), w.sender)
}

// buyer is another organization, and a bot of it that orders.
func (w wordWorld) buyer() (grn.GRN, string) {
	w.t.Helper()
	theirs := grn.Org("wordsbuyer")
	require.NoError(w.t, w.orgs.CreateOrg(context.Background(), org.NewOrganization(theirs, "Buyer"), org.NewMembership(theirs, w.owner, org.RoleOwner)))
	return theirs, grn.New(theirs.Identifier, "bot", "reg-buyer").String()
}

// brokenKey has the space key of owner open under no root key.
func (w wordWorld) brokenKey(owner string) {
	w.t.Helper()
	execSQL(w.t, w.pool, `UPDATE cowork_space_keys SET wrapped = 'v1.broken' WHERE owner_grn = $1`, owner)
}

// afresh is a server that has opened no key yet.
func (w wordWorld) afresh() wordServer {
	return wordServerOver(w.t, w.pool, seal.NewKeyring(fileRoot(w.t)).SealingWords(true))
}

// TestOrderSealing_AnOrderStaysWithItsMaker erases who placed an
// order, whose key goes with them: the maker reads on, each word under the
// maker's own key, goes on writing and delivers, and nothing is left once
// the maker is deleted too. What was written in plaintext stays so.
func TestOrderSealing_AnOrderStaysWithItsMaker(t *testing.T) {
	ctx := context.Background()
	on := func(w wordWorld) wordServer { return w.on }
	off := func(w wordWorld) wordServer { return w.off }
	for name, s := range map[string]struct {
		says, erases func(w wordWorld) wordServer
		keys         bool
	}{
		"sealed": {on, on, true},
		"plain":  {off, off, false},
		// As on the way back to a release that seals none.
		"switchedoff": {on, off, true},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWordWorld(t, "wordsleft"+name)
			by := s.says(w)
			order := w.order(by, secret)
			said := make([]string, 0, 130)
			for range 130 {
				said = append(said, secret+" "+string(rune('a'+len(said)%26)))
				w.says(by, order, said[len(said)-1])
			}
			owners := func(who string) int {
				return countRows(t, w.pool, `SELECT count(*) FROM cowork_space_keys WHERE owner_grn = $1`, who)
			}
			if s.keys {
				require.Equal(t, 1, owners(w.buys))
			}
			require.NoError(t, w.erased(s.erases(w)))
			require.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM users WHERE grn = $1`, w.buys))
			assert.Zero(t, owners(w.buys))
			assert.Equal(t, said, w.bodies(w.on, order))
			assert.Equal(t, 130, countRows(t, w.pool, `SELECT count(*) FROM store_order_messages m JOIN store_orders o ON o.id = m.order_id WHERE o.with_maker AND (m.key_version > 0) = $1 AND (o.key_version > 0) = $1`, s.keys))

			w.says(by, order, secret+" after")
			assert.Equal(t, append(said, secret+" after"), w.bodies(w.off, order))
			w.finishes(by, order, secret+" result")
			placed, err := w.off.shop.Order(ctx, order)
			require.NoError(t, err)
			assert.Equal(t, [2]string{secret, secret + " result"}, [2]string{placed.Request, placed.Result})
			states, err := w.on.docs.Check(ctx)
			require.NoError(t, err)
			for _, state := range states {
				assert.Zero(t, state.Unopened, state.Table)
			}

			require.NoError(t, deleteOrg(ctx, w.orgs, w.org))
			assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM store_orders WHERE id = $1`, order), "nobody is left to read it")
		})
	}
}

// TestOrderSealing_AnOrderOfADeletedMakerStaysWithWhoPlacedIt is the
// other way round: the maker goes first and the orderer reads on, until
// their account is erased.
func TestOrderSealing_AnOrderOfADeletedMakerStaysWithWhoPlacedIt(t *testing.T) {
	ctx := context.Background()
	w := newWordWorld(t, "wordsmaker")
	order := w.order(w.on, secret)
	w.says(w.on, order, secret)
	require.NoError(t, deleteOrg(ctx, w.orgs, w.org))
	assert.Equal(t, []string{secret}, w.bodies(w.on, order))
	placed, err := w.on.shop.Order(ctx, order)
	require.NoError(t, err)
	assert.Equal(t, secret, placed.Request)
	require.NoError(t, w.erased(w.on))
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM store_orders WHERE id = $1`, order))
}

// TestOrderSealing_ABotsOrderIsUnderTheKeyOfItsOrganization has a bot of
// another organization place an order. It is sealed for that organization,
// which has the key, and stays with the maker once that one is deleted.
func TestOrderSealing_ABotsOrderIsUnderTheKeyOfItsOrganization(t *testing.T) {
	ctx := context.Background()
	w := newWordWorld(t, "wordsbot")
	theirs, by := w.buyer()
	o, err := w.on.shop.Place(ctx, w.pid, by, product.OrderDraft{Title: "A mug", Request: secret, For: product.ForMe}, by)
	require.NoError(t, err)
	w.says(w.on, o.ID, secret)
	assert.Empty(t, found(t, w.pool, secret))
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM cowork_space_keys WHERE owner_grn = $1`, theirs.String()))

	require.NoError(t, deleteOrg(ctx, w.orgs, theirs))

	placed, err := w.on.shop.Order(ctx, o.ID)
	require.NoError(t, err)
	assert.Equal(t, secret, placed.Request)
	assert.Equal(t, []string{secret}, w.bodies(w.on, o.ID))
	assert.Empty(t, found(t, w.pool, secret))
}

// TestOrderSealing_AnOrderOfSomebodyGoneBeforeIsSealedForItsMaker has an
// earlier release erase the account, which says nothing of whose the
// order is: what is written after it is under the maker's key.
func TestOrderSealing_AnOrderOfSomebodyGoneBeforeIsSealedForItsMaker(t *testing.T) {
	w := newWordWorld(t, "wordsgone")
	order := w.order(w.off, secret)
	w.says(w.off, order, secret+" before")
	execSQL(t, w.pool, `DELETE FROM org_members WHERE user_grn = $1`, w.buys)
	execSQL(t, w.pool, `DELETE FROM users WHERE grn = $1`, w.buys)

	w.says(w.on, order, secret+" after")
	w.finishes(w.on, order, secret+" result")

	assert.Equal(t, []string{secret + " before", secret + " after"}, w.bodies(w.on, order))
	placed, err := w.on.shop.Order(t.Context(), order)
	require.NoError(t, err)
	assert.Equal(t, [2]string{secret, secret + " result"}, [2]string{placed.Request, placed.Result})
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM store_orders WHERE with_maker AND key_version > 0`))
}

// TestOrderSealing_BothSidesAreDeletedAtOnce deletes the maker while the
// account of who placed the orders is erased. Each does its work whoever
// is first, and no order is left that nobody reads.
func TestOrderSealing_BothSidesAreDeletedAtOnce(t *testing.T) {
	ctx := context.Background()
	for range 6 {
		w := newWordWorld(t, "wordsonce")
		for range 20 {
			w.says(w.on, w.order(w.on, secret), secret)
		}
		maker := orgsWith(w.pool, w.on.docs)
		execSQL(t, w.pool, `DELETE FROM org_members WHERE org_grn = $1 AND user_grn = $2`, w.org.String(), w.buys)
		reach, err := maker.DeletionReach(ctx, w.org)
		require.NoError(t, err)
		require.NoError(t, maker.BeginDeletion(ctx, w.org, org.Confirm(reach, nil)))
		require.NoError(t, askServices(ctx, maker, w.org))
		var both sync.WaitGroup
		both.Go(func() { assert.NoError(t, maker.DeleteOrg(ctx, w.org)) })
		both.Go(func() { assert.NoError(t, w.erased(w.on)) })
		both.Wait()
		assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM store_orders`))
		assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM store_order_messages`))
	}
}

// TestOrderSealing_AnOrderPlacedAsItsOrganizationGoes deletes an
// organization while an order of its bot is on its way in. The deletion
// waits for it and leaves it to its maker, and once the organization is
// gone an order of its bot is refused.
func TestOrderSealing_AnOrderPlacedAsItsOrganizationGoes(t *testing.T) {
	ctx := context.Background()
	w := newWordWorld(t, "wordsrace")
	theirs, by := w.buyer()
	draft := product.OrderDraft{Title: "A mug", Request: secret, For: product.ForMe}
	// The key is made and open by then, so that the order is placed in one run.
	first, err := w.on.shop.Place(ctx, w.pid, by, draft, by)
	require.NoError(t, err)
	reach, err := w.orgs.DeletionReach(ctx, theirs)
	require.NoError(t, err)
	require.NoError(t, w.orgs.BeginDeletion(ctx, theirs, org.Confirm(reach, nil)))
	require.NoError(t, askServices(ctx, w.orgs, theirs))
	holding, err := w.pool.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = holding.Rollback(context.Background()) })
	_, err = holding.Exec(ctx, `SELECT 1 FROM products WHERE id = $1 FOR UPDATE`, w.pid)
	require.NoError(t, err)
	waits := func(query string) {
		t.Helper()
		require.Eventually(t, func() bool {
			return countRows(t, w.pool, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock' AND query LIKE '%'||$1||' %'`, query) > 0
		}, 10*time.Second, 10*time.Millisecond, query)
	}

	var both sync.WaitGroup
	var placed product.Order
	both.Go(func() {
		var err error
		placed, err = w.on.shop.Place(ctx, w.pid, by, draft, by)
		assert.NoError(t, err)
	})
	waits("LockPublished")
	both.Go(func() { assert.NoError(t, w.orgs.DeleteOrg(ctx, theirs)) })
	waits("HoldOrg")
	require.NoError(t, holding.Rollback(ctx))
	both.Wait()

	for _, id := range []string{first.ID, placed.ID} {
		got, err := w.on.shop.Order(ctx, id)
		require.NoError(t, err)
		assert.Equal(t, secret, got.Request)
	}
	assert.Equal(t, 2, countRows(t, w.pool, `SELECT count(*) FROM store_orders WHERE with_maker AND key_version > 0`))
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM cowork_space_keys WHERE owner_grn = $1`, theirs.String()))

	_, err = w.on.shop.Place(ctx, w.pid, by, draft, by)
	assert.ErrorIs(t, err, product.ErrOrdererGone)
	require.NoError(t, w.erased(w.on))
	_, err = w.on.shop.Place(ctx, w.pid, w.buys, draft, w.buys)
	assert.ErrorIs(t, err, product.ErrOrdererGone)
}

// TestOrderSealing_TwoThatOrderedOfEachOtherAreDeletedAtOnce holds that
// neither of the two waits for the other with some of its orders in hand,
// whether words are sealed or not.
func TestOrderSealing_TwoThatOrderedOfEachOtherAreDeletedAtOnce(t *testing.T) {
	ctx := context.Background()
	for i := range 6 {
		w := newWordWorld(t, "wordsmutual")
		s, orgs := w.on, orgsWith(w.pool, w.on.docs)
		if i%2 == 1 {
			s, orgs = w.off, orgsWith(w.pool, w.off.docs)
		}
		theirs, theirBot := w.buyer()
		theirPid := s.sells(t, theirs, w.maker)
		ours := grn.New(w.org.Identifier, "bot", "reg-seller").String()
		draft := product.OrderDraft{Title: "A mug", Request: secret, For: product.ForMe}
		for range 15 {
			_, err := s.shop.Place(ctx, w.pid, theirBot, draft, theirBot)
			require.NoError(t, err)
			_, err = s.shop.Place(ctx, theirPid, ours, draft, ours)
			require.NoError(t, err)
		}
		for _, g := range []grn.GRN{w.org, theirs} {
			reach, err := orgs.DeletionReach(ctx, g)
			require.NoError(t, err)
			require.NoError(t, orgs.BeginDeletion(ctx, g, org.Confirm(reach, nil)))
			require.NoError(t, askServices(ctx, orgs, g))
		}
		var both sync.WaitGroup
		both.Go(func() { assert.NoError(t, orgs.DeleteOrg(ctx, w.org)) })
		both.Go(func() { assert.NoError(t, orgs.DeleteOrg(ctx, theirs)) })
		both.Wait()
		assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM store_orders`))
	}
}

// lostRoot is a root key that is gone: it opens nothing and wraps nothing.
type lostRoot struct{ seal.Root }

func (lostRoot) Wrap(context.Context, []byte) (string, error) {
	return "", errorx.New(errorx.KindUnavailable, "there is no root key")
}

func (lostRoot) Unwrap(context.Context, string) ([]byte, error) {
	return nil, errorx.New(errorx.KindDataLoss, "it does not open")
}

// TestOrderSealing_TheErasingWaitsForTheRootKey erases an account while
// the root key is out of reach, and while it is gone, which is told from a
// key that is broken. Nothing of the account goes, and it does once the
// root key is back.
func TestOrderSealing_TheErasingWaitsForTheRootKey(t *testing.T) {
	away := &watchedRoot{Root: fileRoot(t)}
	away.down.Store(true)
	for name, root := range map[string]seal.Root{"away": away, "lost": lostRoot{}} {
		t.Run(name, func(t *testing.T) {
			w := newWordWorld(t, "wordswait")
			order := w.order(w.on, secret)
			w.says(w.on, order, secret+" said")

			without := wordServerOver(t, w.pool, seal.NewKeyring(root))
			_, err := without.shop.Order(context.Background(), order)
			assert.True(t, errorx.IsKind(err, errorx.KindUnavailable), "no order says nothing: %v", err)
			err = w.erased(without)
			assert.True(t, errorx.IsKind(err, errorx.KindUnavailable), "%v", err)
			assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM users WHERE grn = $1`, w.buys))
			assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM cowork_space_keys WHERE owner_grn = $1`, w.buys))
			assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM store_orders WHERE with_maker`))
			assert.Equal(t, []string{secret + " said"}, w.bodies(w.on, order))

			require.NoError(t, w.erased(w.afresh()))
			assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM users WHERE grn = $1`, w.buys))
			assert.Equal(t, []string{secret + " said"}, w.bodies(w.on, order))
		})
	}
}

// TestOrderSealing_AKeyThatDoesNotOpen breaks the key of one side. Whoever
// placed an order is erased all the same, and what of it nobody could read
// goes; the maker's has to open for the deletion to end, and a new version
// of it does.
func TestOrderSealing_AKeyThatDoesNotOpen(t *testing.T) {
	ctx := context.Background()
	t.Run("of who placed it", func(t *testing.T) {
		w := newWordWorld(t, "wordsbroken")
		order, delivered := w.order(w.on, secret), w.order(w.on, secret)
		w.says(w.on, order, secret)
		w.brokenKey(w.buys)
		cold := w.afresh()
		assert.Equal(t, []string{""}, w.bodies(cold, order))
		placed, err := cold.shop.Order(ctx, order)
		require.NoError(t, err)
		assert.Empty(t, placed.Request)

		require.NoError(t, w.erased(cold))
		assert.Empty(t, w.bodies(cold, order), "what nobody could read is not left")
		w.says(cold, order, secret+" after")
		assert.Equal(t, []string{secret + " after"}, w.bodies(cold, order))
		w.finishes(cold, delivered, secret+" result")
		placed, err = cold.shop.Order(ctx, delivered)
		require.NoError(t, err)
		assert.Equal(t, [2]string{"", secret + " result"}, [2]string{placed.Request, placed.Result})
	})
	t.Run("of its maker", func(t *testing.T) {
		w := newWordWorld(t, "wordsbroken")
		order := w.order(w.on, secret)
		w.brokenKey(w.org.String())
		cold := w.afresh()
		err := w.erased(cold)
		require.True(t, errorx.IsKind(err, errorx.KindUnavailable), "%v", err)
		assert.ErrorContains(t, err, w.org.String(), "it names whose key")
		assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM users WHERE grn = $1`, w.buys))

		out, err := coworkCommand(t, os.Getenv("GARAM_TEST_DATABASE_URL"))("rotate", "--owner", w.org.String())
		require.NoError(t, err, out)
		require.NoError(t, w.erased(cold))
		placed, err := cold.shop.Order(ctx, order)
		require.NoError(t, err)
		assert.Equal(t, secret, placed.Request)
	})
}

// TestOrderSealing_WhatDoesNotOpenIsNotLeft breaks one message and the
// request of an order. The maker delivers, and what was asked stays as it
// is in the row; as who placed it is erased, what does not open goes and
// the rest stays.
func TestOrderSealing_WhatDoesNotOpenIsNotLeft(t *testing.T) {
	ctx := context.Background()
	w := newWordWorld(t, "wordstorn")
	order := w.order(w.on, secret)
	w.says(w.on, order, secret+" one")
	w.says(w.on, order, secret+" two")
	w.breaks("store_orders", "request", `id = $1`, order)
	w.breaks("store_order_messages", "body", `id = (SELECT id FROM store_order_messages ORDER BY at LIMIT 1)`)
	asked := func() (kept []byte) {
		require.NoError(t, w.pool.QueryRow(ctx, `SELECT request_sealed FROM store_orders WHERE id = $1`, order).Scan(&kept))
		return kept
	}
	before := asked()

	w.finishes(w.on, order, secret+" result")
	assert.Equal(t, before, asked())
	assert.Equal(t, []string{"", secret + " two"}, w.bodies(w.on, order))

	require.NoError(t, w.erased(w.on))
	assert.Equal(t, []string{secret + " two"}, w.bodies(w.on, order))
	placed, err := w.on.shop.Order(ctx, order)
	require.NoError(t, err)
	assert.Equal(t, [2]string{"", secret + " result"}, [2]string{placed.Request, placed.Result})
}
