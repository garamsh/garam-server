//go:build policyservice

package integration_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/botrecord"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	relaygrpc "github.com/garamsh/garam-server/platform/internal/policyrelay/grpc"
	"github.com/garamsh/garam/lib/grn"
)

// deskRun is a run of a task of Bob's on his PC, with the token his
// desktop exchanged for it.
type deskRun struct {
	*accessWorld
	page, errand, bot string
	fresh             bool
	conversation      float64
	held              heldToken
}

// signsIn makes the session of who a desktop's, bound to a key.
func (w *accessWorld) signsIn(who string) *dpoptest.Key {
	w.t.Helper()
	device := dpoptest.NewKey(w.t)
	execSQL(w.t, w.pool, `UPDATE sessions SET kind = 'cli', name = 'desktop', refresh_hash = $3, refresh_expires_at = now() + interval '1 day',
		cnf_jkt = $2, last_used_at = now() WHERE token_hash = $1`, authn.HashToken(w.tokens[who]), device.Thumbprint(w.t), uuid.NewString())
	return device
}

// exchange asks garam's token endpoint for a token of the bot for an
// errand, bound to key, as the desktop holding device does, and answers
// what the endpoint did.
func (w *accessWorld) exchange(who string, device, key *dpoptest.Key, bot, errand string) (int, map[string]any) {
	w.t.Helper()
	return w.exchangeFor("iam:document.read iam:document.write", who, device, key, bot, errand)
}

// exchangeFor is exchange that asks for scope.
func (w *accessWorld) exchangeFor(scope, who string, device, key *dpoptest.Key, bot, errand string) (int, map[string]any) {
	w.t.Helper()
	now := time.Now()
	header := device.Header(w.t)
	header["typ"] = identity.AssertionType
	assertion := device.Sign(w.t, header, map[string]any{
		"sub": bot, "aud": delegatedIdentifier + identity.TokenPath, "jti": uuid.NewString(),
		"iat": now.Unix(), "exp": now.Add(time.Minute).Unix(), "cnf": map[string]any{"jwk": key.PublicJWK(w.t)},
	})
	res, err := http.PostForm(w.server.URL+identity.TokenPath, url.Values{
		"grant_type":         {identity.GrantTypeTokenExchange},
		"subject_token":      {w.tokens[who]},
		"subject_token_type": {identity.TokenTypeAccessToken},
		"actor_token":        {assertion},
		"actor_token_type":   {identity.TokenTypeJWT},
		"audience":           {delegatedIdentifier},
		"scope":              {scope},
		"errand":             {errand},
	})
	require.NoError(w.t, err)
	defer res.Body.Close()
	var out map[string]any
	require.NoError(w.t, json.NewDecoder(res.Body).Decode(&out))
	return res.StatusCode, out
}

// begins gives Bob's bot his task, takes the run on his PC and
// exchanges for its token.
func (w *accessWorld) begins(page string) deskRun {
	w.t.Helper()
	bot, _, err := botrecord.DeclarePersonal(context.Background(), botrecordpg.New(w.pool), w.user("bob"),
		botrecord.Declaration{Name: "Scout", PC: errandDesk})
	require.NoError(w.t, err)
	run := deskRun{accessWorld: w, page: page, errand: uuid.NewString(), bot: bot.GRN.String()}
	status, task := w.as("bob", http.MethodGet, pages+"/"+page+"/task", nil)
	require.Equal(w.t, http.StatusOK, status, task)
	status, out := w.as("bob", http.MethodPut, tasks+"/"+page+"/errand",
		map[string]any{"id": run.errand, "bot": run.bot, "over": task["last"].(map[string]any)["id"]})
	require.Equal(w.t, http.StatusOK, status, out)
	device, key := w.signsIn("bob"), dpoptest.NewKey(w.t)
	status, out = w.as("bob", http.MethodPost, "/v1/me/errands/"+run.errand+"/take",
		map[string]any{"pc": errandDesk, "key": key.Thumbprint(w.t)})
	require.Equal(w.t, http.StatusOK, status, out)
	run.fresh, run.conversation = out["fresh"].(bool), out["conversation"].(float64)
	status, out = w.exchange("bob", device, dpoptest.NewKey(w.t), run.bot, run.errand)
	assert.Equal(w.t, http.StatusBadRequest, status, "a key that did not take the run: %v", out)
	assert.Equal(w.t, "invalid_grant", out["error"], "a key that did not take the run")
	status, out = w.exchange("bob", device, key, run.bot, run.errand)
	require.Equal(w.t, http.StatusOK, status, out)
	run.held = heldToken{token: out["access_token"].(string), key: key}
	return run
}

