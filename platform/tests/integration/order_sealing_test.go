package integration_test

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	accountpg "github.com/garamsh/garam-server/platform/internal/account/postgres"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/product"
	"github.com/garamsh/garam/lib/grn"
)

// erased has s erase the account of who placed the orders, which is due.
func (w wordWorld) erased(s wordServer) error {
	w.t.Helper()
	execSQL(w.t, w.pool, `UPDATE users SET deletion_requested_at = now() - interval '8 days', deletion_due_at = now() - interval '1 day' WHERE grn = $1`, w.buys)
	return accountpg.New(w.pool, s.docs).WithCowork(documentpg.EraseEventsOf).Erase(context.Background(), w.sender)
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
	theirs := grn.Org("wordsbuyer")
	require.NoError(t, w.orgs.CreateOrg(ctx, org.NewOrganization(theirs, "Buyer"), org.NewMembership(theirs, w.owner, org.RoleOwner)))
	by := grn.New(theirs.Identifier, "bot", "reg-buyer").String()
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
		maker := orgpg.New(w.pool).WithKeys(w.on.docs)
		execSQL(t, w.pool, `DELETE FROM org_members WHERE org_grn = $1 AND user_grn = $2`, w.org.String(), w.buys)
		reach, err := maker.DeletionReach(ctx, w.org)
		require.NoError(t, err)
		require.NoError(t, maker.BeginDeletion(ctx, w.org, org.Confirm(reach, nil)))
		var both sync.WaitGroup
		both.Go(func() { assert.NoError(t, maker.DeleteOrg(ctx, w.org)) })
		both.Go(func() { assert.NoError(t, w.erased(w.on)) })
		both.Wait()
		assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM store_orders`))
		assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM store_order_messages`))
	}
}
