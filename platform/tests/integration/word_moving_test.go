package integration_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	accountpg "github.com/garamsh/garam-server/platform/internal/account/postgres"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/product"
	"github.com/garamsh/garam-server/platform/internal/seat"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// fills has s write a row and more of every table of words, and answers
// the order.
func (w wordWorld) fills(s wordServer) string {
	w.t.Helper()
	ctx := context.Background()
	b := w.offers(s, "Reader", secret+" soul")
	_, err := s.regs.Approve(ctx, b, 1)
	require.NoError(w.t, err)
	w.offers(s, "Asks", secret+" asked")
	desk, err := s.seats.Create(ctx, w.org, w.owner, seat.Draft{Terms: seat.Terms{Name: "Desk", Instructions: secret + " desk one"}})
	require.NoError(w.t, err)
	_, err = s.seats.ChangeTerms(ctx, w.org, desk.GRN, w.owner, 1, seat.Terms{Name: "Desk", Instructions: secret + " desk two"})
	require.NoError(w.t, err)
	w.declares(s, "one", secret+" first")
	w.declares(s, "one", secret+" second")
	w.declares(s, "gone", secret+" gone")
	_, err = s.bots.Tombstone(ctx, w.cluster, "gone")
	require.NoError(w.t, err)
	order := w.order(s, secret+" request")
	w.says(s, order, secret+" said")
	w.finishes(s, order, secret+" result")
	return order
}

// besideWords is everything the database holds but what a pass may
// change: the columns of the words, and the space keys.
func besideWords(t *testing.T, p *pgxpool.Pool) map[string]string {
	t.Helper()
	rows, err := p.Query(t.Context(), `SELECT table_name::text FROM information_schema.tables
		WHERE table_schema = 'public' AND table_type = 'BASE TABLE' AND table_name <> 'cowork_space_keys'`)
	require.NoError(t, err)
	var tables []string
	for rows.Next() {
		var name string
		require.NoError(t, rows.Scan(&name))
		tables = append(tables, name)
	}
	require.NoError(t, rows.Err())
	out := map[string]string{}
	for _, table := range tables {
		var all string
		require.NoError(t, p.QueryRow(t.Context(), `SELECT coalesce(string_agg(r, E'\n' ORDER BY r), '') FROM (SELECT (to_jsonb(x)
			- '{key_version,soul,soul_sealed,instructions,instructions_sealed,sealed_for,object,object_sealed,request,request_sealed,result,result_sealed,body,body_sealed,content,content_sealed}'::text[])::text AS r
			FROM `+table+` x) y`).Scan(&all))
		out[table] = all
	}
	return out
}

// TestWordMoving_ChangesTheFormOfARowAndNothingElse seals rows written in
// plaintext, one and more of every table: each reads as it did, a
// connector is handed the same bytes and no change of its log, and no
// other value or row of the database is written. A pass of a server with
// the setting off leaves them.
func TestWordMoving_ChangesTheFormOfARowAndNothingElse(t *testing.T) {
	ctx := context.Background()
	w := newWordWorld(t, "movesall")
	order := w.fills(w.off)
	// The first pass makes the organization's key whatever it seals.
	require.NoError(t, w.off.docs.Seal(ctx))
	assert.ElementsMatch(t, wordTables, found(t, w.pool, secret), "the setting is off")
	left, err := w.on.docs.Unsealed(ctx)
	require.NoError(t, err)
	for _, table := range wordTables {
		assert.Positive(t, left[table], table)
	}
	left, err = w.off.docs.Unsealed(ctx)
	require.NoError(t, err)
	assert.NotContains(t, left, "registered_bots")

	whole, last := w.handed(w.off, "one")
	head := "c.4"
	before := besideWords(t, w.pool)
	require.NoError(t, w.on.docs.Seal(ctx))

	assert.Empty(t, found(t, w.pool, secret))
	assert.Equal(t, before, besideWords(t, w.pool))
	left, err = w.on.docs.Unsealed(ctx)
	require.NoError(t, err)
	assert.Zero(t, total(left))
	for _, s := range []wordServer{w.on, w.off} {
		gotWhole, gotLast := w.handed(s, "one")
		assert.Equal(t, [2]string{string(whole), string(last)}, [2]string{string(gotWhole), string(gotLast)})
		page, err := s.bots.DeclarationPage(ctx, w.cluster, &head, 100)
		require.NoError(t, err)
		assert.Empty(t, page.Changes, "nobody declared anything")
		placed, err := s.shop.Order(ctx, order)
		require.NoError(t, err)
		assert.Equal(t, [2]string{secret + " request", secret + " result"}, [2]string{placed.Request, placed.Result})
		assert.Equal(t, []string{secret + " said"}, w.bodies(s, order))
		assert.Equal(t, secret+" result", w.item(s, order).Content)
		all, err := s.regs.ListAll(ctx, w.org)
		require.NoError(t, err)
		var souls []string
		for _, b := range all {
			souls = append(souls, soulOf(t, s.regs, b.GRN))
		}
		assert.ElementsMatch(t, []string{secret + " soul", secret + " asked"}, souls)
	}
	states, err := w.on.docs.Check(ctx)
	require.NoError(t, err)
	for _, state := range states {
		assert.Zero(t, state.Plain+state.Unopened, state.Table)
	}
}

