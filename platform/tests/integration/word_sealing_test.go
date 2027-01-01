package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	accountpg "github.com/garamsh/garam-server/platform/internal/account/postgres"
	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/product"
	productpg "github.com/garamsh/garam-server/platform/internal/product/postgres"
	"github.com/garamsh/garam-server/platform/internal/registration"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/seat"
	seatpg "github.com/garamsh/garam-server/platform/internal/seat/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// wordServer is a server as it reads and writes the words: one that
// seals them, or one of the same release that does not yet.
type wordServer struct {
	docs  *documentpg.Store
	regs  *registrationpg.Store
	seats *seatpg.Store
	bots  *botpg.Store
	shop  *productpg.Store
}

func wordServerOver(t *testing.T, p *pgxpool.Pool, ring *seal.Keyring) wordServer {
	t.Helper()
	docs := documentpg.New(p, yjsEngine(t), ring)
	return wordServer{docs, registrationpg.New(p, docs), seatpg.New(p, docs), botpg.New(p, docs), productpg.New(p, docs)}
}

// wordWorld is an organization with a cluster, a product, and a server
// of each kind over it.
type wordWorld struct {
	registrationWorld
	t           *testing.T
	cluster     grn.GRN
	pid         string
	on, off     wordServer
	onRoot      *watchedRoot
	maker, buys string
}

func newWordWorld(t *testing.T, name string) wordWorld {
	t.Helper()
	ctx := context.Background()
	w := wordWorld{registrationWorld: newRegistrationWorld(t, name), t: t, onRoot: &watchedRoot{Root: fileRoot(t)}}
	w.on = wordServerOver(t, w.pool, seal.NewKeyring(w.onRoot).SealingWords(true))
	w.off = wordServerOver(t, w.pool, seal.NewKeyring(fileRoot(t)))
	w.cluster = instancesOf(t, w.pool, connectorIn(t, w.pool, name), 1)[0]
	w.maker, w.buys = w.owner.String(), w.sender.String()
	p, err := w.off.shop.Create(ctx, w.org, product.Draft{Name: "mugs", Manager: w.maker})
	require.NoError(t, err)
	w.pid = p.ID
	_, err = w.off.shop.AddProcess(ctx, w.org, p.ID, product.ProcessDraft{Name: "Make", Owner: w.maker})
	require.NoError(t, err)
	_, err = w.off.shop.Promote(ctx, w.org, p.ID, product.Promotion{Title: "Blue mugs", Summary: "Made to order"})
	require.NoError(t, err)
	_, err = w.off.shop.Publish(ctx, w.org, p.ID, true)
	require.NoError(t, err)
	return w
}

func (w wordWorld) order() string {
	w.t.Helper()
	o, err := w.off.shop.Place(context.Background(), w.pid, w.buys, product.OrderDraft{Title: "A mug", For: product.ForMe}, w.buys)
	require.NoError(w.t, err)
	return o.ID
}

func (w wordWorld) says(s wordServer, order, body string) {
	w.t.Helper()
	_, err := s.shop.Say(context.Background(), order, product.Message{Author: w.maker, Side: product.Maker, Kind: product.KindMessage, Body: body})
	require.NoError(w.t, err)
}

// saying is a Bot whose role is said, with its members in an order the
// database does not keep.
func saying(t *testing.T, name, said string) bot.DeclaredObject {
	t.Helper()
	o, err := bot.ParseDeclaredObject([]byte(`{"kind":"Bot","spec":{"persona":{"role":"` + said + `"},"agent":{"harness":"claude-code"}},
		"metadata":{"name":"` + name + `","namespace":"team-a"},"apiVersion":"bot.garam.sh/v1alpha1"}`))
	require.NoError(t, err)
	return o
}

func (w wordWorld) declares(s wordServer, id, said string) {
	w.t.Helper()
	_, _, err := s.bots.Declare(context.Background(), w.cluster, id, saying(w.t, id, said))
	require.NoError(w.t, err)
}

// handed is what a connector is given under id, from the whole and from
// the log.
func (w wordWorld) handed(s wordServer, id string) (whole, last json.RawMessage) {
	w.t.Helper()
	all, err := s.bots.DeclarationPage(context.Background(), w.cluster, nil, 100)
	require.NoError(w.t, err)
	start := "c.0"
	log, err := s.bots.DeclarationPage(context.Background(), w.cluster, &start, 100)
	require.NoError(w.t, err)
	for _, c := range all.Changes {
		if c.ID == id {
			whole = c.Object
		}
	}
	for _, c := range log.Changes {
		if c.ID == id {
			last = c.Object
		}
	}
	return whole, last
}

