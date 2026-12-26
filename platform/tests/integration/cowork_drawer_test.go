package integration_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam/lib/grn"
)

const (
	coworkTree  = "/v1/orgs/acme/cowork/page-tree"
	drawerPages = "/v1/orgs/acme/cowork/pages"
	drawerNodes = "/v1/orgs/acme/cowork/nodes"
)

// sheetOf is the sheet of a page as an answer holds it.
func sheetOf(p map[string]any) map[string]any {
	s, _ := p["sheet"].(map[string]any)
	return s
}

func isMarked(p map[string]any) bool { return sheetOf(p)["drawer"] == true }

// read answers the page id as ada.
func (h *coworkHTTP) read(id string) map[string]any {
	h.t.Helper()
	status, _, p := h.do("ada", http.MethodGet, drawerPages+"/"+id, nil)
	require.Equal(h.t, http.StatusOK, status, p)
	return p
}

// sheet writes sheet over the page id as who.
func (h *coworkHTTP) sheet(who, id string, sheet map[string]any) (int, map[string]any) {
	h.t.Helper()
	status, _, p := h.do(who, http.MethodPut, drawerPages+"/"+id+"/sheet",
		map[string]any{"version": versionOf(h.read(id)), "sheet": sheet})
	return status, p
}

// mark writes the page's own sheet back with the drawer mark set to on,
// as an app from before ADR-0439 does: it never read the name folder.
func (h *coworkHTTP) mark(who, id string, on bool) (int, map[string]any) {
	h.t.Helper()
	sheet := sheetOf(h.read(id))
	if sheet == nil {
		sheet = map[string]any{}
	}
	delete(sheet, "folder")
	sheet["drawer"] = on
	return h.sheet(who, id, sheet)
}

func rows(out map[string]any) []map[string]any {
	list, _ := out["pages"].([]any)
	all := make([]map[string]any, 0, len(list))
	for _, p := range list {
		all = append(all, p.(map[string]any))
	}
	return all
}

func drawerTitles(out map[string]any) []string {
	var all []string
	for _, p := range rows(out) {
		all = append(all, p["title"].(string))
	}
	return all
}

// TestCoworkDrawer_TheListAndTheTreeSayTheServerKnowsDrawers holds what
// a client offers drawers on: the list of pages, the trash among it, and
// the tree answer drawers true (ADR-0388).
func TestCoworkDrawer_TheListAndTheTreeSayTheServerKnowsDrawers(t *testing.T) {
	h := newCoworkHTTP(t)
	for _, path := range []string{drawerPages, drawerPages + "?trashed=true", coworkTree} {
		status, _, out := h.do("ada", http.MethodGet, path, nil)
		require.Equal(t, http.StatusOK, status, out)
		assert.Equal(t, true, out["drawers"], path)
	}
}

// TestCoworkDrawer_TheMarkOutlivesAWriteThatSaysNothingOfIt holds that
// a new drawer lists its files first, and that a sheet written without
// the field and the deprecated node's drawer write both keep the mark,
// which false takes off.
func TestCoworkDrawer_TheMarkOutlivesAWriteThatSaysNothingOfIt(t *testing.T) {
	h := newCoworkHTTP(t)
	status, _, made := h.do("ada", http.MethodPost, drawerPages, map[string]any{"drawer": true})
	require.Equal(t, http.StatusCreated, status, made)
	id := made["id"].(string)
	require.True(t, isMarked(made), made)
	views := sheetOf(made)["views"].([]any)
	assert.Equal(t, "list", views[0].(map[string]any)["layout"])

	sheet := sheetOf(made)
	delete(sheet, "drawer")
	delete(sheet, "folder")
	status, out := h.sheet("ada", id, sheet)
	require.Equal(t, http.StatusOK, status, out)
	assert.True(t, isMarked(h.read(id)), "a sheet without the field keeps the mark")

	_, _, node := h.do("ada", http.MethodGet, drawerNodes+"/"+id, nil)
	drawer := node["drawer"].(map[string]any)
	fields, _ := drawer["fields"].([]any)
	status, _, out = h.do("ada", http.MethodPatch, drawerNodes+"/"+id, map[string]any{
		"drawer":  map[string]any{"fields": append(fields, map[string]any{"name": "Done", "kind": "checkbox"}), "view": drawer["view"]},
		"version": versionOf(node),
	})
	require.Equal(t, http.StatusOK, status, out)
	assert.True(t, isMarked(h.read(id)), "the deprecated drawer write keeps the mark")

	status, out = h.mark("ada", id, false)
	require.Equal(t, http.StatusOK, status, out)
	assert.False(t, isMarked(h.read(id)))
}