// TestWordMoving_GoesOnWhereItStopped cuts a pass in its second batch.
// Passes of several processes then take what is left: no row is missed,
// and none that is sealed is written again.
func TestWordMoving_GoesOnWhereItStopped(t *testing.T) {
	ctx := context.Background()
	w := newWordWorld(t, "movesstop")
	order := w.order(w.off, secret)
	want := make([]string, 250)
	for i := range want {
		want[i] = fmt.Sprintf("%s %d", secret, i)
		w.says(w.off, order, want[i])
	}
	stopped, cancel := context.WithCancel(ctx)
	defer cancel()
	cut := &cutAfter{statement: "UPDATE store_order_messages", left: 150, cancel: cancel}
	cutting := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) { cfg.ConnConfig.Tracer = cut })
	require.Error(t, wordServerOver(t, cutting, spaceKeys(t)).docs.Seal(stopped))
	left, err := w.on.docs.Unsealed(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 150, left["store_order_messages"], "the batch that was cut stays as it was")

	sealed := func() (out string) {
		t.Helper()
		require.NoError(t, w.pool.QueryRow(ctx, `SELECT string_agg(id::text || encode(body_sealed, 'hex'), ',' ORDER BY id)
			FROM store_order_messages WHERE id = ANY($1)`, sealedFirst(t, w.pool)).Scan(&out))
		return out
	}
	execSQL(t, w.pool, `CREATE TABLE moved_first AS SELECT id FROM store_order_messages WHERE key_version > 0`)
	t.Cleanup(func() { execSQL(t, w.pool, `DROP TABLE IF EXISTS moved_first`) })
	first := sealed()
	var g errgroup.Group
	for range 4 {
		g.Go(func() error { return wordServerOver(t, w.pool, spaceKeys(t)).docs.Seal(ctx) })
	}
	require.NoError(t, g.Wait())
	require.NoError(t, w.on.docs.Seal(ctx), "a row another process held is the next pass's")
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM store_order_messages WHERE key_version <> 1`))
	assert.Equal(t, first, sealed(), "what was sealed was not sealed again")
	assert.Equal(t, want, w.bodies(w.off, order))
}

func sealedFirst(t *testing.T, p *pgxpool.Pool) []uuid.UUID {
	t.Helper()
	rows, err := p.Query(t.Context(), `SELECT id FROM moved_first ORDER BY id`)
	require.NoError(t, err)
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		require.NoError(t, rows.Scan(&id))
		out = append(out, id)
	}
	require.NoError(t, rows.Err())
	require.Len(t, out, 100)
	return out
}

// TestWordMoving_AServerWithTheSettingOffReadsOnMeanwhile has a server
// that writes plaintext, as every one of the release before does, write
// and read each text again while passes seal it.
func TestWordMoving_AServerWithTheSettingOffReadsOnMeanwhile(t *testing.T) {
	ctx := context.Background()
	w := newWordWorld(t, "movesbeside")
	order := w.order(w.off, secret)
	desk, err := w.off.seats.Create(ctx, w.org, w.owner, seat.Draft{Terms: seat.Terms{Name: "Desk", Instructions: secret + " 1"}})
	require.NoError(t, err)
	offered := w.offers(w.off, "Reader", secret+" 0")

	passes, stop := context.WithCancel(ctx)
	defer stop()
	var g errgroup.Group
	for range 2 {
		g.Go(func() error {
			for passes.Err() == nil {
				if err := w.on.docs.Seal(ctx); err != nil {
					return err
				}
			}
			return nil
		})
	}
	var said []string
	for i := 1; i <= 25; i++ {
		text := fmt.Sprintf("%s %d", secret, i)
		w.declares(w.off, "one", text)
		_, err := w.off.regs.ReviseSoul(ctx, offered, text)
		require.NoError(t, err)
		w.says(w.off, order, text)
		said = append(said, text)
		item := w.item(w.off, order)
		_, err = w.off.shop.ChangeItem(ctx, w.org, item.ID, item.Title, text)
		require.NoError(t, err)
		if i > 1 {
			_, err = w.off.seats.ChangeTerms(ctx, w.org, desk.GRN, w.owner, i-1, seat.Terms{Name: "Desk", Instructions: text})
			require.NoError(t, err)
		}

		whole, last := w.handed(w.off, "one")
		assert.Contains(t, string(whole), `"`+text+`"`)
		assert.Equal(t, string(whole), string(last))
		assert.Equal(t, text, soulOf(t, w.off.regs, offered))
		assert.Equal(t, said, w.bodies(w.off, order))
		assert.Equal(t, text, w.item(w.off, order).Content)
		held, err := w.off.seats.Get(ctx, w.org, desk.GRN)
		require.NoError(t, err)
		assert.Equal(t, text, held.Last.Instructions)
	}
	stop()
	require.NoError(t, g.Wait())
	require.NoError(t, w.on.docs.Seal(ctx))
	assert.Empty(t, found(t, w.pool, secret))
	assert.Equal(t, said, w.bodies(w.off, order))
}

// TestWordMoving_AnAccountIsErasedMeanwhile erases those who placed
// orders while passes seal their words. No order is lost, and none is
// left under a key that went with its account.
func TestWordMoving_AnAccountIsErasedMeanwhile(t *testing.T) {
	ctx := context.Background()
	w := newWordWorld(t, "moveserase")
	type buyer struct {
		who    grn.GRN
		orders []string
	}
	buyers := make([]buyer, 6)
	for i := range buyers {
		b := &buyers[i]
		b.who = grnOf("user", fmt.Sprintf("moveserase-%d", i))
		require.NoError(t, w.users.Create(ctx, user.New(b.who, "Buyer")))
		for n := range 5 {
			o, err := w.off.shop.Place(ctx, w.pid, b.who.String(), product.OrderDraft{Title: "A mug", Request: fmt.Sprintf("%s %d %d", secret, i, n), For: product.ForMe}, b.who.String())
			require.NoError(t, err)
			b.orders = append(b.orders, o.ID)
			for m := range 12 {
				w.says(w.off, o.ID, fmt.Sprintf("%s %d %d %d", secret, i, n, m))
			}
		}
		execSQL(t, w.pool, `UPDATE users SET deletion_requested_at = now() - interval '8 days', deletion_due_at = now() - interval '1 day' WHERE grn = $1`, b.who.String())
	}
	passes, stop := context.WithCancel(ctx)
	defer stop()
	var moving, erasing errgroup.Group
	for range 2 {
		moving.Go(func() error {
			for passes.Err() == nil {
				if err := w.on.docs.Seal(ctx); err != nil {
					return err
				}
			}
			return nil
		})
	}
	for _, b := range buyers {
		erasing.Go(func() error {
			return accountpg.New(w.pool, w.on.docs).WithCowork(documentpg.EraseEventsOf).Erase(ctx, b.who)
		})
	}
	require.NoError(t, erasing.Wait())
	stop()
	require.NoError(t, moving.Wait())
	require.NoError(t, w.on.docs.Seal(ctx))

	assert.Empty(t, found(t, w.pool, secret))
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM store_orders WHERE NOT with_maker OR key_version = 0`))
	for i, b := range buyers {
		for n, id := range b.orders {
			o, err := w.off.shop.Order(ctx, id)
			require.NoError(t, err)
			assert.Equal(t, fmt.Sprintf("%s %d %d", secret, i, n), o.Request)
			var want []string
			for m := range 12 {
				want = append(want, fmt.Sprintf("%s %d %d %d", secret, i, n, m))
			}
			assert.Equal(t, want, w.bodies(w.off, id))
		}
	}
}

