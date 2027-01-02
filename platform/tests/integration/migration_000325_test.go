package integration_test

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam/lib/grn"
)

// mig325World is a schema at 000324 with an organization of each default
// role, whose pages are every pair of two levels of sharing with more
// under them: listed and not, shared and not, by name, by team, with
// bots and of the page alone.
type mig325World struct {
	m     *migrate.Migrate
	pool  *pgxpool.Pool
	orgs  []grn.GRN
	pages map[string][]mig325Page
}

type mig325Page struct {
	id, above string
	kind      mig325Kind
}

// mig325Kind is how a page is shared: whether only those listed reach it,
// and with whom, each as "<name> <role>", of the page alone after "page ".
type mig325Kind struct {
	name   string
	listed bool
	shares []string
}

var (
	mig325Tops = []mig325Kind{
		{name: "plain"},
		{name: "listed by name", listed: true, shares: []string{"own manage", "ann manage", "bob view", "team/eng edit"}},
		{name: "listed by team", listed: true, shares: []string{"own manage", "team/eng manage", "cat comment", "bot/helper edit", "page eve edit"}},
		{name: "shared", shares: []string{"bob manage", "team/ops comment", "bot/helper view"}},
		{name: "shared with what all have", shares: []string{"bob view", "team/eng comment", "bot/helper edit"}},
	}
	mig325Unders = []mig325Kind{
		{name: "plain"},
		{name: "listed", listed: true, shares: []string{"own manage", "bob manage", "ann edit", "team/eng view", "team/ops edit", "page eve comment", "page cat edit"}},
		{name: "listed by another team", listed: true, shares: []string{"own manage", "team/ops manage", "team/eng comment", "bot/stray comment"}},
		{name: "shared", shares: []string{"cat edit", "team/eng manage", "bot/helper comment", "page eve edit"}},
	}
	mig325Lowest = []mig325Kind{
		{name: "plain"},
		{name: "listed", listed: true, shares: []string{"own manage", "team/ops manage", "bob edit", "ann manage", "team/eng comment"}},
	}
	mig325People = []string{"own", "ann", "bob", "cat", "dan", "eve"}
	// eng holds ann, and the bot she registered. The other bot in it is
	// dan's, who is not.
	mig325Teams = map[string][]string{"eng": {"ann", "bot/helper", "bot/stray"}, "ops": {"cat", "dan"}}
	mig325Bots  = map[string]string{"bot/helper": "ann", "bot/stray": "dan"}
)

// mig325Who is the GRN of somebody as a kind of sharing names them.
func mig325Who(org grn.GRN, who string) grn.GRN {
	switch {
	case len(who) > 5 && who[:5] == "team/":
		return grn.New(org.Identifier, "group", who[5:])
	case len(who) > 4 && who[:4] == "bot/":
		return grn.New(org.Identifier, "bot", "reg-"+who[4:])
	}
	return grn.New(grn.RootOwner, "user", "mig325"+who)
}

func at324(t *testing.T, name string) *mig325World {
	t.Helper()
	databaseURL := isolatedSchema(t, pool(t), "migrate_000325_"+name)
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(mig325Before))
	p, err := pgxpool.New(t.Context(), databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	w := &mig325World{m: m, pool: p, pages: map[string][]mig325Page{}}
	for _, who := range mig325People {
		execSQL(t, p, `INSERT INTO users (grn, nickname, created_at, updated_at) VALUES ($1, $2, now(), now())`, mig325Who(grn.GRN{}, who).String(), who)
	}
	for _, role := range []string{"view", "comment", "edit"} {
		w.fill(t, role)
	}
	return w
}

// mig325Before is the version the migration is the next of.
const mig325Before = 319