func (w wordWorld) bodies(s wordServer, order string) []string {
	w.t.Helper()
	got, err := s.shop.Messages(context.Background(), order)
	require.NoError(w.t, err)
	out := make([]string, len(got))
	for i, m := range got {
		out[i] = m.Body
	}
	return out
}

// TestWordSealing_IsOffUntilItIsSet writes each word with a server that
// was told nothing, and finds every one in plaintext and no space key
// made for it.
func TestWordSealing_IsOffUntilItIsSet(t *testing.T) {
	ctx := context.Background()
	w := newWordWorld(t, "wordsoff")
	_, err := w.off.regs.Request(ctx, w.org, w.sender, registration.Offer{Name: "Reader", Soul: secret, Isolation: registration.IsolationOnThisPC})
	require.NoError(t, err)
	w.declares(w.off, "off", secret)
	w.says(w.off, w.order(), secret)
	for _, table := range wordTables {
		assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM `+table+` WHERE key_version > 0`), table)
	}
	assert.ElementsMatch(t, wordTables, found(t, w.pool, secret))
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM cowork_space_keys WHERE owner_grn = ANY($1)`, []string{w.org.String(), w.buys}))
}

// TestWordSealing_ServersWithAndWithoutItReadEachOther writes each word
// with either server and over what the other wrote. Both read what was
// written last, a row holds one form of it, and what a connector is
// handed is the same bytes of either.
func TestWordSealing_ServersWithAndWithoutItReadEachOther(t *testing.T) {
	ctx := context.Background()
	w := newWordWorld(t, "wordsboth")
	for name, s := range map[string]struct{ first, then wordServer }{
		"sealed and then plain": {w.on, w.off}, "plain and then sealed": {w.off, w.on},
	} {
		t.Run(name, func(t *testing.T) {
			id := strings.ReplaceAll(name, " ", "-")
			w.declares(s.first, id, "first "+secret)
			w.declares(s.then, id, "then "+secret)
			whole, last := w.handed(w.on, id)
			assert.Contains(t, string(whole), "then "+secret)
			assert.Equal(t, string(whole), string(last))
			byOther, _ := w.handed(w.off, id)
			assert.Equal(t, string(whole), string(byOther))

			desk, err := s.first.seats.Create(ctx, w.org, w.owner, seat.Draft{Terms: seat.Terms{Name: "Desk", Instructions: "first " + secret}})
			require.NoError(t, err)
			_, err = s.then.seats.ChangeTerms(ctx, w.org, desk.GRN, w.owner, 1, seat.Terms{Name: "Desk", Instructions: "then " + secret})
			require.NoError(t, err)
			offered, err := s.first.regs.Request(ctx, w.org, w.sender, registration.Offer{
				Name: "Reader", Soul: "first " + secret, Isolation: registration.IsolationOnThisPC,
			})
			require.NoError(t, err)
			assert.Equal(t, "first "+secret, offered.Soul)
			_, err = s.then.regs.ReviseSoul(ctx, offered.GRN, "then "+secret)
			require.NoError(t, err)
			order := w.order()
			w.says(s.first, order, "first "+secret)
			w.says(s.then, order, "then "+secret)

			for _, reads := range []wordServer{w.on, w.off} {
				got, err := reads.seats.Get(ctx, w.org, desk.GRN)
				require.NoError(t, err)
				assert.Equal(t, "then "+secret, got.Last.Instructions)
				held, err := reads.regs.Get(ctx, offered.GRN)
				require.NoError(t, err)
				assert.Equal(t, "then "+secret, held.Soul)
				copied, err := reads.seats.Get(ctx, w.org, seatOfBot(t, w.pool, offered.GRN))
				require.NoError(t, err)
				assert.Equal(t, "then "+secret, copied.Last.Instructions, "the database copied it to the seat")
				assert.Equal(t, []string{"first " + secret, "then " + secret}, w.bodies(reads, order))
			}
		})
	}

	// The bytes are those the column itself gives an object.
	w.declares(w.on, "bytes", secret)
	w.declares(w.off, "bytes-plain", secret)
	sealed, _ := w.handed(w.on, "bytes")
	plain, _ := w.handed(w.on, "bytes-plain")
	assert.Equal(t, strings.ReplaceAll(string(plain), "bytes-plain", "bytes"), string(sealed))
}