// TestCoworkDrawer_WhereAPageIsMarkedAndAMarkedOneKeepsIt holds where a
// page is marked, at any depth but not on a file or the memory page, and
// that one moved under a page keeps its mark and is changed there
// without being refused.
func TestCoworkDrawer_WhereAPageIsMarkedAndAMarkedOneKeepsIt(t *testing.T) {
	h := newCoworkHTTP(t)
	home := h.page("Home", "page")["id"].(string)
	status, _, child := h.do("ada", http.MethodPost, drawerPages, map[string]any{"title": "Under", "parent": home})
	require.Equal(t, http.StatusCreated, status, child)
	file, err := h.store.CreateNode(context.Background(), h.acme, "ada", document.NodeDraft{Title: "a", Kind: document.NodeFile})
	require.NoError(t, err)

	_, _, tree := h.do("ada", http.MethodGet, coworkTree, nil)
	i := slices.IndexFunc(rows(tree), func(p map[string]any) bool { return p["reserved"] != nil })
	require.GreaterOrEqual(t, i, 0, "the control: the tree holds the memory page")
	memory := rows(tree)[i]["id"].(string)

	status, out := h.mark("ada", child["id"].(string), true)
	require.Equal(t, http.StatusOK, status, "a page under another: %v", out)
	for what, id := range map[string]string{"a file": file.ID, "the memory page": memory} {
		status, out := h.mark("ada", id, true)
		assert.Equal(t, http.StatusBadRequest, status, "%s: %v", what, out)
		assert.Equal(t, "cowork.drawer", out["reason"], what)
	}
	status, _, out = h.do("ada", http.MethodPost, drawerPages, map[string]any{"drawer": true, "parent": file.ID})
	assert.Equal(t, http.StatusBadRequest, status, out)
	assert.Equal(t, "cowork.drawer", out["reason"])

	id := h.page("Contracts", "page")["id"].(string)
	status, out = h.mark("ada", id, true)
	require.Equal(t, http.StatusOK, status, out)
	status, _, out = h.do("ada", http.MethodPost, drawerPages+"/"+id+"/move", map[string]any{"parent": home})
	require.Equal(t, http.StatusOK, status, out)
	status, out = h.sheet("ada", id, sheetOf(h.read(id)))
	require.Equal(t, http.StatusOK, status, "a marked page under another is changed: %v", out)
	status, _, out = h.do("ada", http.MethodPost, drawerPages+"/"+id+"/move", map[string]any{})
	require.Equal(t, http.StatusOK, status, out)
	assert.True(t, isMarked(h.read(id)))
}

// TestCoworkDrawer_TheMarkIsSealedAtRest holds that the mark is held in
// the sealed sheet and nowhere in the clear.
func TestCoworkDrawer_TheMarkIsSealedAtRest(t *testing.T) {
	h := newCoworkHTTP(t)
	status, _, made := h.do("ada", http.MethodPost, drawerPages, map[string]any{"drawer": true})
	require.Equal(t, http.StatusCreated, status, made)

	var clear, sealed []byte
	require.NoError(t, connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), nil).QueryRow(context.Background(),
		`SELECT coalesce(sheet::text, ''), sheet_sealed FROM cowork_nodes WHERE id = $1`, made["id"]).Scan(&clear, &sealed))
	assert.NotContains(t, string(clear), "drawer")
	require.NotEmpty(t, sealed)
	assert.NotContains(t, string(sealed), "drawer")
}

// TestCoworkDrawer_HistoryTakesTheMarkBack holds that a revert takes
// the mark off and puts it back, that one person's changes are taken
// back with the mark among them, and that a mark another changed after
// stays and is named.
func TestCoworkDrawer_HistoryTakesTheMarkBack(t *testing.T) {
	h := newCoworkHTTP(t)
	ada := grn.New(grn.RootOwner, "user", "ada").String()
	bob := grn.New(grn.RootOwner, "user", "bob").String()
	id := h.page("Contracts", "page")["id"].(string)
	first := versionOf(h.read(id))
	status, out := h.mark("bob", id, true)
	require.Equal(t, http.StatusOK, status, out)
	marked := versionOf(out)

	revert := func(version int) {
		t.Helper()
		status, _, out := h.do("ada", http.MethodPost, drawerPages+"/"+id+"/revert", map[string]any{"version": version})
		require.Equal(t, http.StatusOK, status, out)
	}
	revert(first)
	assert.False(t, isMarked(h.read(id)), "back to before the mark")
	revert(marked)
	assert.True(t, isMarked(h.read(id)), "and to the mark again")

	takeBack := func(principal string, since int) []any {
		t.Helper()
		status, _, out := h.do("ada", http.MethodPost, drawerPages+"/"+id+"/take-back",
			map[string]any{"principal": principal, "since": since})
		require.Equal(t, http.StatusOK, status, out)
		kept, _ := out["kept"].([]any)
		return kept
	}
	since := versionOf(h.read(id))
	status, out = h.mark("bob", id, false)
	require.Equal(t, http.StatusOK, status, out)
	assert.Empty(t, takeBack(bob, since))
	assert.True(t, isMarked(h.read(id)), "bob's unmarking is taken back")

	since = versionOf(h.read(id))
	status, out = h.mark("bob", id, false)
	require.Equal(t, http.StatusOK, status, out)
	status, out = h.mark("ada", id, true)
	require.Equal(t, http.StatusOK, status, out)
	assert.Contains(t, takeBack(bob, since), "sheet:drawer", "ada changed it after bob, so %s's stays", ada)
	assert.True(t, isMarked(h.read(id)))
}