// fill makes the organization whose default role is role.
func (w *mig325World) fill(t *testing.T, role string) {
	t.Helper()
	p, org := w.pool, orgRootGRN("mig325"+role)
	w.orgs = append(w.orgs, org)
	execSQL(t, p, `INSERT INTO orgs (grn, name, cowork_default_role, created_at, updated_at) VALUES ($1, $2, $3, now(), now())`, org.String(), org.Identifier, role)
	for _, who := range mig325People {
		as := "member"
		if who == "own" {
			as = "owner"
		}
		execSQL(t, p, `INSERT INTO org_members (org_grn, user_grn, role, created_at) VALUES ($1, $2, $3, now())`, org.String(), mig325Who(org, who).String(), as)
	}
	for _, bot := range slices.Sorted(maps.Keys(mig325Bots)) {
		execSQL(t, p, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version, decided_at)
			VALUES ($1, $2, $3, 'Helper', 'active', 'isolated', 'Helps.', 1, now())`, mig325Who(org, bot).String(), org.String(), mig325Who(org, mig325Bots[bot]).String())
	}
	for team, members := range mig325Teams {
		of := mig325Who(org, "team/"+team).String()
		execSQL(t, p, `INSERT INTO groups (grn, org_grn, name, roles, policies, created_at, updated_at) VALUES ($1, $2, $3, '{}', '{}', now(), now())`, of, org.String(), team)
		for _, who := range members {
			execSQL(t, p, `INSERT INTO group_members (group_grn, member_grn) VALUES ($1, $2)`, of, mig325Who(org, who).String())
		}
	}
	for i, top := range mig325Tops {
		first := w.page(t, org, "", i, top)
		for j, under := range mig325Unders {
			second := w.page(t, org, first, j, under)
			for k, lowest := range mig325Lowest {
				w.page(t, org, second, k, lowest)
			}
		}
	}
}

// page makes one page, by another author each time.
func (w *mig325World) page(t *testing.T, org grn.GRN, above string, at int, kind mig325Kind) string {
	t.Helper()
	authors := []string{"bob", "dan", "bot/helper", "eve", "bot/stray", "cat", "ann"}
	author := mig325Who(org, authors[len(w.pages[org.Identifier])%len(authors)]).String()
	var id string
	require.NoError(t, w.pool.QueryRow(t.Context(), `INSERT INTO cowork_nodes (org_grn, parent_id, title, kind, author_grn, editor_grn, size, position, listed_only)
		VALUES ($1, nullif($2, '')::uuid, $3, 'page', $4, $4, 0, $5, $6) RETURNING id::text`,
		org.String(), above, kind.name, author, fmt.Sprintf("a%d", at), kind.listed).Scan(&id))
	for _, share := range kind.shares {
		var who, role string
		_, err := fmt.Sscanf(share, "%s %s", &who, &role)
		require.NoError(t, err)
		alone := who == "page"
		if alone {
			_, err := fmt.Sscanf(share, "page %s %s", &who, &role)
			require.NoError(t, err)
		}
		execSQL(t, w.pool, `INSERT INTO cowork_shares (node_id, recipient_grn, role, shared_by, page_only) VALUES ($1, $2, $3, $4, $5)`,
			id, mig325Who(org, who).String(), role, mig325Who(org, "own").String(), alone)
	}
	w.pages[org.Identifier] = append(w.pages[org.Identifier], mig325Page{id: id, above: above, kind: kind})
	return id
}

// scopes reads each page's list as the rules of scope take it.
func (w *mig325World) scopes(t *testing.T, org grn.GRN) map[string]document.Scope {
	t.Helper()
	rows, err := w.pool.Query(t.Context(), `SELECT n.id::text, n.listed_only, coalesce(s.recipient_grn, ''), coalesce(s.role, '')
		FROM cowork_nodes n LEFT JOIN cowork_shares s ON s.node_id = n.id AND NOT s.page_only WHERE n.org_grn = $1 ORDER BY 1, 3`, org.String())
	require.NoError(t, err)
	out := map[string]document.Scope{}
	var id, who, role string
	var listed bool
	_, err = pgx.ForEachRow(rows, []any{&id, &listed, &who, &role}, func() error {
		scope := out[id]
		if listed {
			scope.Kind = document.ScopeListed
		}
		if who != "" {
			scope.Shares = append(scope.Shares, document.ScopeShare{Recipient: who, Role: document.ShareRole(role)})
		}
		out[id] = scope
		return nil
	})
	require.NoError(t, err)
	return out
}

func mig325Directory(org grn.GRN) document.Directory {
	people := document.Directory{Teams: map[string][]string{}}
	for _, who := range mig325People {
		people.Members = append(people.Members, mig325Who(org, who).String())
	}
	for bot := range mig325Bots {
		people.Bots = append(people.Bots, mig325Who(org, bot).String())
	}
	for team, members := range mig325Teams {
		for _, who := range members {
			if owner, bot := mig325Bots[who]; !bot || slices.Contains(members, owner) {
				of := mig325Who(org, "team/"+team).String()
				people.Teams[of] = append(people.Teams[of], mig325Who(org, who).String())
			}
		}
	}
	return people
}

// TestMigration000325_AListIsCutToWhatTheListAboveLetsIn holds that the
// migration cuts as document.Intersect does, from the top down, and that
// every listed page keeps a manager.
func TestMigration000325_AListIsCutToWhatTheListAboveLetsIn(t *testing.T) {
	w := at324(t, "cut")
	before := map[string]map[string]document.Scope{}
	for _, org := range w.orgs {
		before[org.Identifier] = w.scopes(t, org)
	}
	require.NoError(t, w.m.Migrate(325))

	cut := 0
	for _, org := range w.orgs {
		people, want := mig325Directory(org), before[org.Identifier]
		got := w.scopes(t, org)
		above := map[string]string{}
		for _, page := range w.pages[org.Identifier] {
			above[page.id] = page.above
			if !page.kind.listed {
				continue
			}
			scope := want[page.id]
			for up := page.above; up != ""; up = above[up] {
				if want[up].Kind == document.ScopeListed {
					scope.Shares = document.Intersect(scope, want[up], people)
					want[page.id] = scope
					cut++
					break
				}
			}
			assert.ElementsMatch(t, scope.Shares, got[page.id].Shares, "%s under %s", page.kind.name, page.above)
		}
		assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM cowork_nodes n WHERE n.scope = 'listed' AND n.org_grn = $1
			AND NOT EXISTS (SELECT 1 FROM cowork_managers(n.id))`, org.String()))
	}
	assert.Positive(t, cut, "control: lists under lists")
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM cowork_shares s JOIN cowork_nodes n ON n.id = s.node_id WHERE n.scope IS NULL AND NOT s.page_only`))
	assert.Positive(t, countRows(t, w.pool, `SELECT count(*) FROM cowork_nodes WHERE scope = 'everyone'`))
}

// TestMigration000325_DownGivesTheSchemaBackAndStopsAtWhatItCannotSay
// holds the way back: every function, column and trigger is what it was,
// what the migration itself leaves goes back, and a page open to more
// than the page above it does not.
func TestMigration000325_DownGivesTheSchemaBackAndStopsAtWhatItCannotSay(t *testing.T) {
	w := at324(t, "down")
	before := schemaOf(t, w.pool)
	require.NoError(t, w.m.Migrate(325))
	require.NotEqual(t, before, schemaOf(t, w.pool), "control: the upgrade changes it")
	require.NoError(t, w.m.Migrate(mig325Before))
	assert.Equal(t, before, schemaOf(t, w.pool))

	require.NoError(t, w.m.Migrate(325), "and up again")
	execSQL(t, w.pool, `UPDATE cowork_nodes n SET scope = 'everyone' WHERE n.id = (
		SELECT c.id FROM cowork_nodes c JOIN cowork_nodes p ON p.id = c.parent_id WHERE p.scope = 'listed' AND c.scope IS NULL ORDER BY c.id LIMIT 1)`)
	require.Error(t, w.m.Migrate(mig325Before))
}

// schemaOf is every function, column, index, constraint and trigger.
func schemaOf(t *testing.T, p *pgxpool.Pool) []string {
	t.Helper()
	rows, err := p.Query(t.Context(), `
		SELECT p.proname || ' ' || pg_get_functiondef(p.oid) FROM pg_proc p WHERE p.pronamespace = current_schema()::regnamespace AND p.prokind = 'f'
		UNION ALL SELECT table_name || '.' || column_name || ' ' || data_type || ' ' || is_nullable || ' ' || coalesce(column_default, '') || is_generated
			FROM information_schema.columns WHERE table_schema = current_schema()
		UNION ALL SELECT indexdef FROM pg_indexes WHERE schemaname = current_schema()
		UNION ALL SELECT conrelid::regclass || ' ' || conname || ' ' || pg_get_constraintdef(oid) FROM pg_constraint WHERE connamespace = current_schema()::regnamespace
		UNION ALL SELECT pg_get_triggerdef(t.oid) FROM pg_trigger t JOIN pg_class c ON c.oid = t.tgrelid WHERE c.relnamespace = current_schema()::regnamespace AND NOT t.tgisinternal
		ORDER BY 1`)
	require.NoError(t, err)
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	return out
}

// TestMigration000325_WhoWroteAPageKeepsItWhereTheyWriteIt holds whose
// pages say their author after it, and that a public link the pages above
// held back stays so.
func TestMigration000325_WhoWroteAPageKeepsItWhereTheyWriteIt(t *testing.T) {
	w := at324(t, "author")
	ctx := context.Background()
	// Each page is published as its own list had it, which the lists above
	// it hold back.
	execSQL(t, w.pool, `INSERT INTO cowork_publications (node_id, org_grn, token, published_by, restricted)
		SELECT id, org_grn, md5(id::text), author_grn, CASE WHEN listed_only THEN ARRAY[id] ELSE '{}' END FROM cowork_nodes`)
	open := func() []string {
		rows, err := w.pool.Query(ctx, `WITH RECURSIVE up AS (
				SELECT n.id AS page, n.id, n.parent_id, n.listed_only, `+mig325Stops(t, w.pool)+` AS stops FROM cowork_nodes n
				UNION ALL
				SELECT up.page, n.id, n.parent_id, n.listed_only, `+mig325Stops(t, w.pool)+` FROM up JOIN cowork_nodes n ON n.id = up.parent_id WHERE NOT up.stops
			) SELECT p.node_id::text FROM cowork_publications p WHERE NOT EXISTS (
				SELECT 1 FROM up WHERE up.page = p.node_id AND up.listed_only AND NOT up.id = ANY(p.restricted)) ORDER BY 1`)
		require.NoError(t, err)
		out, err := pgx.CollectRows(rows, pgx.RowTo[string])
		require.NoError(t, err)
		return out
	}
	was := open()
	require.NoError(t, w.m.Migrate(325))
	assert.Equal(t, was, open(), "no link opens, and none that did closes")

	for _, org := range w.orgs {
		scopes, people := w.scopes(t, org), mig325Directory(org)
		above, kept, lost := map[string]string{}, 0, 0
		for _, page := range w.pages[org.Identifier] {
			above[page.id] = page.above
			var scope, author string
			require.NoError(t, w.pool.QueryRow(ctx, `SELECT coalesce(scope, ''), coalesce(cowork_page_author(id), '') FROM cowork_nodes WHERE id = $1`, page.id).Scan(&scope, &author))
			if scope != "" {
				assert.Empty(t, author, "a page with a scope names no author")
				continue
			}
			if author == "" {
				lost++
				continue
			}
			kept++
			for up := page.above; up != ""; up = above[up] {
				if scopes[up].Kind == document.ScopeListed {
					assert.Contains(t, []document.ShareRole{document.RoleEdit, document.RoleManage}, mig325Role(scopes[up], author, people), "%s writes it", author)
					break
				}
			}
		}
		assert.Positive(t, kept)
		assert.Positive(t, lost)
	}
}

// mig325Stops is what ends the walk to the pages a link asks about: a
// scope, from the migration on.
func mig325Stops(t *testing.T, p *pgxpool.Pool) string {
	if countRows(t, p, `SELECT count(*) FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'cowork_nodes' AND column_name = 'scope'`) > 0 {
		return "n.scope IS NOT NULL"
	}
	return "false"
}

// mig325Role is the strongest role a list gives who.
func mig325Role(s document.Scope, who string, people document.Directory) document.ShareRole {
	held := ""
	order := []string{"", "view", "comment", "edit", "manage"}
	for _, share := range s.Shares {
		if share.Recipient == who || slices.Contains(people.Teams[share.Recipient], who) {
			held = order[max(slices.Index(order, held), slices.Index(order, string(share.Role)))]
		}
	}
	return document.ShareRole(held)
}
