package api_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
)

// TestCoworkPage_SharedAloneOpensWithoutWhatIsAboveIt holds that the
// routes a page is read, commented on, edited and exported by ask about
// that page alone, so a share of it is enough, and give no title of
// what is above it to somebody who reads nothing there.
func TestCoworkPage_SharedAloneOpensWithoutWhatIsAboveIt(t *testing.T) {
	f, store, _, _ := newCommentFixture(t)
	// A list's questions are answered as every other.
	f.probe = nil
	const above = "00000000-0000-4000-8000-0000000000aa"
	store.nodes[above] = document.Node{ID: above, Title: "Payroll", Kind: document.NodePage, Version: 1}
	store.nodes[liveID] = document.Node{ID: liveID, Parent: above, Title: "Plan", Kind: document.NodePage, Version: 1}
	reader := userGRNOf("reader-sub")
	for _, action := range []string{org.ActionDocumentRead, org.ActionDocumentComment, org.ActionDocumentWrite} {
		f.allowed[permission{reader, action}] = false
	}
	f.grants = func(q policydecision.Question) bool {
		if q.Subject != reader || q.Resource.Identifier != liveID {
			return false
		}
		switch q.Action {
		case org.ActionDocumentRead, org.ActionDocumentComment, org.ActionDocumentWrite:
			return true
		}
		return false
	}
	base := f.path("/cowork/nodes/" + liveID)

	for _, c := range []struct{ name, method, path, body string }{
		{"read", "GET", "", ""},
		{"read as a page", "GET", "page", ""},
		{"edit as a page", "PATCH", "page", `{"version":2,"body":"newer"}`},
		{"read its comments", "GET", "/comments", ""},
		{"comment", "POST", "/comments", `{"body":"ok"}`},
		{"edit", "PATCH", "", `{"version":1,"body":"new"}`},
		{"export", "GET", "/export?format=markdown", ""},
	} {
		path := base + c.path
		if c.path == "page" {
			path = f.path("/cowork/pages/" + liveID)
		}
		rec := f.do(t, c.method, path, c.body, f.reader)
		assert.Less(t, rec.Code, 300, "%s: %d %s", c.name, rec.Code, rec.Body.String())
		assert.NotContains(t, rec.Body.String(), "Payroll", c.name)
	}
}

// sharedCowork is one page of an organization and one copy of a personal
// page, both shared with whoever asks.
type sharedCowork struct {
	*commentCowork
	pages map[string]document.SharedPage
}

func (s sharedCowork) SharedWith(context.Context, string) ([]document.SharedPage, error) {
	return []document.SharedPage{s.pages["s-node"], s.pages["s-copy"]}, nil
}

func (s sharedCowork) SharedPage(_ context.Context, _, share string) (document.SharedPage, error) {
	return s.pages[share], nil
}

// TestCoworkShared_NamesTheNodeOfAnOrganizationsPageAlone holds that a
// shared page of an organization says which page it is, and that a copy
// of a personal page, whose node is its owner's, does not.
func TestCoworkShared_NamesTheNodeOfAnOrganizationsPageAlone(t *testing.T) {
	f, store, _, _ := newCommentFixture(t)
	f.probe = nil
	store.nodes[liveID] = document.Node{ID: liveID, Title: "Plan", Kind: document.NodePage, Version: 1}
	f.server.WithCowork(sharedCowork{store, map[string]document.SharedPage{
		"s-node": {Share: "s-node", Kind: document.SharedNode, Org: f.slug, Node: liveID, Role: document.RoleView},
		"s-copy": {Share: "s-copy", Kind: document.SharedCopy, Node: liveID, Role: document.RoleView},
	}})
	f.allowed[permission{userGRNOf("reader-sub"), org.ActionDocumentRead}] = true

	list := decodeBody[apigen.CoworkSharedPageList](t, f.do(t, "GET", "/me/cowork/shared", "", f.reader))
	require.Len(t, list.Pages, 2)
	require.NotNil(t, list.Pages[0].Node)
	assert.Equal(t, liveID, *list.Pages[0].Node)
	assert.Nil(t, list.Pages[1].Node)

	for share, want := range map[string]bool{"s-node": true, "s-copy": false} {
		page := decodeBody[apigen.CoworkSharedPage](t, f.do(t, "GET", "/me/cowork/shared/"+share, "", f.reader))
		assert.Equal(t, want, page.Node != nil, share)
	}
}
