//go:build policyservice

package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/registration"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
)

// botOfBob registers a bot that bob, a member, owns, and answers it with
// a credential of its own.
func (w *accessWorld) botOfBob() (registration.Bot, string) {
	w.t.Helper()
	ctx := context.Background()
	regs := registrationpg.New(w.pool, keySpace(w.t, w.pool))
	b, err := regs.Request(ctx, w.acme, w.user("bob"), offer)
	require.NoError(w.t, err)
	b, err = regs.Approve(ctx, b.GRN, b.SoulVersion)
	require.NoError(w.t, err)
	c, err := registration.NewCredential()
	require.NoError(w.t, err)
	require.NoError(w.t, regs.IssueCredential(ctx, b.GRN, c.Hash))
	w.rp.deliver(w.t)
	return b, c.Token
}

// byCredential sends one call with a bot's own credential and answers the
// status.
func (w *accessWorld) byCredential(token, method, path string, body any) int {
	w.t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(w.t, err)
	req, err := http.NewRequest(method, w.server.URL+path, bytes.NewReader(raw))
	require.NoError(w.t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	require.NoError(w.t, err)
	require.NoError(w.t, res.Body.Close())
	return res.StatusCode
}

// TestDocumentAccess_ABotsOwnCredentialDoesNothingItsOwnerMayNot holds
// ADR-0374 decision 4 as amended: a page shared with a personal bot
// alone, or restricted to it, is not the bot's to open where its owner
// may not, and is once the owner holds it too.
func TestDocumentAccess_ABotsOwnCredentialDoesNothingItsOwnerMayNot(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	bot, token := w.botOfBob()
	page := w.page("Plans", "page")
	id := page["id"].(string)
	change := func() int {
		_, now := w.as("ada", http.MethodGet, pages+"/"+id, nil)
		return w.byCredential(token, http.MethodPatch, pages+"/"+id, map[string]any{"version": versionOf(now), "title": "By the bot"})
	}

	w.shareWith(id, bot.GRN, "edit")
	w.rp.deliver(t)
	refused(t, change(), "the owner only views")

	status, out := w.share(id, map[string]any{"shares": []map[string]any{
		{"recipient": bot.GRN.String(), "role": "edit"}, {"recipient": w.user("bob").String(), "role": "edit"},
	}})
	require.Equal(t, http.StatusOK, status, out)
	w.rp.deliver(t)
	assert.Equal(t, http.StatusOK, change(), "the owner may edit too")

	status, out = w.share(id, map[string]any{
		"shares":     []map[string]any{{"recipient": bot.GRN.String(), "role": "edit"}},
		"listedOnly": true,
	})
	require.Equal(t, http.StatusOK, status, out)
	w.rp.deliver(t)
	refused(t, w.byCredential(token, http.MethodGet, pages+"/"+id, nil), "a list without the owner")
}

// TestDocumentAccess_ATaskGivenToABotStillOpensToItsOwnCredential holds
// that giving a task shares its page with the owner too, so that the bot
// works on it.
func TestDocumentAccess_ATaskGivenToABotStillOpensToItsOwnCredential(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	bot, token := w.botOfBob()
	id := w.page("Ship", "page")["id"].(string)

	status, out := w.assign("ada", id, bot.GRN.String())
	require.Equal(t, http.StatusOK, status, out)
	w.rp.deliver(t)

	_, now := w.as("ada", http.MethodGet, pages+"/"+id, nil)
	assert.Equal(t, http.StatusOK,
		w.byCredential(token, http.MethodPatch, pages+"/"+id, map[string]any{"version": versionOf(now), "title": "Done"}))
}