// TestCoworkDrawer_ATreeWithoutFilesHoldsEveryPage holds that files
// under pages neither fill the tree's bound nor hide the pages beside
// them, and that a file at the top stays.
func TestCoworkDrawer_ATreeWithoutFilesHoldsEveryPage(t *testing.T) {
	ctx := context.Background()
	h := newCoworkHTTP(t)
	drawer := h.page("Drawer", "page")["id"].(string)
	add := func(title string, kind document.NodeKind, parent string) {
		t.Helper()
		_, err := h.store.CreateNode(ctx, h.acme, "ada", document.NodeDraft{Title: title, Kind: kind, Parent: parent})
		require.NoError(t, err)
	}
	// A new page goes ahead of its siblings, so the one made first is
	// last among them.
	add("deep", document.NodePage, drawer)
	for i := range 2500 {
		add("file "+strconv.Itoa(i), document.NodeFile, drawer)
	}
	want := []string{"Drawer", "loose", "deep"}
	add("loose", document.NodeFile, "")
	for i := range 10 {
		add("page "+strconv.Itoa(i), document.NodePage, "")
		want = append(want, "page "+strconv.Itoa(i))
	}

	status, _, out := h.do("ada", http.MethodGet, coworkTree, nil)
	require.Equal(t, http.StatusOK, status)
	require.NotContains(t, drawerTitles(out), "deep", "past the tree's first 2,000")

	status, _, out = h.do("ada", http.MethodGet, coworkTree+"?withoutFiles=true", nil)
	require.Equal(t, http.StatusOK, status)
	got := drawerTitles(out)
	assert.Subset(t, got, want)
	assert.NotContains(t, got, "file 0")

	status, _, out = h.do("ada", http.MethodGet, drawerPages+"?parent="+drawer+"&withoutFiles=true", nil)
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, []string{"deep"}, drawerTitles(out))

	// A search under the drawer finds the page the whole tree does not
	// hold.
	status, _, out = h.do("ada", http.MethodGet, "/v1/orgs/acme/cowork/page-search?q=deep&under="+drawer, nil)
	require.Equal(t, http.StatusOK, status, out)
	assert.Contains(t, mustJSON(t, out), `"deep"`)
}

// TestCoworkDrawer_FilesUnderAPageAreLeftOutOfItsChildren holds that a
// list of children without files keeps a file at the top with what is
// under it, and leaves out each file under a page with what is under
// that.
func TestCoworkDrawer_FilesUnderAPageAreLeftOutOfItsChildren(t *testing.T) {
	ctx := context.Background()
	h := newCoworkHTTP(t)
	add := func(title string, kind document.NodeKind, parent string) string {
		t.Helper()
		n, err := h.store.CreateNode(ctx, h.acme, "ada", document.NodeDraft{Title: title, Kind: kind, Parent: parent})
		require.NoError(t, err)
		return n.ID
	}
	children := func(parent string) []string {
		t.Helper()
		nodes, err := h.store.Children(ctx, h.acme, parent, document.Without{Files: true}, document.Cursor{}, 100)
		require.NoError(t, err)
		titles := []string{}
		for _, n := range nodes {
			titles = append(titles, n.Title)
		}
		return titles
	}
	drawer := add("Drawer", document.NodePage, "")
	loose := add("loose", document.NodeFile, "")
	add("under loose", document.NodePage, loose)
	file := add("file", document.NodeFile, drawer)
	inside := add("inside", document.NodePage, file)
	add("further", document.NodePage, inside)

	assert.ElementsMatch(t, []string{".memory", "Drawer", "loose"}, children(""))
	assert.Equal(t, []string{"under loose"}, children(loose))
	assert.Empty(t, children(drawer))
	assert.Empty(t, children(file), "what is under a file under a page")
	assert.Empty(t, children(inside), "and further down")
}

