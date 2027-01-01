package integration_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	"github.com/garamsh/garam-server/platform/internal/blob/memory"
	"github.com/garamsh/garam-server/platform/internal/bot"
	chatpg "github.com/garamsh/garam-server/platform/internal/chat/postgres"
	"github.com/garamsh/garam-server/platform/internal/contact"
	contactpg "github.com/garamsh/garam-server/platform/internal/contact/postgres"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/product"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/seat"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

func (w wordWorld) offers(s wordServer, name, soul string) grn.GRN {
	w.t.Helper()
	b, err := s.regs.Request(context.Background(), w.org, w.sender, registration.Offer{Name: name, Soul: soul, Isolation: registration.IsolationOnThisPC})
	require.NoError(w.t, err)
	return b.GRN
}

// rotates makes a new version of every space key and seals nothing again.
func (w wordWorld) rotates() {
	w.t.Helper()
	keys, err := w.on.docs.SpaceKeys(context.Background())
	require.NoError(w.t, err)
	for _, k := range keys {
		if k.Latest {
			_, err := w.on.docs.Rotate(context.Background(), k)
			require.NoError(w.t, err)
		}
	}
}

// TestWordUnreadable_OneOfAListKeepsNoOtherBack breaks one bot of each
// list that gives something of a declaration. Its line lacks that, and
// the others are whole.
func TestWordUnreadable_OneOfAListKeepsNoOtherBack(t *testing.T) {
	ctx := context.Background()
	w := newWordWorld(t, "wordslists")
	w.declares(w.on, "broken", "broken role")
	w.declares(w.on, "whole", "whole role")
	w.declares(w.off, "plain", "plain role")
	w.breaks("bot_declarations", "object", "id = 'broken'")

	entries, err := contactpg.New(w.pool, w.on.docs).Entries(ctx, w.org, contact.Selection{Every: true})
	require.NoError(t, err)
	roles := map[string]string{}
	for _, e := range entries {
		if e.Name == "broken" || e.Name == "whole" || e.Name == "plain" {
			roles[e.Name] = e.About
		}
	}
	assert.Equal(t, map[string]string{"broken": "", "whole": "whole role", "plain": "plain role"}, roles)

	bots, err := chatpg.New(w.pool, w.on.docs).Bots(ctx, w.org)
	require.NoError(t, err)
	said := map[string]bool{}
	for _, b := range bots {
		said[b.Name] = strings.Contains(string(b.Declared), b.Name+" role")
	}
	assert.Equal(t, map[string]bool{"broken": false, "whole": true, "plain": true}, said)
}