// asRun sends one call with the run's token.
func (r deskRun) asRun(method, path string, body any) (int, map[string]any) {
	r.t.Helper()
	status, raw := r.asHolding(r.held, method, path, body)
	out := map[string]any{}
	if raw != "" {
		require.NoError(r.t, json.Unmarshal([]byte(raw), &out), raw)
	}
	return status, out
}

// titles are those of the pages under the task as the run lists them.
func (r deskRun) titles() []string {
	r.t.Helper()
	status, out := r.asRun(http.MethodGet, pages+"?parent="+r.page, nil)
	require.Equal(r.t, http.StatusOK, status, out)
	titles := []string{}
	for _, p := range out["pages"].([]any) {
		titles = append(titles, p.(map[string]any)["title"].(string))
	}
	return titles
}

// guards has a guardrail of Ada's in force until the case ends.
func (w *accessWorld) drafts(name, text string) {
	w.t.Helper()
	at := policyrelay.Write{Writer: w.user("ada"), Org: orgRootGRN("acme"), ID: name}
	require.NoError(w.t, relaygrpc.New(w.rp.client).Create(context.Background(), at, name,
		policyrelay.Body{Kind: policyrelay.KindGuardrail, Text: text}))
}

func (w *accessWorld) guards(name, text string) {
	w.t.Helper()
	ctx, relay := context.Background(), relaygrpc.New(w.rp.client)
	at := policyrelay.Write{Writer: w.user("ada"), Org: orgRootGRN("acme"), ID: name}
	require.NoError(w.t, relay.Create(ctx, at, name, policyrelay.Body{Kind: policyrelay.KindGuardrail, Text: text}))
	require.NoError(w.t, relay.Activate(ctx, at))
}