// TestWordSealing_ABotInItsSeatIsToldUnderItsOwnPlace seats a bot and has
// its owner accept new terms: each writes the bot's own copy of them,
// sealed, and the bot is told it.
func TestWordSealing_ABotInItsSeatIsToldUnderItsOwnPlace(t *testing.T) {
	w := newSeatWorld(t, "wordsseated")
	made := w.make(t)
	bot := w.fill(t, w.ask(t, made, w.owner), w.owner).Bot
	told := func(want string) {
		t.Helper()
		held, err := w.store.Get(t.Context(), bot)
		require.NoError(t, err)
		assert.Equal(t, want, held.Soul)
		assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM registered_bots WHERE grn = $1 AND key_version > 0 AND coalesce(soul, '') = ''`, bot.String()))
	}
	told(seatTerms.Instructions)

	_, err := w.seats.ChangeTerms(t.Context(), w.org, made.GRN, w.admin, 1, seat.Terms{Name: "Reader", Job: "Reads", Instructions: secret})
	require.NoError(t, err)
	_, err = w.seats.AnswerTerms(t.Context(), w.org, made.GRN, w.owner, 2, true)
	require.NoError(t, err)
	told(secret)
}

func seatOfBot(t *testing.T, p *pgxpool.Pool, g grn.GRN) grn.GRN {
	t.Helper()
	var address string
	require.NoError(t, p.QueryRow(t.Context(), `SELECT coalesce(seat_grn, (SELECT r.seat_grn FROM bot_seat_requests r WHERE r.bot_grn = b.grn))
		FROM registered_bots b WHERE grn = $1`, g.String()).Scan(&address))
	out, err := grn.Parse(address)
	require.NoError(t, err)
	return out
}

// TestWordSealing_ARegistrationsTextOpensWhereTheDatabaseCopiedIt has the
// database copy a sealed SOUL to a seat on each step that does, and
// rotates the key: the copy opens as what it was sealed for.
func TestWordSealing_ARegistrationsTextOpensWhereTheDatabaseCopiedIt(t *testing.T) {
	ctx := context.Background()
	w := newWordWorld(t, "wordscopied")
	offered, err := w.on.regs.Request(ctx, w.org, w.sender, registration.Offer{Name: "Reader", Soul: secret, Isolation: registration.IsolationOnThisPC})
	require.NoError(t, err)
	// This raises the version the seat stands at and writes no text.
	changed, err := w.on.regs.SetIsolation(ctx, offered.GRN, registration.IsolationIsolated)
	require.NoError(t, err)
	require.Equal(t, 2, changed.SoulVersion)
	desk := seatOfBot(t, w.pool, offered.GRN)
	assert.Equal(t, 2, countRows(t, w.pool, `SELECT count(*) FROM bot_seat_terms WHERE seat_grn = $1 AND key_version = 1 AND sealed_for = $2`,
		desk.String(), offered.GRN.String()))

	keys, err := w.on.docs.SpaceKeys(ctx)
	require.NoError(t, err)
	for _, k := range keys {
		_, err := w.on.docs.Rotate(ctx, k)
		require.NoError(t, err)
	}
	require.NoError(t, w.on.docs.Seal(ctx))
	for _, table := range []string{"registered_bots", "bot_seat_terms"} {
		assert.Zero(t, underVersion(t, w.pool, table, 1), table)
		assert.Positive(t, underVersion(t, w.pool, table, 2), table)
	}
	got, err := w.on.seats.Get(ctx, w.org, desk)
	require.NoError(t, err)
	assert.Equal(t, secret, got.Last.Instructions)
	_, err = w.on.regs.Approve(ctx, offered.GRN, 2)
	require.NoError(t, err)
	mine, err := w.on.seats.Mine(ctx, w.sender, listfilter.Filter{})
	require.NoError(t, err)
	require.Len(t, mine, 1)
	assert.Equal(t, secret, mine[0].Last.Instructions)
}

// TestWordSealing_WhatDoesNotOpenIsNeverNothingToBeTold breaks each
// sealed text and moves one to another row. What tells a bot what it is
// to do is then an error; an order's message alone is empty, as mail is.
func TestWordSealing_WhatDoesNotOpenIsNeverNothingToBeTold(t *testing.T) {
	ctx := context.Background()
	w := newWordWorld(t, "wordsbroken")
	desk, err := w.on.seats.Create(ctx, w.org, w.owner, seat.Draft{Terms: seat.Terms{Name: "Desk", Instructions: secret}})
	require.NoError(t, err)
	_, err = w.on.seats.ChangeTerms(ctx, w.org, desk.GRN, w.owner, 1, seat.Terms{Name: "Desk", Instructions: "then"})
	require.NoError(t, err)
	offered, err := w.on.regs.Request(ctx, w.org, w.sender, registration.Offer{Name: "Reader", Soul: secret, Isolation: registration.IsolationOnThisPC})
	require.NoError(t, err)
	w.declares(w.on, "one", secret)
	w.declares(w.on, "two", "other")
	order := w.order()
	w.says(w.on, order, secret)
	lost := func(err error, what string) {
		t.Helper()
		require.Error(t, err, what)
		assert.True(t, errorx.IsKind(err, errorx.KindDataLoss), "%s: %v", what, err)
		assert.NotContains(t, err.Error(), secret)
	}

	execSQL(t, w.pool, `UPDATE bot_seat_terms SET instructions_sealed = (SELECT instructions_sealed FROM bot_seat_terms WHERE seat_grn = $1 AND version = 1)
		WHERE seat_grn = $1 AND version = 2`, desk.GRN.String())
	_, err = w.on.seats.Get(ctx, w.org, desk.GRN)
	lost(err, "another version's instructions")
	const flip = `_sealed = set_byte(%[1]s_sealed, 20, get_byte(%[1]s_sealed, 20) # 1)`
	broken := func(table, column, where string, args ...any) {
		t.Helper()
		execSQL(t, w.pool, `UPDATE `+table+` SET `+column+strings.ReplaceAll(flip, "%[1]s", column)+` WHERE `+where, args...)
	}
	broken("registered_bots", "soul", "grn = $1", offered.GRN.String())
	_, err = w.on.regs.Get(ctx, offered.GRN)
	lost(err, "a SOUL")
	_, err = w.on.regs.ListAll(ctx, w.org)
	lost(err, "the list with that SOUL")
	owned, err := registrationpg.NewOwners(w.pool).Get(ctx, offered.GRN)
	require.NoError(t, err, "whose the bot is needs no key")
	assert.Equal(t, w.sender, owned.Owner)

	execSQL(t, w.pool, `UPDATE bot_declarations SET object_sealed = (SELECT object_sealed FROM bot_declarations WHERE id = 'two') WHERE id = 'one'`)
	_, err = w.on.bots.GetDeclaration(ctx, w.cluster, "one")
	lost(err, "another bot's declaration")
	_, err = w.on.bots.DeclarationPage(ctx, w.cluster, nil, 100)
	lost(err, "the page with it")
	start := "c.0"
	_, err = w.on.bots.DeclarationPage(ctx, w.cluster, &start, 100)
	require.NoError(t, err, "the log has its own")
	_, err = w.on.bots.Tombstone(ctx, w.cluster, "one")
	require.NoError(t, err, "a bot is taken down without what it was told")

	broken("store_order_messages", "body", "order_id = $1", order)
	assert.Equal(t, []string{""}, w.bodies(w.on, order))
}

// TestWordSealing_WithoutTheRootKeyOnlyWordsWait takes the root key away
// from a server that opened nothing: what it is to seal or open is
// refused and written nowhere, and what needs no word goes on.
func TestWordSealing_WithoutTheRootKeyOnlyWordsWait(t *testing.T) {
	ctx := context.Background()
	w := newWordWorld(t, "wordsdown")
	w.declares(w.on, "one", secret)
	offered, err := w.on.regs.Request(ctx, w.org, w.sender, registration.Offer{Name: "Reader", Soul: secret, Isolation: registration.IsolationOnThisPC})
	require.NoError(t, err)
	root := &watchedRoot{Root: fileRoot(t)}
	root.down.Store(true)
	cold := wordServerOver(t, w.pool, seal.NewKeyring(root).SealingWords(true))

	before := rowsSaying(t, w.pool)
	_, _, err = cold.bots.Declare(ctx, w.cluster, "one", saying(t, "one", "other"))
	assert.True(t, errorx.IsKind(err, errorx.KindUnavailable), "%v", err)
	_, err = cold.regs.ReviseSoul(ctx, offered.GRN, "other")
	assert.True(t, errorx.IsKind(err, errorx.KindUnavailable), "%v", err)
	_, err = cold.bots.GetDeclaration(ctx, w.cluster, "one")
	assert.True(t, errorx.IsKind(err, errorx.KindUnavailable), "%v", err)
	assert.Equal(t, before, rowsSaying(t, w.pool))

	_, err = registrationpg.NewOwners(w.pool).Get(ctx, offered.GRN)
	require.NoError(t, err)
	_, err = cold.bots.Tombstone(ctx, w.cluster, "one")
	require.NoError(t, err)
}

func rowsSaying(t *testing.T, p *pgxpool.Pool) string {
	t.Helper()
	var all string
	require.NoError(t, p.QueryRow(t.Context(), `SELECT concat((SELECT string_agg(to_jsonb(b)::text, ',' ORDER BY grn) FROM registered_bots b),
		(SELECT string_agg(to_jsonb(d)::text, ',' ORDER BY id) FROM bot_declarations d),
		(SELECT string_agg(to_jsonb(c)::text, ',' ORDER BY seq) FROM bot_declaration_changes c))`).Scan(&all))
	return all
}

// TestWordSealing_AnOrdersMessagesStayWithItsMaker erases who placed an
// order, whose key goes with them: the maker reads on, each message
// under the maker's own key, goes on writing, and nothing is left once
// the maker is deleted too. A message written in plaintext stays so.
func TestWordSealing_AnOrdersMessagesStayWithItsMaker(t *testing.T) {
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
			order := w.order()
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
			execSQL(t, w.pool, `UPDATE users SET deletion_requested_at = now() - interval '8 days', deletion_due_at = now() - interval '1 day' WHERE grn = $1`, w.buys)
			require.NoError(t, accountpg.New(w.pool, s.erases(w).docs).Erase(ctx, w.sender))
			require.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM users WHERE grn = $1`, w.buys))
			assert.Zero(t, owners(w.buys))
			assert.Equal(t, said, w.bodies(w.on, order))
			assert.Equal(t, 130, countRows(t, w.pool, `SELECT count(*) FROM store_order_messages WHERE with_maker AND (key_version > 0) = $1`, s.keys))

			w.says(by, order, secret+" after")
			assert.Equal(t, append(said, secret+" after"), w.bodies(w.off, order))
			states, err := w.on.docs.Check(ctx)
			require.NoError(t, err)
			for _, state := range states {
				assert.Zero(t, state.Unopened, state.Table)
			}

			require.NoError(t, deleteOrg(ctx, w.orgs, w.org))
			assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM store_orders WHERE id = $1`, order))
			assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM store_order_messages WHERE order_id = $1`, order), "nobody is left to read them")
		})
	}
}

// TestWordSealing_AMessageOfADeletedMakerStaysWithWhoPlacedTheOrder is the
// other way round: the maker goes first and the orderer reads on, until
// their account is erased.
func TestWordSealing_AMessageOfADeletedMakerStaysWithWhoPlacedTheOrder(t *testing.T) {
	ctx := context.Background()
	w := newWordWorld(t, "wordsmaker")
	order := w.order()
	w.says(w.on, order, secret)
	require.NoError(t, deleteOrg(ctx, w.orgs, w.org))
	assert.Equal(t, []string{secret}, w.bodies(w.on, order))
	execSQL(t, w.pool, `UPDATE users SET deletion_requested_at = now() - interval '8 days', deletion_due_at = now() - interval '1 day' WHERE grn = $1`, w.buys)
	require.NoError(t, accountpg.New(w.pool, w.on.docs).Erase(ctx, w.sender))
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM store_order_messages WHERE order_id = $1`, order))
}

