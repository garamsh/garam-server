package integration_test

import (
	"context"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
)

// topWorld is an organization whose bots have a memory page, which
// stands before every other page at the top.
type topWorld struct {
	t     *testing.T
	w     registrationWorld
	store *documentpg.Store
	ids   map[string]string
}

func newTopWorld(t *testing.T, name string) topWorld {
	t.Helper()
	ctx := context.Background()
	w := newRegistrationWorld(t, name)
	store := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	requested, err := w.store.Request(ctx, w.org, w.owner, offer)
	require.NoError(t, err)
	bot, err := w.store.Approve(ctx, requested.GRN, requested.SoulVersion)
	require.NoError(t, err)
	_, err = store.Home(ctx, w.org, bot.GRN)
	require.NoError(t, err)
	return topWorld{t: t, w: w, store: store, ids: map[string]string{}}
}

// make creates a page after the page titled after, first where "".
func (top topWorld) make(title, after string) {
	top.t.Helper()
	n, err := top.store.CreateNode(context.Background(), top.w.org, top.w.owner.String(),
		document.NodeDraft{Title: title, After: top.ids[after]})
	require.NoError(top.t, err)
	top.ids[title] = n.ID
}

func (top topWorld) move(title, after string) {
	top.t.Helper()
	_, err := top.store.MoveNode(context.Background(), top.w.org, top.w.owner.String(), top.ids[title],
		document.NodeMove{After: top.ids[after]})
	require.NoError(top.t, err)
}

// listed answers the titles at the top after the memory page.
func (top topWorld) listed() []string {
	top.t.Helper()
	nodes, err := top.store.Children(context.Background(), top.w.org, "", document.Without{}, document.Cursor{}, 100)
	require.NoError(top.t, err)
	require.Equal(top.t, document.ReservedMemory, nodes[0].Reserved, "the memory page stays first")
	titles := []string{}
	for _, n := range nodes[1:] {
		titles = append(titles, n.Title)
	}
	return titles
}

func (top topWorld) positions() []string {
	top.t.Helper()
	nodes, err := top.store.Children(context.Background(), top.w.org, "", document.Without{}, document.Cursor{}, 100)
	require.NoError(top.t, err)
	out := []string{}
	for _, n := range nodes {
		out = append(out, n.Position)
	}
	return out
}

func TestCoworkPosition_NewPagesBesideTheMemoryTakeTheirOwnPlaces(t *testing.T) {
	top := newTopWorld(t, "positionnew")

	for _, title := range []string{"One", "Two", "Three"} {
		top.make(title, "")
	}

	assert.Equal(t, []string{"Three", "Two", "One"}, top.listed(), "each new page goes first")
	held := top.positions()
	assert.Len(t, slices.Compact(slices.Clone(held)), len(held), "no two share a position: %v", held)
}

// Pages made first before the memory page was left out of the reading
// stand at one position, told apart by their IDs alone.
func TestCoworkPosition_APageGoesWhereAskedAmongPagesAtOnePosition(t *testing.T) {
	// x, y and z are the three in the order they are listed, and o a
	// page before them.
	cases := []struct {
		name   string
		do     func(top topWorld, x, y, z string)
		listed func(x, y, z string) []string
	}{
		{"newfirst", func(top topWorld, x, y, z string) { top.make("n", "") },
			func(x, y, z string) []string { return []string{"n", "o", x, y, z} }},
		{"newbefore", func(top topWorld, x, y, z string) { top.make("n", "o") },
			func(x, y, z string) []string { return []string{"o", "n", x, y, z} }},
		{"newsecond", func(top topWorld, x, y, z string) { top.make("n", x) },
			func(x, y, z string) []string { return []string{"o", x, "n", y, z} }},
		{"newthird", func(top topWorld, x, y, z string) { top.make("n", y) },
			func(x, y, z string) []string { return []string{"o", x, y, "n", z} }},
		{"newlast", func(top topWorld, x, y, z string) { top.make("n", z) },
			func(x, y, z string) []string { return []string{"o", x, y, z, "n"} }},
		{"movein", func(top topWorld, x, y, z string) { top.move("o", x) },
			func(x, y, z string) []string { return []string{x, "o", y, z} }},
		{"moveafter", func(top topWorld, x, y, z string) { top.move("o", z) },
			func(x, y, z string) []string { return []string{x, y, z, "o"} }},
		{"movedown", func(top topWorld, x, y, z string) { top.move(x, y) },
			func(x, y, z string) []string { return []string{"o", y, x, z} }},
		{"moveup", func(top topWorld, x, y, z string) { top.move(z, x) },
			func(x, y, z string) []string { return []string{"o", x, z, y} }},
		{"movefirst", func(top topWorld, x, y, z string) { top.move(z, "") },
			func(x, y, z string) []string { return []string{z, "o", x, y} }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			top := newTopWorld(t, "position"+c.name)
			for _, title := range []string{"One", "Two", "Three"} {
				top.make(title, "")
			}
			done, err := top.w.pool.Exec(context.Background(), `UPDATE cowork_nodes SET position = '0i' WHERE id = ANY($1)`,
				[]string{top.ids["One"], top.ids["Two"], top.ids["Three"]})
			require.NoError(t, err)
			require.EqualValues(t, 3, done.RowsAffected())
			tied := top.listed()
			x, y, z := tied[0], tied[1], tied[2]
			top.make("o", "")

			c.do(top, x, y, z)

			assert.Equal(t, c.listed(x, y, z), top.listed())
		})
	}
}