// TestWordUnreadable_SeatsOfSeveralOrganizationsOpenApart reads the seats
// of somebody with a bot in two organizations, as the instructions of one
// seat do not open and then as the other organization's key does not.
// Each is listed still, as the desktop is told, without what does not
// open and never with instructions that are empty. A root key out of
// reach is an error, since it is there again later.
func TestWordUnreadable_SeatsOfSeveralOrganizationsOpenApart(t *testing.T) {
	ctx := context.Background()
	w := newWordWorld(t, "wordsapart")
	other := orgRootGRN("wordsapart-b")
	require.NoError(t, w.orgs.CreateOrg(ctx, org.NewOrganization(other, "wordsapart-b")))
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(other, w.sender, org.RoleMember)))
	here := w.offers(w.on, "Here", secret)
	_, err := w.on.regs.Approve(ctx, here, 1)
	require.NoError(t, err)
	_, err = w.on.regs.Request(ctx, other, w.sender, registration.Offer{Name: "There", Soul: secret + " there", Isolation: registration.IsolationOnThisPC})
	require.NoError(t, err)

	seats := func(s wordServer) map[string]seat.Version {
		t.Helper()
		mine, err := s.seats.Mine(ctx, w.sender, listfilter.Filter{})
		require.NoError(t, err)
		out := map[string]seat.Version{}
		for _, m := range mine {
			out[m.Organization.GRN.String()] = m.Last
		}
		require.Len(t, out, 2)
		return out
	}
	got := seats(w.on)
	assert.Equal(t, secret, got[w.org.String()].Instructions)
	assert.Equal(t, secret+" there", got[other.String()].Instructions)

	w.breaks("bot_seat_terms", "instructions", "sealed_for = $1", here.String())
	got = seats(w.on)
	assert.Equal(t, "Here", got[w.org.String()].Name)
	assert.True(t, got[w.org.String()].Unreadable)
	assert.Empty(t, got[w.org.String()].Instructions)
	assert.Equal(t, secret+" there", got[other.String()].Instructions)
	w.breaks("bot_seat_terms", "instructions", "sealed_for = $1", here.String())

	execSQL(t, w.pool, `UPDATE cowork_space_keys SET wrapped = (SELECT wrapped FROM cowork_space_keys WHERE owner_grn = $1) WHERE owner_grn = $2`,
		w.org.String(), other.String())
	got = seats(wordServerOver(t, w.pool, seal.NewKeyring(fileRoot(t))))
	assert.Equal(t, secret, got[w.org.String()].Instructions)
	assert.True(t, got[other.String()].Unreadable)
	assert.Empty(t, got[other.String()].Instructions)

	_, err = w.on.regs.Approve(ctx, here, 1)
	require.ErrorIs(t, err, registration.ErrWrongState)
	require.NoError(t, w.on.regs.End(ctx, here))
	w.breaks("registered_bots", "soul", "grn = $1", here.String())
	mine, err := w.on.seats.Mine(ctx, w.sender, listfilter.Filter{})
	require.NoError(t, err)
	assert.Contains(t, statesOf(mine), seat.MyRemoved, "a desktop is told to let a bot go whatever does not open")

	root := &watchedRoot{Root: fileRoot(t)}
	root.down.Store(true)
	_, err = wordServerOver(t, w.pool, seal.NewKeyring(root)).seats.Mine(ctx, w.sender, listfilter.Filter{})
	assert.True(t, errorx.IsKind(err, errorx.KindUnavailable), "%v", err)
}

func statesOf(mine []seat.Mine) []seat.MyState {
	out := make([]seat.MyState, len(mine))
	for i, m := range mine {
		out[i] = m.State
	}
	return out
}

// TestWordUnreadable_ALogGoesPastAChangeThatALaterOneReplaced breaks
// changes of the log a connector reads. One with a later change of its
// declaration is passed over, with a page of any size. The last one sends
// the connector to the whole set, as an expired cursor does; there the
// declaration opens, and where it does not the set is an error and is
// never answered without it.
func TestWordUnreadable_ALogGoesPastAChangeThatALaterOneReplaced(t *testing.T) {
	ctx := context.Background()
	w := newWordWorld(t, "wordslog")
	w.declares(w.on, "one", "first")
	w.declares(w.on, "two", "two")
	w.declares(w.on, "one", "second")
	w.declares(w.on, "one", "third")
	const broken = "instance_grn = $1 AND declaration_id = 'one' AND generation <= 2"
	w.breaks("bot_declaration_changes", "object", broken, w.cluster.String())

	for _, size := range []int{1, 2, 100} {
		at, handed := "c.0", []string{}
		for more, reads := true, 0; more; reads++ {
			require.Less(t, reads, 10)
			page, err := w.on.bots.DeclarationPage(ctx, w.cluster, &at, size)
			require.NoError(t, err)
			for _, c := range page.Changes {
				require.NotEmpty(t, c.Object)
				handed = append(handed, fmt.Sprintf("%s %d", c.ID, c.Generation))
			}
			at, more = page.Cursor, page.More
		}
		assert.Equal(t, []string{"two 1", "one 3"}, handed, "pages of %d", size)
		assert.Equal(t, "c.4", at)
	}

	w.breaks("bot_declaration_changes", "object", "instance_grn = $1 AND declaration_id = 'one' AND generation = 3", w.cluster.String())
	start := "c.0"
	_, err := w.on.bots.DeclarationPage(ctx, w.cluster, &start, 100)
	require.ErrorIs(t, err, bot.ErrCursorExpired)
	whole, err := w.on.bots.DeclarationPage(ctx, w.cluster, nil, 100)
	require.NoError(t, err)
	assert.Len(t, whole.Changes, 2)
	after, err := w.on.bots.DeclarationPage(ctx, w.cluster, &whole.Cursor, 100)
	require.NoError(t, err, "and it goes on from there")
	assert.Empty(t, after.Changes)

	w.breaks("bot_declarations", "object", "id = 'one'")
	_, err = w.on.bots.DeclarationPage(ctx, w.cluster, nil, 100)
	assert.True(t, errorx.IsKind(err, errorx.KindDataLoss), "%v", err)
	_, err = w.on.bots.Tombstone(ctx, w.cluster, "one")
	require.NoError(t, err)
	log, err := w.on.bots.DeclarationPage(ctx, w.cluster, &start, 100)
	require.NoError(t, err, "a deletion says what the declaration is by then")
	assert.Equal(t, []string{"two", "one"}, []string{log.Changes[0].ID, log.Changes[1].ID})
}

