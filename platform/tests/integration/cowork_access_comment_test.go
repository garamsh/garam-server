//go:build policyservice

package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/identity"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
)

// The cases here hold the comments of garam ADR-0379 against the real
// policy service.

// TestDocumentAccess_ACommenterWithoutWriteCommentsUntilTheReadIsTaken
// holds that document.comment comments, resolves and deletes one's own
// and edits nothing, on the page's own route and by a share, and that
// both go with the read.
func TestDocumentAccess_ACommenterWithoutWriteCommentsUntilTheReadIsTaken(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	page := w.page("Plans", "page")
	id := page["id"].(string)
	w.shareWith(id, w.user("bob"), "comment")
	share := w.shareOf("bob", "Plans")
	require.NotEmpty(t, share)
	bases := []string{nodes + "/" + id + "/comments", "/v1/me/cowork/shared/" + share + "/comments"}
	refused(t, w.edit("bob", page), "bob does not edit")
	var last string
	for _, base := range bases {
		status, out := w.as("bob", http.MethodPost, base, map[string]any{"body": "noted"})
		require.Equal(t, http.StatusCreated, status, out)
		last = out["id"].(string)
		status, out = w.as("bob", http.MethodPatch, base+"/"+last, map[string]any{"resolved": true})
		require.Equal(t, http.StatusOK, status, out)
		status, out = w.as("cy", http.MethodPost, nodes+"/"+id+"/comments", map[string]any{"body": "not mine"})
		assert.Equal(t, http.StatusForbidden, status, "a viewer comments nothing: %v", out)
	}
	status, out := w.as("ada", http.MethodPost, bases[0], map[string]any{"body": "from ada"})
	require.Equal(t, http.StatusCreated, status, out)
	status, _ = w.as("bob", http.MethodDelete, bases[0]+"/"+out["id"].(string), nil)
	assert.Equal(t, http.StatusForbidden, status, "another's is not bob's to delete")
	status, _ = w.as("ada", http.MethodDelete, bases[0]+"/"+last, nil)
	assert.Equal(t, http.StatusNoContent, status, "whoever manages the page deletes it")

	w.listOnly(id)
	for _, base := range bases {
		for _, c := range []struct {
			method, path string
			body         any
		}{
			{http.MethodGet, base, nil}, {http.MethodPost, base, map[string]any{"body": "still"}},
			{http.MethodPatch, base + "/" + last, map[string]any{"resolved": false}}, {http.MethodDelete, base + "/" + last, nil},
		} {
			status, out := w.as("bob", c.method, c.path, c.body)
			refused(t, status, c.method+" "+c.path)
			assert.False(t, mentions(out, "from ada"))
		}
	}
}

// TestDocumentAccess_ACommentTellsWhoReadsThePageAlone holds that a
// mention of someone who may not read the page is answered as unreached
// and told to nobody, and that a notice goes with the read.
func TestDocumentAccess_ACommentTellsWhoReadsThePageAlone(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	page := w.page("Merger", "page")
	id := page["id"].(string)
	inbox := func(who string) []any {
		t.Helper()
		status, out := w.as(who, http.MethodGet, "/v1/me/cowork/notices", nil)
		require.Equal(t, http.StatusOK, status, out)
		return out["notices"].([]any)
	}
	say := func() map[string]any {
		t.Helper()
		status, out := w.as("ada", http.MethodPost, nodes+"/"+id+"/comments",
			map[string]any{"body": "[@Bob](person:" + w.user("bob").String() + ") [@Cy](person:" + w.user("cy").String() + ")"})
		require.Equal(t, http.StatusCreated, status, out)
		return out
	}
	w.listOnly(id, "bob")
	out := say()
	assert.Equal(t, []any{w.user("cy").String()}, out["unreached"])
	assert.Empty(t, inbox("cy"))
	require.Len(t, inbox("bob"), 1)
	told := inbox("bob")[0].(map[string]any)
	assert.Equal(t, "mentioned", told["kind"])
	assert.Equal(t, out["id"], told["comment"])
	assert.Equal(t, id, told["page"])
	w.listOnly(id)
	assert.Empty(t, inbox("bob"))
}

