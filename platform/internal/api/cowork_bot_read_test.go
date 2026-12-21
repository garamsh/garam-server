package api_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// readCheckCowork is a Cowork store of nodes that each belong to one
// organization; what a test does not reach is the embedded nil store.
type readCheckCowork struct {
	document.NodeStore
	nodes map[string]readCheckNode
}

type readCheckNode struct {
	org  string
	node document.Node
}

func (s readCheckCowork) Node(_ context.Context, orgID grn.GRN, id string) (document.Node, error) {
	n, ok := s.nodes[id]
	if !ok || n.org != orgID.Identifier {
		return document.Node{}, errorx.New(errorx.KindNotFound, "no such node")
	}
	return n.node, nil
}

var trashedAt = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func newReadCheckFixture(t *testing.T) (*registrationFixture, apigen.RegisteredBot, string) {
	t.Helper()
	f := newRegistrationFixture(t)
	f.server.WithCowork(readCheckCowork{nodes: map[string]readCheckNode{
		"plan":   {f.slug, document.Node{ID: "plan", Title: "Plan", Kind: document.NodePage}},
		"binned": {f.slug, document.Node{ID: "binned", Title: "Old", Kind: document.NodePage, TrashedAt: &trashedAt}},
		"theirs": {"other", document.Node{ID: "theirs", Title: "Theirs", Kind: document.NodePage}},
	}})
	f.allowed[permission{userGRNOf("member-sub"), org.ActionDocumentRead}] = true
	active, _ := f.activeBot(t)
	return f, active, active.Grn[len("grn:"+f.slug+"/iam/bot/"):]
}

// TestCoworkBotRead_ThePolicyDecidesARegisteredBot holds ADR-0319 at
// the route: a member who reads the organization's documents asks for a
// registered bot, the policy is asked iam:document.read on the
// organization with the bot as principal, and the answer is its allow
// or deny, never its reason. A personal bot named by no bot is allowed,
// a node in the trash is denied to any bot, and a bot or a node the
// organization does not hold is not found.
func TestCoworkBotRead_ThePolicyDecidesARegisteredBot(t *testing.T) {
	f, active, slug := newReadCheckFixture(t)
	var asked []policydecision.Question
	permitted := true
	f.probe = func(q policydecision.Question) bool {
		asked = append(asked, q)
		return permitted
	}
	path := f.path("/cowork/nodes/plan/bot-read-checks")
	ask := `{"bot":"` + slug + `"}`

	rec := f.do(t, "POST", path, ask, f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, apigen.CoworkBotReadCheckAnswerDecisionAllow, decodeBody[apigen.CoworkBotReadCheckAnswer](t, rec).Decision)
	require.Len(t, asked, 1)
	assert.Equal(t, active.Grn, asked[0].Subject.String(), "the bot is the principal")
	assert.Equal(t, org.ActionDocumentRead, asked[0].Action)
	assert.Equal(t, orgGRNOf(f.slug), asked[0].Resource, "the organization is the resource")
	assert.True(t, asked[0].Probe, "a check is a question nobody acts on")

	permitted = false
	rec = f.do(t, "POST", path, ask, f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"decision":"deny"}`, rec.Body.String(), "a refusal names no policy")

	permitted = true
	rec = f.do(t, "POST", path, `{}`, f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, apigen.CoworkBotReadCheckAnswerDecisionAllow, decodeBody[apigen.CoworkBotReadCheckAnswer](t, rec).Decision,
		"no bot: the caller's personal bot")
	assert.Len(t, asked, 2, "a personal bot acting for the caller puts nothing to the policy")

	rec = f.do(t, "POST", f.path("/cowork/nodes/binned/bot-read-checks"), ask, f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, apigen.CoworkBotReadCheckAnswerDecisionDeny, decodeBody[apigen.CoworkBotReadCheckAnswer](t, rec).Decision,
		"a node in the trash")

	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", path, `{"bot":"nobody"}`, f.member).Code, "a bot the organization holds nothing of")
	assert.Equal(t, http.StatusNotFound,
		f.do(t, "POST", f.path("/cowork/nodes/theirs/bot-read-checks"), ask, f.member).Code, "a node of another organization")
	assert.Equal(t, http.StatusNotFound,
		f.do(t, "POST", f.path("/cowork/nodes/gone/bot-read-checks"), ask, f.member).Code, "a node nobody holds")
	assert.Equal(t, http.StatusBadRequest, f.do(t, "POST", path, `{"bot":""}`, f.member).Code, "an empty bot")
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", path, ask, f.nobody).Code, "a person outside the organization")
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", path, ask, f.reader).Code, "a member who does not read its documents")
}

// TestCoworkBotRead_AnUnreachablePolicyIsUnavailable holds that a check
// the policy service cannot answer is 503, never an allow.
func TestCoworkBotRead_AnUnreachablePolicyIsUnavailable(t *testing.T) {
	f, _, slug := newReadCheckFixture(t)
	f.decisions.ExpectedCalls = nil
	f.answers(func(q policydecision.Question) (bool, error) {
		if q.Probe {
			return false, errors.New("policy service down")
		}
		return f.allowed[permission{q.Subject, q.Action}], nil
	})

	rec := f.do(t, "POST", f.path("/cowork/nodes/plan/bot-read-checks"), `{"bot":"`+slug+`"}`, f.member)
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code, rec.Body.String())
}
