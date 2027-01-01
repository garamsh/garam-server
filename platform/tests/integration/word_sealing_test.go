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

	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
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
}

func wordServerOver(t *testing.T, p *pgxpool.Pool, ring *seal.Keyring) wordServer {
	t.Helper()
	docs := documentpg.New(p, yjsEngine(t), ring)
	return wordServer{docs, registrationpg.New(p, docs), seatpg.New(p, docs), botpg.New(p, docs)}
}

// wordWorld is an organization with a cluster and a server of each kind
// over it.
type wordWorld struct {
	registrationWorld
	t       *testing.T
	cluster grn.GRN
	on, off wordServer
}

func newWordWorld(t *testing.T, name string) wordWorld {
	t.Helper()
	w := wordWorld{registrationWorld: newRegistrationWorld(t, name), t: t}
	w.on = wordServerOver(t, w.pool, seal.NewKeyring(fileRoot(t)).SealingWords(true))
	w.off = wordServerOver(t, w.pool, seal.NewKeyring(fileRoot(t)))
	w.cluster = instancesOf(t, w.pool, connectorIn(t, w.pool, name), 1)[0]
	return w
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

// breaks changes a byte of each sealed value of column that where names,
// so that it does not open.
func (w wordWorld) breaks(table, column, where string, args ...any) {
	w.t.Helper()
	column += "_sealed"
	execSQL(w.t, w.pool, `UPDATE `+table+` SET `+column+` = set_byte(`+column+`, 20, get_byte(`+column+`, 20) # 1) WHERE `+where, args...)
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

// TestWordSealing_IsOffUntilItIsSet writes each word with a server that
// was told nothing, and finds every one in plaintext and no space key
// made for it.
func TestWordSealing_IsOffUntilItIsSet(t *testing.T) {
	ctx := context.Background()
	w := newWordWorld(t, "wordsoff")
	_, err := w.off.regs.Request(ctx, w.org, w.sender, registration.Offer{Name: "Reader", Soul: secret, Isolation: registration.IsolationOnThisPC})
	require.NoError(t, err)
	w.declares(w.off, "off", secret)
	for _, table := range wordTables {
		assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM `+table+` WHERE key_version > 0`), table)
	}
	assert.ElementsMatch(t, wordTables, found(t, w.pool, secret))
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM cowork_space_keys WHERE owner_grn = $1`, w.org.String()))
	out, err := coworkCommand(t, os.Getenv("GARAM_TEST_DATABASE_URL"))("status")
	require.NoError(t, err)
	for _, table := range wordTables {
		assert.Contains(t, out, table+": 1 rows in plaintext, of what bots are told")
	}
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
			assert.Equal(t, "first "+secret, soulOf(t, w.on.regs, offered.GRN))
			_, err = s.then.regs.ReviseSoul(ctx, offered.GRN, "then "+secret)
			require.NoError(t, err)

			for _, reads := range []wordServer{w.on, w.off} {
				got, err := reads.seats.Get(ctx, w.org, desk.GRN)
				require.NoError(t, err)
				assert.Equal(t, "then "+secret, got.Last.Instructions)
				assert.Equal(t, "then "+secret, soulOf(t, reads.regs, offered.GRN))
				copied, err := reads.seats.Get(ctx, w.org, seatOfBot(t, w.pool, offered.GRN))
				require.NoError(t, err)
				assert.Equal(t, "then "+secret, copied.Last.Instructions, "the database copied it to the seat")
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
		assert.Equal(t, want, soulOf(t, w.store, bot))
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
// to do is then an error.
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
	w.breaks("registered_bots", "soul", "grn = $1", offered.GRN.String())
	_, err = w.on.regs.Soul(ctx, offered.GRN)
	lost(err, "a SOUL")
	owned, err := registrationpg.New(w.pool, nil).Get(ctx, offered.GRN)
	require.NoError(t, err, "whose the bot is needs no key")
	assert.Equal(t, w.sender, owned.Owner)
	all, err := registrationpg.New(w.pool, nil).ListAll(ctx, w.org)
	require.NoError(t, err, "nor does a list")
	assert.Len(t, all, 1)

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

	_, err = registrationpg.New(w.pool, nil).Get(ctx, offered.GRN)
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

// TestWordSealing_AKeyStaysWhileAWordIsUnderIt deletes the keys as an
// earlier release's pass would, which knows none of these columns.
func TestWordSealing_AKeyStaysWhileAWordIsUnderIt(t *testing.T) {
	ctx := context.Background()
	for name, write := range map[string]func(w wordWorld){
		"a SOUL": func(w wordWorld) {
			_, err := w.on.regs.Request(ctx, w.org, w.sender, registration.Offer{Name: "Reader", Soul: secret, Isolation: registration.IsolationOnThisPC})
			require.NoError(t, err)
			execSQL(t, w.pool, `DELETE FROM bot_seats`)
		},
		"a seat's terms": func(w wordWorld) {
			_, err := w.on.seats.Create(ctx, w.org, w.owner, seat.Draft{Terms: seat.Terms{Name: "Desk", Instructions: secret}})
			require.NoError(t, err)
		},
		"a declaration": func(w wordWorld) {
			w.declares(w.on, "one", secret)
			execSQL(t, w.pool, `DELETE FROM bot_declaration_changes`)
		},
		"the log of one": func(w wordWorld) {
			w.declares(w.on, "one", secret)
			execSQL(t, w.pool, `UPDATE bot_declarations SET object_sealed = NULL, key_version = 0, tombstoned = true`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWordWorld(t, "wordskept")
			write(w)
			owner := w.org.String()
			require.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM cowork_space_keys WHERE owner_grn = $1`, owner))
			execSQL(t, w.pool, `DELETE FROM cowork_space_keys`)
			assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM cowork_space_keys WHERE owner_grn = $1`, owner))
			assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM cowork_space_keys WHERE owner_grn <> $1`, owner))
		})
	}
}

// TestWordSealing_GoingBackARelease takes the words out of their sealed
// form by the command, after which the migrations go back and every text
// is where the release before reads it. Before, they refuse to. That
// release writes no text over a sealed row, but it does write the terms
// of a seat it takes for empty: the bot's older text stays under the new
// version's number, so a deployment looks at what was accepted while both
// ran (deployment-needs.md).
func TestWordSealing_GoingBackARelease(t *testing.T) {
	ctx := context.Background()
	w := newWordWorld(t, "wordsback")
	desk, err := w.on.seats.Create(ctx, w.org, w.owner, seat.Draft{Terms: seat.Terms{Name: "Desk", Instructions: secret}})
	require.NoError(t, err)
	offered, err := w.on.regs.Request(ctx, w.org, w.sender, registration.Offer{Name: "Reader", Soul: secret, Isolation: registration.IsolationOnThisPC})
	require.NoError(t, err)
	w.declares(w.on, "one", secret)
	page, err := w.on.docs.CreateNode(ctx, w.org, w.owner.String(), document.NodeDraft{Title: "kept sealed"})
	require.NoError(t, err)
	assert.Empty(t, found(t, w.pool, secret))

	for _, statement := range []string{
		`UPDATE registered_bots SET soul = 'before'`,
		`UPDATE bot_declarations SET object = '{}'::jsonb`,
	} {
		_, err := w.pool.Exec(ctx, statement)
		assert.ErrorContains(t, err, "_sealed_check", statement)
	}
	tx, err := w.pool.Begin(ctx)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `UPDATE registered_bots SET soul = '', soul_version = soul_version + 1`)
	require.NoError(t, err)
	require.NoError(t, tx.Rollback(ctx))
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
}