// TestWordMoving_AnOrganizationIsDeletedMeanwhile deletes the maker, the
// organization of the bots and the seats, while passes seal its words.
// Its rows are gone, and the orders it was sent are sealed for those who
// placed them.
func TestWordMoving_AnOrganizationIsDeletedMeanwhile(t *testing.T) {
	ctx := context.Background()
	w := newWordWorld(t, "movesdelete")
	w.fills(w.off)
	orders := make([]string, 40)
	for i := range orders {
		orders[i] = w.order(w.off, secret)
		for range 5 {
			w.says(w.off, orders[i], secret)
		}
	}
	passes, stop := context.WithCancel(ctx)
	defer stop()
	var g errgroup.Group
	for range 2 {
		g.Go(func() error {
			for passes.Err() == nil {
				if err := w.on.docs.Seal(ctx); err != nil {
					return err
				}
			}
			return nil
		})
	}
	require.NoError(t, deleteOrg(ctx, w.orgs, w.org))
	stop()
	require.NoError(t, g.Wait())
	require.NoError(t, w.on.docs.Seal(ctx))

	assert.Empty(t, found(t, w.pool, secret))
	assert.Zero(t, countRows(t, w.pool, `SELECT (SELECT count(*) FROM bot_seats) + (SELECT count(*) FROM registered_bots) + (SELECT count(*) FROM product_items)`))
	assert.Equal(t, 41, countRows(t, w.pool, `SELECT count(*) FROM store_orders WHERE key_version > 0 AND NOT with_maker`))
	for _, id := range orders {
		assert.Equal(t, []string{secret, secret, secret, secret, secret}, w.bodies(w.off, id))
	}
}