// TestWordUnreadable_TheLogBringsADeclarationBack does what the document
// of a deployment's needs has an operator do for a declaration that does
// not open: its last change holds the same sealed object.
func TestWordUnreadable_TheLogBringsADeclarationBack(t *testing.T) {
	w := newWordWorld(t, "wordsrepair")
	w.declares(w.on, "one", secret)
	w.breaks("bot_declarations", "object", "id = 'one'")
	needs, err := os.ReadFile("../../../docs/architecture/deployment-needs.md")
	require.NoError(t, err)
	_, rest, found := strings.Cut(string(needs), "```sql\n   UPDATE bot_declarations")
	require.True(t, found)
	statement, _, _ := strings.Cut("UPDATE bot_declarations"+rest, "```")
	execSQL(t, w.pool, strings.ReplaceAll(statement, "'<declaration>'", "'one'"))
	whole, _ := w.handed(w.on, "one")
	assert.Contains(t, string(whole), secret)
}

// TestWordUnreadable_ABotThatDoesNotOpenKeepsNoOtherWideOpen narrows what
// an organization's bots reach while one declaration does not open.
func TestWordUnreadable_ABotThatDoesNotOpenKeepsNoOtherWideOpen(t *testing.T) {
	ctx := context.Background()
	w := newWordWorld(t, "wordsreach")
	w.declares(w.on, "broken", "x")
	w.declares(w.on, "whole", "y")
	w.breaks("bot_declarations", "object", "id = 'broken'")
	at := "c.2"
	_, err := orgpg.New(w.pool).WithKeys(w.on.docs).UpdateOrg(ctx, w.org, reachPatch(org.BotInternetListed, "a.example.com"))
	require.NoError(t, err)
	page, err := w.on.bots.DeclarationPage(ctx, w.cluster, &at, 100)
	require.NoError(t, err)
	require.Len(t, page.Changes, 1)
	assert.Equal(t, "whole", page.Changes[0].ID)
	assert.Contains(t, string(page.Changes[0].Object), "a.example.com")
}