// saidOn is the conversations on a page as ada reads them, resolved ones
// or open ones.
func (w *accessWorld) saidOn(id string, resolved bool) string {
	w.t.Helper()
	status, out := w.as("ada", http.MethodGet, fmt.Sprintf("%s/%s/comments?resolved=%t", nodes, id, resolved), nil)
	require.Equal(w.t, http.StatusOK, status, out)
	raw, err := json.Marshal(out)
	require.NoError(w.t, err)
	return string(raw)
}

// toldBot counts the notices kept for the bot.
func (w *accessWorld) toldBot() int {
	w.t.Helper()
	return countRows(w.t, w.pool, `SELECT count(*) FROM cowork_notices WHERE bot_grn = $1`, w.bot.GRN.String())
}

// TestDocumentAccess_ABotCommentsWithinTheScopeOfItsToken holds that a
// token for document.comment alone comments and is answered nothing
// another said, on the page and by the bot's share: it does not list,
// resolve, reopen, change or comment on words, and what is refused
// changes nothing.
func TestDocumentAccess_ABotCommentsWithinTheScopeOfItsToken(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	id := w.page("Plans", "page")["id"].(string)
	w.list(id, false, given{w.bot.GRN, "comment"})
	const read, comment, manage = "iam:document.read", "iam:document.comment", "iam:document.manage"
	status, out := w.as("ada", http.MethodPost, nodes+"/"+id+"/comments", map[string]any{"body": "from ada"})
	require.Equal(t, http.StatusCreated, status, out)
	adas := out["id"].(string)
	for _, base := range []string{
		nodes + "/" + id + "/comments",
		"/v1/orgs/acme/registered-bots/" + w.bot.GRN.Identifier + "/cowork/shared/" + w.shareOfBot(id) + "/comments",
	} {
		status, raw := w.asBot(http.MethodPost, base, map[string]any{"body": "by the bot", "thread": adas}, comment)
		require.Equal(t, http.StatusCreated, status, raw)
		assert.NotContains(t, raw, "from ada")
		var own struct{ ID string }
		require.NoError(t, json.Unmarshal([]byte(raw), &own))

		was := w.saidOn(id, false)
		for _, c := range []struct {
			method, path string
			body         any
			scope        []string
		}{
			{http.MethodGet, base, nil, []string{comment}},
			{http.MethodPatch, base + "/" + adas, map[string]any{"resolved": true}, []string{comment}},
			{http.MethodPatch, base + "/" + own.ID, map[string]any{"body": "changed"}, []string{comment}},
			{http.MethodPatch, base + "/" + adas, map[string]any{"resolved": true}, []string{read}},
			{http.MethodPost, base, map[string]any{"body": "x"}, []string{read}},
			{http.MethodPost, base, map[string]any{"body": "x", "place": map[string]any{"quote": "no such words"}}, []string{comment}},
			{http.MethodDelete, base + "/" + own.ID, nil, []string{read}},
			{http.MethodDelete, base + "/" + adas, nil, []string{read, comment, manage}},
			{http.MethodPost, base, map[string]any{"body": "[@Bob](person:" + w.user("bob").String() + ")"}, []string{read, comment}},
		} {
			status, raw := w.asBot(c.method, c.path, c.body, c.scope...)
			assert.Equal(t, http.StatusForbidden, status, "%s %v %v: %s", c.method, c.body, c.scope, raw)
			assert.NotContains(t, raw, "from ada")
		}
		assert.Equal(t, was, w.saidOn(id, false), "what is refused changes nothing")

		status, raw = w.asBot(http.MethodPatch, base+"/"+adas, map[string]any{"resolved": true}, read, comment)
		require.Equal(t, http.StatusOK, status, raw)
		assert.Contains(t, raw, "from ada")
		assert.Contains(t, w.saidOn(id, true), "from ada")
		status, raw = w.asBot(http.MethodPatch, base+"/"+adas, map[string]any{"resolved": false}, read, comment)
		require.Equal(t, http.StatusOK, status, raw)
		status, raw = w.asBot(http.MethodDelete, base+"/"+own.ID, nil, comment)
		assert.Equal(t, http.StatusNoContent, status, raw)
	}
}