// TestWordMoving_SettlesWhoseAnOrderIsFirst has an earlier release erase
// those who placed orders and say nothing of whose these are. A pass
// seals one for its maker and deletes one whose maker is gone too.
func TestWordMoving_SettlesWhoseAnOrderIsFirst(t *testing.T) {
	ctx := context.Background()
	w := newWordWorld(t, "movesettles")
	kept, nobodys := w.order(w.off, secret+" kept"), w.order(w.off, secret+" nobodys")
	w.says(w.off, kept, secret)
	w.says(w.off, nobodys, secret)
	execSQL(t, w.pool, `UPDATE store_orders SET maker_org_grn = NULL, deleted_maker = 'x', product_id = NULL, item_id = NULL WHERE id = $1`, nobodys)
	execSQL(t, w.pool, `DELETE FROM org_members WHERE user_grn = $1`, w.buys)
	execSQL(t, w.pool, `DELETE FROM users WHERE grn = $1`, w.buys)
	require.NoError(t, w.off.docs.Seal(ctx))
	require.Equal(t, 2, countRows(t, w.pool, `SELECT count(*) FROM store_orders WHERE NOT with_maker AND key_version = 0`), "the setting is off")

	require.NoError(t, w.on.docs.Seal(ctx))

	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM store_orders WHERE with_maker AND key_version > 0`))
	assert.Equal(t, []string{secret}, w.bodies(w.on, kept))
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM store_orders WHERE id = $1`, nobodys))
	assert.Empty(t, found(t, w.pool, secret))
	left, err := w.on.docs.Unsealed(ctx)
	require.NoError(t, err)
	assert.Zero(t, total(left))
}

// TestWordMoving_TheCommandsSayWhatIsLeft runs the commands of a
// deployment as it turns the setting on.
func TestWordMoving_TheCommandsSayWhatIsLeft(t *testing.T) {
	w := newWordWorld(t, "movescli")
	w.fills(w.off)
	run := coworkCommand(t, os.Getenv("GARAM_TEST_DATABASE_URL"))
	_, err := run("seal")
	require.NoError(t, err)
	_, err = run("check")
	require.NoError(t, err, "nothing is missed while the setting is off")

	t.Setenv("GARAM_SEAL_WORDS", "true")
	out, err := run("status")
	require.NoError(t, err)
	assert.Regexp(t, `registered_bots: 2 rows in plaintext\n`, out)
	assert.NotContains(t, out, "GARAM_SEAL_WORDS")
	out, err = run("check")
	assert.True(t, errorx.IsKind(err, errorx.KindFailedPrecondition), "%v", err)
	assert.Contains(t, out, "registered_bots: 2 rows, 2 in plaintext")
	_, err = run("seal")
	require.NoError(t, err)
	_, err = run("check")
	require.NoError(t, err)
	out, err = run("status")
	require.NoError(t, err)
	for _, table := range wordTables {
		assert.Contains(t, out, table+": 0 rows in plaintext\n")
	}
	assert.False(t, strings.Contains(out, secret))
}
