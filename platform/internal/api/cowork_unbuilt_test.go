package api_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
)

// TestCowork_APartOfARequestNotBuiltIsRefusedAndNeverPassedOver holds
// that a request that names what garam's description has and this server
// does not is answered 501 before anything is written: a comment meant
// for a conversation would otherwise stand outside it.
func TestCowork_APartOfARequestNotBuiltIsRefusedAndNeverPassedOver(t *testing.T) {
	f, store, _, _ := newBotCoworkFixture(t)
	store.nodes[liveID] = document.Node{ID: liveID, Title: "Plan", Kind: document.NodePage, Version: 1}
	for _, action := range []string{org.ActionDocumentComment, org.ActionDocumentManage} {
		f.allowed[permission{userGRNOf("member-sub"), action}] = true
	}
	node := f.path("/cowork/nodes/" + liveID)
	for name, c := range map[string]struct{ method, path, body string }{
		"a reply":                          {"POST", node + "/comments", `{"body":"x","thread":"c1"}`},
		"a comment on words":               {"POST", node + "/comments", `{"body":"x","place":{"quote":"words"}}`},
		"a reply on a copy":                {"POST", "/v1/me/cowork/copies/n1/comments", `{"body":"x","thread":"c1"}`},
		"the resolved conversations":       {"GET", node + "/comments?resolved=true", ""},
		"one conversation":                 {"GET", node + "/comments?thread=c1", ""},
		"a copy deleted over its comments": {"DELETE", "/v1/me/cowork/copies/n1?commentsRevision=4", ""},
	} {
		rec := f.do(t, c.method, c.path, c.body, f.member)
		assert.Equal(t, http.StatusNotImplemented, rec.Code, name+": "+rec.Body.String())
	}
	assert.Zero(t, store.writes)
}