// TestWordUnreadable_AFileOfTheOrganizationSaysWhatIsLeftOut breaks one
// of what each part of an organization's file opens. The line is there
// without it, the manifest names it, and the others are whole.
func TestWordUnreadable_AFileOfTheOrganizationSaysWhatIsLeftOut(t *testing.T) {
	ctx := context.Background()
	w := newWordWorld(t, "wordsfile")
	e := exportWorldOf(t, w.registrationWorld)
	lost, kept := w.offers(w.on, "Lost", secret+" lost"), w.offers(w.on, "Kept", secret+" kept")
	desk, err := w.on.seats.Create(ctx, w.org, w.owner, seat.Draft{Terms: seat.Terms{Name: "Desk", Instructions: secret + " desk one"}})
	require.NoError(t, err)
	_, err = w.on.seats.ChangeTerms(ctx, w.org, desk.GRN, w.owner, 1, seat.Terms{Name: "Desk", Instructions: secret + " desk two"})
	require.NoError(t, err)
	w.declares(w.on, "lost", secret+" lost")
	w.declares(w.on, "kept", secret+" kept")
	w.breaks("registered_bots", "soul", "grn = $1", lost.String())
	w.breaks("bot_seat_terms", "instructions", "seat_grn = $1 AND version = 1", desk.GRN.String())
	w.breaks("bot_declarations", "object", "id = 'lost'")

	store, asked := memory.New(), e.prepare(t)
	e.serve(t, store, w.on.regs, w.on.seats, w.on.bots)
	e.becomes(t, asked.ID, orgexport.Ready)
	files := e.unpack(t, store, asked.ID)
	assert.ElementsMatch(t, []orgexport.Item{
		{Kind: "bot", ID: lost.String()}, {Kind: "seat", ID: desk.GRN.String()}, {Kind: "declaration", ID: "lost"},
	}, leftOut(t, files))

	bots, seats, declared := files["organization/registered-bots.json"], files["organization/seats.json"], files["organization/bot-declarations.json"]
	assert.Contains(t, bots, secret+" kept")
	assert.Contains(t, bots, lost.String())
	assert.Contains(t, bots, kept.String())
	assert.Contains(t, seats, secret+" desk two")
	assert.Contains(t, declared, secret+" kept")
	assert.Contains(t, declared, `"lost"`)
	for name, file := range map[string]string{`"soul":""`: bots, `"instructions":""`: seats, `"object":null`: declared} {
		assert.NotContains(t, strings.ReplaceAll(file, ": ", ":"), name, "a text that does not open is not an empty one")
	}
}

