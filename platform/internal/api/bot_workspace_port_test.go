package api_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/livechannel"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/preview"
	"github.com/garamsh/garam-server/platform/internal/preview/previewtest"
	v1alpha2 "github.com/garamsh/garam/bot/api/cluster-connection/v1alpha2"
	"github.com/garamsh/garam/lib/errorx"
)

const portSandbox = "0f8e2a8c-1b4d-4c3e-9a7f-5d6b8c9e0a1b"

// fakeCluster is a bot's cluster as the live channel answers it: the
// workspace's open ports, each call it was sent, and whether it holds a
// channel at all.
type fakeCluster struct {
	mu           sync.Mutex
	disconnected bool
	open         map[int]bool
	sent         []string
}

func (c *fakeCluster) Send(_ context.Context, record string, req *http.Request) (*http.Response, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.disconnected {
		return nil, livechannel.ErrNotConnected
	}
	c.sent = append(c.sent, record+" "+req.Method+" "+req.URL.Path)
	answer := func(status int, body string) *http.Response {
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)),
			Header: http.Header{v1alpha2.SandboxHeader: {portSandbox}}}
	}
	prefix := "/v1alpha2/bots/rev/workspaces/main/"
	if !strings.HasPrefix(req.URL.Path, prefix) {
		return answer(http.StatusNotFound, `{"type":"tag:garam.sh,2026:cluster-connection/v1alpha2/unknown-workspace"}`), nil
	}
	switch call := strings.TrimPrefix(req.URL.Path, prefix); {
	case call == "ports" && req.Method == http.MethodGet:
		var ports []string
		for _, p := range []int{8080, 3000, 5173} { // not in order, as a node may answer
			if c.open[p] {
				ports = append(ports, `{"port":`+strconv.Itoa(p)+`}`)
			}
		}
		return answer(http.StatusOK, `{"ports":[`+strings.Join(ports, ",")+`]}`), nil
	case strings.HasPrefix(call, "ports/"):
		port := strings.TrimPrefix(call, "ports/")
		n, err := strconv.Atoi(port)
		if err != nil {
			return answer(http.StatusBadRequest, ""), nil
		}
		c.open[n] = req.Method == http.MethodPut
		return answer(http.StatusOK, `{"port":`+port+`}`), nil
	}
	return answer(http.StatusNotFound, ""), nil
}