// TestCoworkDrawer_DescendantsAreOfTheOrganizationAsked holds that the
// IDs under a page are not told to another organization.
func TestCoworkDrawer_DescendantsAreOfTheOrganizationAsked(t *testing.T) {
	ctx := context.Background()
	h := newCoworkHTTP(t)
	drawer := h.page("Drawer", "page")["id"].(string)
	_, err := h.store.CreateNode(ctx, h.acme, "ada", document.NodeDraft{Title: "page", Kind: document.NodePage, Parent: drawer})
	require.NoError(t, err)

	under, err := h.store.Descendants(ctx, h.acme, drawer)
	require.NoError(t, err)
	assert.Len(t, under, 1)
	under, err = h.store.Descendants(ctx, orgRootGRN("other"), drawer)
	require.NoError(t, err)
	assert.Empty(t, under)
}

// TestCoworkDrawer_ATreeWithoutFilesStaysQuickInALargeDrawer holds that
// the files left out of the tree are not compared one by one with every
// page: with 40,000 of them that took many times the limit here.
func TestCoworkDrawer_ATreeWithoutFilesStaysQuickInALargeDrawer(t *testing.T) {
	ctx := context.Background()
	h := newCoworkHTTP(t)
	drawer := h.page("Drawer", "page")["id"].(string)
	file, err := h.store.CreateNode(ctx, h.acme, "ada", document.NodeDraft{Title: "file", Kind: document.NodeFile, Parent: drawer})
	require.NoError(t, err)

	// The copies keep the sealed title of the first, which a tree without
	// files never opens.
	p := pooled(t)
	_, err = p.Exec(ctx, `INSERT INTO cowork_nodes
		(org_grn, parent_id, position, title, kind, author_grn, editor_grn, size,
		 key_version, title_sealed, body_sealed, properties_sealed, sheet_sealed, links_sealed)
		SELECT org_grn, parent_id, position || g, title, kind, author_grn, editor_grn, size,
		 key_version, title_sealed, body_sealed, properties_sealed, sheet_sealed, links_sealed
		FROM cowork_nodes, generate_series(1, 40000) g WHERE id = $1`, file.ID)
	require.NoError(t, err)
	// The plan is chosen from these counts.
	_, err = p.Exec(ctx, `ANALYZE cowork_nodes`)
	require.NoError(t, err)

	limited, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	nodes, err := h.store.Tree(limited, h.acme, document.Without{Files: true})
	require.NoError(t, err)
	titles := []string{}
	for _, n := range nodes {
		titles = append(titles, n.Title)
	}
	assert.ElementsMatch(t, []string{".memory", "Drawer"}, titles)
}

// TestCoworkDrawer_AViewSortsByWhatAPageIs holds that 450 pages sorted
// by name, kind, size and the time of the last change are read 200 at a
// time, each once and in order.
func TestCoworkDrawer_AViewSortsByWhatAPageIs(t *testing.T) {
	ctx := context.Background()
	h := newCoworkHTTP(t)
	status, _, made := h.do("ada", http.MethodPost, drawerPages, map[string]any{"drawer": true})
	require.Equal(t, http.StatusCreated, status, made)
	id := made["id"].(string)
	view := sheetOf(made)["views"].([]any)[0].(map[string]any)["id"].(string)
	for i := range 450 {
		kind := document.NodePage
		if i%2 == 0 {
			kind = document.NodeFile
		}
		_, err := h.store.CreateNode(ctx, h.acme, "ada",
			document.NodeDraft{Title: "row " + strconv.Itoa(1000+i), Kind: kind, Parent: id})
		require.NoError(t, err)
	}
	for _, by := range []string{".changed", ".size", ".type", "title"} {
		t.Run(by, func(t *testing.T) {
			var got []map[string]any
			token, asked := "", 0
			for {
				query := map[string]any{"timeZone": "UTC", "sort": []any{map[string]any{"property": by, "direction": "ascending"}}}
				if token != "" {
					query["pageToken"] = token
				}
				status, _, out := h.do("ada", http.MethodPost, drawerPages+"/"+id+"/views/"+view+"/query", query)
				require.Equal(t, http.StatusOK, status, out)
				got = append(got, rows(out)...)
				token, _ = out["nextPageToken"].(string)
				asked++
				require.LessOrEqual(t, asked, 3)
				if token == "" {
					break
				}
			}
			seen := map[any]bool{}
			for _, p := range got {
				seen[p["id"]] = true
			}
			assert.Len(t, got, 450)
			assert.Len(t, seen, 450, "each once")
			key := map[string]string{"title": "title", ".type": "kind"}[by]
			if key == "" {
				return
			}
			assert.True(t, slices.IsSortedFunc(got, func(a, b map[string]any) int {
				return cmpStrings(a[key], b[key])
			}), "in order of "+key)
		})
	}
}

func cmpStrings(a, b any) int {
	x, _ := a.(string)
	y, _ := b.(string)
	switch {
	case x < y:
		return -1
	case x > y:
		return 1
	}
	return 0
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return string(raw)
}