// TestDocumentAccess_ARunReadsAndWritesFromItsExchangeOn holds ADR-0395
// decisions 12, 13, 14 and 19 from the desktop's exchange to what is
// written, against the database and the real policy service.
func TestDocumentAccess_ARunReadsAndWritesFromItsExchangeOn(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	page := w.page("Ship", "page")["id"].(string)
	status, out := w.assign("ada", page, w.user("bob").String())
	require.Equal(t, http.StatusOK, status, out)
	open, narrow := w.child("Open", page)["id"].(string), w.child("Narrow", page)["id"].(string)
	status, out = w.share(narrow, map[string]any{"listedOnly": true, "shares": []map[string]any{
		{"recipient": w.user("ada").String(), "role": "manage"}, {"recipient": w.user("bob").String(), "role": "edit"},
	}})
	require.Equal(t, http.StatusOK, status, out)
	r := w.begins(page)
	assert.True(t, r.fresh)

	status, out = r.asRun(http.MethodGet, pages+"/"+page, nil)
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, []string{"Open"}, r.titles())
	status, out = w.as("bob", http.MethodGet, pages+"/"+narrow, nil)
	require.Equal(t, http.StatusOK, status, "control: its owner reads it: %v", out)
	status, out = r.asRun(http.MethodGet, pages+"/"+narrow, nil)
	assert.Equal(t, http.StatusForbidden, status, out)

	// Each write is the bot's, and says whose.
	status, out = r.asRun(http.MethodPost, pages+"/"+page+"/edits", map[string]any{"version": 1, "blocks": []map[string]any{{"text": "found"}}})
	require.Equal(t, http.StatusOK, status, out)
	require.Equal(t, "applied", out["outcome"], out)
	version := out["version"].(float64)
	status, out = r.asRun(http.MethodPost, pages, map[string]any{"parent": page, "title": "Notes", "body": "found"})
	require.Equal(t, http.StatusCreated, status, out)
	assert.Equal(t, r.bot, out["author"])
	made := out["id"].(string)
	status, out = r.asRun(http.MethodPost, nodes+"/"+page+"/comments", map[string]any{"body": "noted"})
	require.Equal(t, http.StatusCreated, status, out)
	_, out = r.asRun(http.MethodGet, pages+"/"+page+"/task", nil)
	over := out["last"].(map[string]any)["id"]
	status, out = r.asRun(http.MethodPost, pages+"/"+page+"/task/moves", map[string]any{"move": "progress", "note": "half", "over": over})
	require.Equal(t, http.StatusOK, status, out)

	whose := func(by, on any) {
		t.Helper()
		assert.Equal(t, map[string]any{"id": r.bot, "name": "Scout", "bot": true}, by)
		assert.Equal(t, w.user("bob").String(), on.(map[string]any)["id"])
	}
	_, out = w.as("ada", http.MethodGet, pages+"/"+page+"/task/moves", nil)
	last := out["moves"].([]any)[0].(map[string]any)
	assert.Equal(t, "progress", last["move"])
	whose(last["by"], last["for"])
	_, out = w.as("ada", http.MethodGet, nodes+"/"+page+"/comments", nil)
	first := out["threads"].([]any)[0].(map[string]any)["first"].(map[string]any)
	assert.Equal(t, r.bot, first["author"])
	assert.Equal(t, w.user("bob").String(), first["for"].(map[string]any)["id"])
	_, out = w.as("ada", http.MethodGet, pages+"/"+page+"/versions", nil)
	kept := out["versions"].([]any)[0].(map[string]any)
	assert.GreaterOrEqual(t, kept["version"], version)
	on := kept["errands"].([]any)[0].(map[string]any)
	whose(on["bot"], on["for"])
	status, _ = w.as("dee", http.MethodGet, pages+"/"+made, nil)
	assert.Equal(t, http.StatusOK, status, "whoever reads the task reads what is made under it")

	for name, c := range map[string][2]string{
		"the page's name":      {http.MethodPatch, pages + "/" + page},
		"its shares":           {http.MethodGet, nodes + "/" + page + "/sharing"},
		"the pages at the top": {http.MethodGet, pages},
		"its deletion":         {http.MethodDelete, pages + "/" + page},
	} {
		status, out := r.asRun(c[0], c[1], map[string]any{})
		assert.Contains(t, []int{http.StatusForbidden, http.StatusUnauthorized}, status, "%s: %v", name, out)
	}
	status, out = r.asRun(http.MethodPost, pages+"/"+page+"/task/moves", map[string]any{"move": "assign", "to": w.user("dee").String(), "over": over})
	assert.Equal(t, http.StatusForbidden, status, out)

	// A policy of the organization's own shuts one reader of the task out
	// of a page the run has read.
	status, out = r.asRun(http.MethodGet, pages+"/"+open, nil)
	require.Equal(t, http.StatusOK, status, out)
	w.guards("dee-reads-no-open", `forbid (principal == Iam::User::"`+w.user("dee").String()+`", action == Iam::Action::"document.read", resource == Iam::Document::"`+
		grn.New("acme", "document", open).String()+`");`)
	status, _ = w.as("dee", http.MethodGet, pages+"/"+open, nil)
	require.NotEqual(t, http.StatusOK, status, "control: the guardrail holds")
	assert.Equal(t, []string{"Notes"}, r.titles())
	status, out = r.asRun(http.MethodPost, nodes+"/"+page+"/comments", map[string]any{"body": "what Open says"})
	require.Equal(t, http.StatusConflict, status, out)
	assert.Equal(t, "cowork.errand_readers", reason(out))
	_, out = w.as("bob", http.MethodGet, "/v1/me/errands/"+r.errand, nil)
	assert.Equal(t, "asking", out["state"])
	status, out = r.asRun(http.MethodGet, pages+"/"+page, nil)
	assert.Equal(t, http.StatusConflict, status, "a run that waits on its owner reads nothing: %v", out)
}

// TestDocumentAccess_AShareMadeWiderStopsWhatARunRead holds decision 14
// against a share made while a run is at work.
func TestDocumentAccess_AShareMadeWiderStopsWhatARunRead(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	page := w.page("Ship", "page")["id"].(string)
	status, out := w.assign("ada", page, w.user("bob").String())
	require.Equal(t, http.StatusOK, status, out)
	under := w.child("Notes", page)["id"].(string)
	two := []map[string]any{{"recipient": w.user("ada").String(), "role": "manage"}, {"recipient": w.user("bob").String(), "role": "edit"}}
	for _, id := range []string{page, under} {
		status, out = w.share(id, map[string]any{"listedOnly": true, "shares": two})
		require.Equal(t, http.StatusOK, status, out)
	}
	r := w.begins(page)
	assert.Equal(t, []string{"Notes"}, r.titles())
	comment := func() (int, map[string]any) {
		return r.asRun(http.MethodPost, nodes+"/"+page+"/comments", map[string]any{"body": "noted"})
	}
	status, out = comment()
	require.Equal(t, http.StatusCreated, status, out)
	status, out = w.share(page, map[string]any{"listedOnly": true,
		"shares": append(two, map[string]any{"recipient": w.eng.String(), "role": "view"})})
	require.Equal(t, http.StatusOK, status, out)
	status, out = comment()
	require.Equal(t, http.StatusConflict, status, out)
	assert.Equal(t, "cowork.errand_readers", reason(out))
	assert.False(t, strings.Contains(out["detail"].(string), "Notes"), "the refusal names no page")
}