// TestWordSealing_AKeyStaysWhileAWordIsUnderIt deletes the keys as an
// earlier release's pass would, which knows none of these columns.
func TestWordSealing_AKeyStaysWhileAWordIsUnderIt(t *testing.T) {
	ctx := context.Background()
	for name, write := range map[string]func(w wordWorld) string{
		"a SOUL": func(w wordWorld) string {
			_, err := w.on.regs.Request(ctx, w.org, w.sender, registration.Offer{Name: "Reader", Soul: secret, Isolation: registration.IsolationOnThisPC})
			require.NoError(t, err)
			execSQL(t, w.pool, `DELETE FROM bot_seats`)
			return w.org.String()
		},
		"a seat's terms": func(w wordWorld) string {
			_, err := w.on.seats.Create(ctx, w.org, w.owner, seat.Draft{Terms: seat.Terms{Name: "Desk", Instructions: secret}})
			require.NoError(t, err)
			return w.org.String()
		},
		"a declaration": func(w wordWorld) string {
			w.declares(w.on, "one", secret)
			execSQL(t, w.pool, `DELETE FROM bot_declaration_changes`)
			return w.org.String()
		},
		"the log of one": func(w wordWorld) string {
			w.declares(w.on, "one", secret)
			execSQL(t, w.pool, `UPDATE bot_declarations SET object_sealed = NULL, key_version = 0, tombstoned = true`)
			return w.org.String()
		},
		"an order's message": func(w wordWorld) string {
			w.says(w.on, w.order(), secret)
			return w.buys
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWordWorld(t, "wordskept")
			owner := write(w)
			require.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM cowork_space_keys WHERE owner_grn = $1`, owner))
			execSQL(t, w.pool, `DELETE FROM cowork_space_keys`)
			assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM cowork_space_keys WHERE owner_grn = $1`, owner))
			assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM cowork_space_keys WHERE owner_grn <> $1`, owner))
		})
	}
}

// TestWordSealing_GoingBackARelease takes the words out of their sealed
// form by the command, after which the migrations go back and every text
// is where the release before reads it. Before, they refuse to, and that
// release writes nothing over a sealed row.
func TestWordSealing_GoingBackARelease(t *testing.T) {
	ctx := context.Background()
	w := newWordWorld(t, "wordsback")
	desk, err := w.on.seats.Create(ctx, w.org, w.owner, seat.Draft{Terms: seat.Terms{Name: "Desk", Instructions: secret}})
	require.NoError(t, err)
	offered, err := w.on.regs.Request(ctx, w.org, w.sender, registration.Offer{Name: "Reader", Soul: secret, Isolation: registration.IsolationOnThisPC})
	require.NoError(t, err)
	w.declares(w.on, "one", secret)
	order := w.order()
	w.says(w.on, order, secret)
	page, err := w.on.docs.CreateNode(ctx, w.org, w.maker, document.NodeDraft{Title: "kept sealed"})
	require.NoError(t, err)
	assert.Empty(t, found(t, w.pool, secret))

	for _, statement := range []string{
		`UPDATE registered_bots SET soul = 'before'`,
		`UPDATE bot_declarations SET object = '{}'::jsonb`,
	} {
		_, err := w.pool.Exec(ctx, statement)
		assert.ErrorContains(t, err, "_sealed_check", statement)
	}
	down, err := os.ReadFile(downOf(t, "sealed_words"))
	require.NoError(t, err)
	back := func() error {
		tx, err := w.pool.Begin(ctx)
		require.NoError(t, err)
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, string(bytes.TrimSpace(down))); err != nil {
			return err
		}
		for _, text := range []string{
			`SELECT instructions FROM bot_seat_terms WHERE seat_grn = '` + desk.GRN.String() + `'`,
			`SELECT soul FROM registered_bots WHERE grn = '` + offered.GRN.String() + `'`,
			`SELECT object #>> '{spec,persona,role}' FROM bot_declarations WHERE id = 'one'`,
			`SELECT object #>> '{spec,persona,role}' FROM bot_declaration_changes WHERE declaration_id = 'one'`,
			`SELECT body FROM store_order_messages WHERE order_id = '` + order + `'`,
		} {
			var got string
			require.NoError(t, tx.QueryRow(ctx, text).Scan(&got), text)
			assert.Equal(t, secret, got, text)
		}
		return nil
	}
	assert.ErrorContains(t, back(), "garam cowork unseal --words")

	out, err := coworkCommand(t, os.Getenv("GARAM_TEST_DATABASE_URL"))("unseal", "--words")
	require.NoError(t, err)
	assert.Contains(t, out, "in plaintext")
	for _, table := range wordTables {
		assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM `+table+` WHERE key_version > 0`), table)
	}
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM cowork_nodes WHERE id = $1 AND key_version > 0`, page.ID), "the Cowork stays sealed")
	require.NoError(t, back())
	assert.Equal(t, []string{secret}, w.bodies(w.off, order))
}