// TestWordKeys_AChangeOfTheKeyAndACopyTogether has the database copy a
// SOUL to a seat while the key is changed and every row is sealed again
// under the new one: each copy opens, and no row stays under a key before.
func TestWordKeys_AChangeOfTheKeyAndACopyTogether(t *testing.T) {
	ctx := context.Background()
	w := newWordWorld(t, "wordsturn")
	var bots []grn.GRN
	for i := range 4 {
		bots = append(bots, w.offers(w.on, fmt.Sprintf("Bot %d", i), fmt.Sprintf("%s %d", secret, i)))
	}
	var g errgroup.Group
	for _, b := range bots {
		g.Go(func() error {
			for i := range 12 {
				isolation := registration.IsolationIsolated
				if i%2 == 1 {
					isolation = registration.IsolationOnThisPC
				}
				if _, err := w.on.regs.SetIsolation(ctx, b, isolation); err != nil {
					return err
				}
			}
			return nil
		})
	}
	g.Go(func() error {
		for range 4 {
			w.rotates()
			if err := w.on.docs.Seal(ctx); err != nil {
				return err
			}
		}
		return nil
	})
	require.NoError(t, g.Wait())
	require.NoError(t, w.on.docs.Seal(ctx))
	for i, b := range bots {
		want := fmt.Sprintf("%s %d", secret, i)
		assert.Equal(t, want, soulOf(t, w.on.regs, b))
		desk, err := w.on.seats.Get(ctx, w.org, seatOfBot(t, w.pool, b))
		require.NoError(t, err)
		assert.Equal(t, 13, desk.Last.Number)
		assert.Equal(t, want, desk.Last.Instructions)
	}
	for _, table := range []string{"registered_bots", "bot_seat_terms"} {
		assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM `+table+` WHERE key_version <> 5`), table)
	}
}

// TestWordKeys_AnOrganizationGoesWithWordsUnderTwoVersions deletes an
// organization between the change of its key and the pass that seals the
// older rows again.
func TestWordKeys_AnOrganizationGoesWithWordsUnderTwoVersions(t *testing.T) {
	ctx := context.Background()
	w := newWordWorld(t, "wordsgone")
	for _, name := range []string{"Before", "After"} {
		w.offers(w.on, name, secret)
		_, err := w.on.seats.Create(ctx, w.org, w.owner, seat.Draft{Terms: seat.Terms{Name: name, Instructions: secret}})
		require.NoError(t, err)
		w.declares(w.on, strings.ToLower(name), secret)
		w.says(w.on, w.order(w.on, secret+" "+name), secret)
		w.rotates()
	}
	for _, table := range wordTables {
		assert.Positive(t, underVersion(t, w.pool, table, 1), table)
		assert.Positive(t, underVersion(t, w.pool, table, 2), table)
	}
	require.NoError(t, deleteOrg(ctx, orgpg.New(w.pool).WithKeys(w.on.docs), w.org))
	for _, table := range wordTables {
		if table != "store_orders" && table != "store_order_messages" {
			assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM `+table), table)
		}
	}
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM cowork_space_keys WHERE owner_grn = $1`, w.org.String()))
	placed, err := w.on.shop.Placed(ctx, w.buys)
	require.NoError(t, err)
	require.Len(t, placed, 2, "the orders stay with who placed them")
	assert.ElementsMatch(t, []string{secret + " Before", secret + " After"}, []string{placed[0].Request, placed[1].Request})
}

// TestWordSealing_TheMigrationKeepsTheRowsThatAreThere takes a schema
// with a row of every table and form to the sealed words: no text
// changes, a registration without a SOUL stays one, and the checks hold
// for what is written next.
func TestWordSealing_TheMigrationKeepsTheRowsThatAreThere(t *testing.T) {
	url := isolatedSchema(t, pool(t), "sealed_words_over_rows")
	m, err := migrate.New("file://"+migrationsDir(t), url)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(lastPageMigration(t)))
	require.NoError(t, m.Migrate(beforeMigration(t, "sealed_words")))
	p, err := pgxpool.New(t.Context(), url)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	const acme, ada, place = "grn:root/iam/org/acme", "grn:root/iam/user/ada", "grn:acme/iam/instance/place"
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'acme', now(), now())`, acme)
	execSQL(t, p, `INSERT INTO users (grn, nickname, created_at, updated_at) VALUES ($1, 'Ada', now(), now())`, ada)
	execSQL(t, p, `INSERT INTO org_members (org_grn, user_grn, role, created_at) VALUES ($1, $2, 'owner', now())`, acme, ada)
	execSQL(t, p, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version)
		VALUES ('grn:acme/iam/bot/reg-told', $1, $2, 'Told', 'requested', 'on_this_pc', 'Reads.', 1)`, acme, ada)
	execSQL(t, p, `ALTER TABLE registered_bots DISABLE TRIGGER USER`)
	execSQL(t, p, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, ended_at) VALUES ('grn:acme/iam/bot/reg-before', $1, $2, 'Before', 'ended', now())`, acme, ada)
	execSQL(t, p, `ALTER TABLE registered_bots ENABLE TRIGGER USER`)
	execSQL(t, p, `ALTER TABLE instances DROP CONSTRAINT instances_installation_grn_fkey`)
	execSQL(t, p, `INSERT INTO instances (grn, org_grn, created_by, created_at, name, installation_grn)
		VALUES ($1, $2, $3, now(), 'place', 'grn:acme/iam/installation/x')`, place, acme, ada)
	execSQL(t, p, `INSERT INTO bot_declaration_ids (id) VALUES ('live'), ('gone')`)
	execSQL(t, p, `INSERT INTO bot_declarations (id, instance_grn, generation, kind, namespace, name, object, tombstoned, last_seq, created_at, updated_at)
		VALUES ('live', $1, 1, 'Bot', 'a', 'live', '{"kind":"Bot"}', false, 1, now(), now()), ('gone', $1, 2, 'Bot', 'a', 'gone', NULL, true, 3, now(), now())`, place)
	execSQL(t, p, `INSERT INTO bot_declaration_changes (instance_grn, seq, op, declaration_id, generation, object, written_at)
		VALUES ($1, 1, 'apply', 'live', 1, '{"kind":"Bot"}', now()), ($1, 3, 'delete', 'gone', 2, NULL, now())`, place)
	const shop, step, item = "d0000000-0000-4000-8000-000000000001", "d0000000-0000-4000-8000-000000000002", "d0000000-0000-4000-8000-000000000003"
	execSQL(t, p, `INSERT INTO products (id, org_grn, name, manager_grn) VALUES ($1, $2, 'mugs', $3)`, shop, acme, ada)
	execSQL(t, p, `INSERT INTO product_processes (id, product_id, name, owner_grn) VALUES ($1, $2, 'Make', $3)`, step, shop, ada)
	execSQL(t, p, `INSERT INTO product_items (id, product_id, process_id, title, content, state) VALUES ($1, $2, $3, 'A mug', 'Blue.', 'waiting')`, item, shop, step)
	for name, by := range map[string]string{"Hers": ada, "Nobodys": "grn:root/iam/user/gone"} {
		execSQL(t, p, `WITH o AS (INSERT INTO store_orders (product_id, item_id, maker_org_grn, product_name, placed_by_grn, for_kind, for_grn, title, request)
				VALUES ($1, CASE WHEN $5 = 'Hers' THEN $2::uuid END, $3, 'mugs', $4, 'me', $4, $5, 'Blue.') RETURNING id)
			INSERT INTO store_order_messages (order_id, author_grn, side, kind, body) SELECT id, $4, 'orderer', 'message', 'When?' FROM o`, shop, item, acme, by, name)
	}
	texts := func() (out string) {
		t.Helper()
		require.NoError(t, p.QueryRow(t.Context(), `SELECT concat_ws('|',
			(SELECT string_agg(concat(grn, ' ', coalesce(soul, 'none'), ' ', soul_version), ',' ORDER BY grn) FROM registered_bots),
			(SELECT string_agg(concat(seat_grn, ' ', version, ' ', instructions), ',' ORDER BY seat_grn) FROM bot_seat_terms),
			(SELECT string_agg(concat(id, ' ', coalesce(object::text, 'none')), ',' ORDER BY id) FROM bot_declarations),
			(SELECT string_agg(concat(seq, ' ', coalesce(object::text, 'none')), ',' ORDER BY seq) FROM bot_declaration_changes),
			(SELECT string_agg(concat(title, ' ', request, result, ' ', body), ',' ORDER BY title) FROM store_orders o JOIN store_order_messages m ON m.order_id = o.id),
			(SELECT string_agg(content, ',') FROM product_items))`).Scan(&out))
		return out
	}
	before := texts()
	require.Contains(t, before, "reg-before none")
	require.Contains(t, before, "Reads.")

	require.NoError(t, m.Migrate(lastPageMigration(t)))
	p.Reset()
	assert.Equal(t, before, texts())
	for _, table := range wordTables {
		assert.Zero(t, countRows(t, p, `SELECT count(*) FROM `+table+` WHERE key_version <> 0`), table)
	}
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM store_orders WHERE with_maker AND title = 'Nobodys'`))
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM store_orders WHERE with_maker AND title = 'Hers'`))
	_, err = p.Exec(t.Context(), `UPDATE registered_bots SET soul = '' WHERE soul IS NOT NULL`)
	assert.ErrorContains(t, err, "registered_bots_sealed_check")
	require.NoError(t, m.Migrate(beforeMigration(t, "sealed_words")))
	p.Reset()
	assert.Equal(t, before, texts(), "and they go back with the schema")
}

// TestWordUnreadable_OrdersOfSeveralPeopleOpenApart lists what a maker
// was asked for as the key of one who asked does not open.
func TestWordUnreadable_OrdersOfSeveralPeopleOpenApart(t *testing.T) {
	ctx := context.Background()
	w := newWordWorld(t, "wordsasked")
	w.order(w.on, secret+" sender")
	_, err := w.on.shop.Place(ctx, w.pid, w.maker, product.OrderDraft{Title: "A mug", Request: secret + " owner", For: product.ForMe}, w.maker)
	require.NoError(t, err)
	execSQL(t, w.pool, `UPDATE cowork_space_keys SET wrapped = (SELECT wrapped FROM cowork_space_keys WHERE owner_grn = $1) WHERE owner_grn = $2`, w.maker, w.buys)

	got, err := wordServerOver(t, w.pool, seal.NewKeyring(fileRoot(t))).shop.Received(ctx, w.org, "")
	require.NoError(t, err)
	asked := map[string]string{}
	for _, o := range got {
		asked[o.PlacedBy] = o.Request
	}
	assert.Equal(t, map[string]string{w.buys: "", w.maker: secret + " owner"}, asked)
}