// TestDocumentAccess_ABotIsToldAndSaysNothingOnAPageItsOwnerMayNotRead
// holds that a bot listed on a page its owner is not on is told nothing
// said there and says nothing, and that both come back with the owner.
func TestDocumentAccess_ABotIsToldAndSaysNothingOnAPageItsOwnerMayNotRead(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	id := w.page("Merger", "page")["id"].(string)
	base, bot := nodes+"/"+id+"/comments", w.bot.GRN.String()
	mention := func() map[string]any {
		t.Helper()
		status, out := w.as("oli", http.MethodPost, base, map[string]any{"body": "from oli [@Bot](person:" + bot + ")"})
		require.Equal(t, http.StatusCreated, status, out)
		return out
	}
	w.list(id, true, given{w.user("oli"), "manage"}, given{w.bot.GRN, "comment"})
	out := mention()
	require.NotContains(t, out, "unreached", "the control: its owner reads the page")
	require.Equal(t, 1, w.toldBot())
	first := out["id"].(string)
	scope := []string{"iam:document.read", "iam:document.comment"}
	status, raw := w.asBot(http.MethodGet, base, nil, scope...)
	require.Equal(t, http.StatusOK, status, raw)

	listed := func(to ...given) {
		t.Helper()
		status, out := w.as("oli", http.MethodPut, nodes+"/"+id+"/sharing", map[string]any{
			"shares": w.shares(append(to, given{w.user("oli"), "manage"}, given{w.bot.GRN, "comment"})), "listedOnly": true})
		require.Equal(t, http.StatusOK, status, out)
	}
	listed()
	told := w.toldBot()
	assert.Equal(t, []any{bot}, mention()["unreached"])
	assert.Equal(t, told, w.toldBot())
	for _, at := range []string{base, "/v1/orgs/acme/registered-bots/" + w.bot.GRN.Identifier + "/cowork/shared/" + w.shareOfBot(id) + "/comments"} {
		for _, c := range []struct {
			method, path string
			body         any
		}{
			{http.MethodGet, at, nil}, {http.MethodPost, at, map[string]any{"body": "still"}},
			{http.MethodPatch, at + "/" + first, map[string]any{"resolved": true}}, {http.MethodDelete, at + "/" + first, nil},
		} {
			status, raw := w.asBot(c.method, c.path, c.body, scope...)
			refused(t, status, c.method+" "+c.path)
			assert.NotContains(t, raw, "from oli")
		}
	}
	listed(given{w.user("ada"), "view"})
	assert.NotContains(t, mention(), "unreached")
	assert.Equal(t, told+1, w.toldBot())
}

// TestDocumentAccess_AnEndedBotIsToldAndSaysNothing holds that a bot
// whose registration ended is told nothing and that the token it was
// given before is taken no more, on a page its share still names.
func TestDocumentAccess_AnEndedBotIsToldAndSaysNothing(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	id := w.page("Plans", "page")["id"].(string)
	w.list(id, false, given{w.bot.GRN, "comment"})
	base, bot := nodes+"/"+id+"/comments", w.bot.GRN.String()
	mention := map[string]any{"body": "from ada [@Bot](person:" + bot + ")"}
	asked := w.toBot("iam:document.read", "iam:document.comment")
	held, err := w.issue(asked)
	require.NoError(t, err)
	status, out := w.as("ada", http.MethodPost, base, mention)
	require.Equal(t, http.StatusCreated, status, out)
	require.NotContains(t, out, "unreached", "the control: it is active")
	first := out["id"].(string)
	status, raw := w.asHolding(held, http.MethodPost, base, map[string]any{"body": "by the bot"})
	require.Equal(t, http.StatusCreated, status, "the control: the token is taken: %s", raw)

	require.NoError(t, registrationpg.New(w.pool, keySpace(t, w.pool)).End(context.Background(), w.bot.GRN))
	_, err = w.issue(asked)
	assert.ErrorIs(t, err, identity.ErrNotDelegable, "no other token is issued")
	told := w.toldBot()
	status, out = w.as("ada", http.MethodPost, base, mention)
	require.Equal(t, http.StatusCreated, status, out)
	assert.Equal(t, []any{bot}, out["unreached"])
	assert.Equal(t, told, w.toldBot())
	was := w.saidOn(id, false)
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, base, nil}, {http.MethodPost, base, map[string]any{"body": "still"}},
		{http.MethodPatch, base + "/" + first, map[string]any{"resolved": true}}, {http.MethodDelete, base + "/" + first, nil},
	} {
		status, raw := w.asHolding(held, c.method, c.path, c.body)
		assert.Equal(t, http.StatusUnauthorized, status, "%s: %s", c.method, raw)
		assert.NotContains(t, raw, "from ada")
	}
	assert.Equal(t, was, w.saidOn(id, false))
}