// TestBotWorkspacePorts_AreOpenedByAnAdministratorAndPreviewedByAReader
// holds garam root ADR-0343 decisions 1, 2 and 4 at the browser routes:
// opening and closing a port is iam:bot.configure and listing them
// iam:bot.read, each sent on the live channel of the record the bot is
// placed on; a port's address is answered only where this garam serves
// previews; a preview's address carries a one-time code for a reader of
// the bot and for an open port alone; a bot of another organization is
// 404, a caller with no session 401, and a cluster with no channel 503
// bot_not_connected.
func TestBotWorkspacePorts_AreOpenedByAnAdministratorAndPreviewedByAReader(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	reader := f.sessionCookieFor(t, "reader-sub", "Reader")
	slug := createOrg(t, f, owner, "acme")
	require.NoError(t, f.orgs.AddMember(testCtx(t), org.NewMembership(orgGRNOf(slug), userGRNOf("reader-sub"), org.RoleMember)))
	require.NoError(t, f.orgs.AddMember(testCtx(t), org.NewMembership(orgGRNOf(slug), userGRNOf("stranger-sub"), org.RoleMember)))
	place := seedAvailability(f, slug, "rev", 1).Place
	seedAvailability(f, "other", "rev", 1)
	f.permit(
		permission{userGRNOf("owner-sub"), org.ActionBotRead}, permission{userGRNOf("owner-sub"), org.ActionBotConfigure},
		permission{userGRNOf("reader-sub"), org.ActionBotRead},
	)
	ports := "/orgs/" + slug + "/bots/rev/workspaces/main/ports"

	// A garam that holds no live channel holds none of the bot's
	// cluster, which a caller is told only once authorized.
	rec := f.do(t, "GET", ports, "", owner)
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	unheld := decodeBody[apigen.Error](t, rec)
	require.NotNil(t, unheld.Reason)
	assert.Equal(t, livechannel.ReasonNotConnected, *unheld.Reason)
	assert.Equal(t, http.StatusUnauthorized, f.do(t, "GET", ports, "").Code)

	cluster := &fakeCluster{open: map[int]bool{}}
	f.server.WithLiveCalls(cluster)

	assert.Equal(t, http.StatusForbidden, f.do(t, "PUT", ports+"/3000", "", reader).Code, "a reader opens no port")
	rec = f.do(t, "PUT", ports+"/3000", "", owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	opened := decodeBody[apigen.BotWorkspacePort](t, rec)
	assert.Equal(t, 3000, opened.Port)
	assert.Nil(t, opened.Url, "no address where this garam serves no preview")
	assert.Equal(t, []string{place.String() + " PUT /v1alpha2/bots/rev/workspaces/main/ports/3000"}, cluster.sent,
		"sent on the channel of the record the bot is placed on")

	rec = f.do(t, "POST", ports+"/3000/preview", "", reader)
	require.Equal(t, http.StatusConflict, rec.Code)
	body := decodeBody[apigen.Error](t, rec)
	require.NotNil(t, body.Reason)
	assert.Equal(t, preview.ReasonUnconfigured, *body.Reason)

	sessions := &previewtest.Store{}
	f.server.WithPreview("garam.test", preview.NewSessions(sessions))
	address := "https://3000-0f8e2a8c1b4d4c3e9a7f5d6b8c9e0a1b.preview.garam.test/"
	rec = f.do(t, "GET", ports, "", reader)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	listed := decodeBody[apigen.BotWorkspacePorts](t, rec)
	require.Len(t, listed.Ports, 1)
	require.NotNil(t, listed.Ports[0].Url)
	assert.Equal(t, address, *listed.Ports[0].Url)

	require.Equal(t, http.StatusOK, f.do(t, "PUT", ports+"/8080", "", owner).Code)
	rec = f.do(t, "GET", ports, "", reader)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	listed = decodeBody[apigen.BotWorkspacePorts](t, rec)
	require.Len(t, listed.Ports, 2)
	assert.Equal(t, []int{3000, 8080}, []int{listed.Ports[0].Port, listed.Ports[1].Port}, "lowest first")
	require.Equal(t, http.StatusNoContent, f.do(t, "DELETE", ports+"/8080", "", owner).Code)

	rec = f.do(t, "POST", ports+"/3000/preview", "", reader)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	url := decodeBody[apigen.BotWorkspacePortPreview](t, rec).Url
	assert.True(t, strings.HasPrefix(url, address+".garam-preview-session?code="), url)
	assert.Equal(t, 1, sessions.Len())
	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", ports+"/5173/preview", "", reader).Code, "a port not open")

	assert.Equal(t, http.StatusForbidden, f.do(t, "DELETE", ports+"/3000", "", reader).Code)
	assert.Equal(t, http.StatusNoContent, f.do(t, "DELETE", ports+"/3000", "", owner).Code)
	assert.JSONEq(t, `{"ports":[]}`, f.do(t, "GET", ports, "", reader).Body.String())

	stranger := f.sessionCookieFor(t, "stranger-sub", "Stranger")
	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", ports, "", stranger).Code, "a member who may not read the bot")
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", ports+"/3000/preview", "", stranger).Code)
	outsider := f.sessionCookieFor(t, "outsider-sub", "Outsider")
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", ports+"/3000/preview", "", outsider).Code,
		"a person of no part of the organization")
	assert.Equal(t, http.StatusUnauthorized, f.do(t, "GET", ports, "").Code, "no session")
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", "/orgs/"+slug+"/bots/nobody/workspaces/main/ports", "", owner).Code)
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", "/orgs/"+slug+"/bots/rev/workspaces/other/ports", "", owner).Code,
		"a workspace its cluster did not make")

	// The preview host's check (decision 2): a reader of the bot is
	// answered the record it is placed on, anyone else is refused.
	check := httptest.NewRequest(http.MethodGet, "https://"+strings.TrimPrefix(address, "https://"), nil)
	session := preview.Session{User: userGRNOf("reader-sub"), Org: orgGRNOf(slug), Bot: "rev", Workspace: "main"}
	record, err := f.server.PreviewCheck(check, session)
	require.NoError(t, err)
	assert.Equal(t, place.String(), record)
	session.User = userGRNOf("stranger-sub")
	_, err = f.server.PreviewCheck(check, session)
	assert.Equal(t, errorx.KindPermissionDenied, errorx.KindOf(err))
	session.User = userGRNOf("outsider-sub")
	_, err = f.server.PreviewCheck(check, session)
	assert.Equal(t, errorx.KindPermissionDenied, errorx.KindOf(err))

	cluster.disconnected = true
	rec = f.do(t, "GET", ports, "", reader)
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	body = decodeBody[apigen.Error](t, rec)
	require.NotNil(t, body.Reason)
	assert.Equal(t, livechannel.ReasonNotConnected, *body.Reason)
}
