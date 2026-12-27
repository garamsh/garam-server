package api_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/grn"
)

// TestCoworkPaths_APageAboveIsNamedOnlyToItsReaders holds ADR-0373 on
// every answer that carries a page's path: a page above that the caller
// may not read keeps its place and not its title.
func TestCoworkPaths_APageAboveIsNamedOnlyToItsReaders(t *testing.T) {
	f, store, _, _ := newBotCoworkFixture(t)
	const top, mid, leaf = "00000000-0000-4000-8000-000000000001", "00000000-0000-4000-8000-000000000002", "00000000-0000-4000-8000-000000000003"
	store.nodes[top] = document.Node{ID: top, Title: "Company"}
	store.nodes[mid] = document.Node{ID: mid, Parent: top, Title: "Layoffs"}
	store.nodes[leaf] = document.Node{ID: leaf, Parent: mid, Title: "Notes"}
	store.versions = []document.NodeVersion{{Version: 1}}
	store.room = document.Room{Meetings: []document.Meeting{{ID: "m", Page: leaf, Title: "Notes"}}}
	hidden := grn.New(f.slug, "document", mid)
	f.probe = func(q policydecision.Question) bool { return q.Resource != hidden }
	const shown = "/Company/…/Notes"

	rec := f.do(t, "GET", f.path("/cowork/nodes/"+leaf), "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	node := decodeBody[apigen.CoworkNode](t, rec)
	assert.Equal(t, shown, node.Path)
	assert.Equal(t, "/Company/…", node.Parent)

	rec = f.do(t, "GET", f.path("/cowork/nodes/"+leaf+"/versions"), "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, shown, decodeBody[apigen.CoworkNodeVersionList](t, rec).Versions[0].Path)

	rec = f.do(t, "GET", f.path("/cowork/nodes/"+leaf+"/versions/1"), "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, shown, decodeBody[apigen.CoworkNodeVersion](t, rec).Path)

	before := f.batches.Load()
	rec = f.do(t, "GET", f.path("/cowork/nodes/"+leaf+"/room"), "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, shown, decodeBody[apigen.CoworkRoom](t, rec).Meetings[0].PagePath)
	assert.EqualValues(t, 2, f.batches.Load()-before, "one batch for the meetings' pages and one for all above them")
}
