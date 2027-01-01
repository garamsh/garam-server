package integration_test

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/registration"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
)

// asked sends a request with authorization, and with key's proof of it for
// the origin the server is reached at where key is not nil.
func asked(t *testing.T, client *http.Client, method, base, origin, path, body, authorization string, key *dpoptest.Key) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, base+path, strings.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", authorization)
	if key != nil {
		req.Header.Set(dpop.Header, key.Proof(t, method, origin+path, "", strings.TrimPrefix(authorization, "DPoP ")))
	}
	resp, err := client.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	read, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(read)
}

// TestServeAPI_HoldsAPlaceToTheRunsItNames holds ADR-0475 decision 3 over
// the server `serve api` builds: what names no run opens a route until its
// place began one, and after it those the bot's hub asks with no run alone.
func TestServeAPI_HoldsAPlaceToTheRunsItNames(t *testing.T) {
	w := newBotRunWorld(t, "serveruns")
	keys := newServeKeys(t)
	addr, _ := serving(t, "api", keys)
	regs := registrationpg.New(w.pool, keySpace(t, w.pool))
	credential, err := registration.NewCredential()
	require.NoError(t, err)
	require.NoError(t, regs.IssueCredential(t.Context(), w.bot, credential.Hash))
	issuer, err := identity.NewIssuer(issuerURL, keys.signing, authnpg.NewSessionStore(w.pool), nil,
		identity.WithBotOwners(regs, orgsOn(w.pool), botrecordpg.New(w.pool)), identity.WithRuns(w.runs))
	require.NoError(t, err)
	key := dpoptest.NewKey(t)
	token := func(run string) string {
		issued, err := issuer.IssueDelegation(t.Context(), identity.Delegation{
			Owner: w.owner, Bot: w.bot, Audience: issuerURL, Scope: []string{"iam:message.send", "iam:bot.secret-use"},
			ClientID: "desktop", SessionID: w.session, KeyThumbprint: key.Thumbprint(t), Lifetime: time.Minute, BotRun: run,
		})
		require.NoError(t, err)
		return "DPoP " + issued.Token
	}
	mailbox := "/v1/orgs/" + w.org.Identifier + "/registered-bots/" + w.bot.Identifier
	unnamed := token("")
	status, body := asked(t, http.DefaultClient, http.MethodGet, "http://"+addr, issuerURL, mailbox+"/mail", "", unnamed, key)
	require.Equal(t, http.StatusOK, status, body)
	reply := func() (int, string) {
		return asked(t, http.DefaultClient, http.MethodPost, "http://"+addr, "", mailbox+"/mail/"+uuid.NewString()+"/reply",
			`{"body":"x"}`, "Bearer "+credential.Token, nil)
	}
	status, body = reply()
	require.Equal(t, http.StatusNotFound, status, "it holds no such mail: %s", body)
	// An app connection is used by a bot at work.
	connection := func(authorization string) (int, string) {
		return asked(t, http.DefaultClient, http.MethodPost, "http://"+addr, issuerURL, mailbox+"/connections/token",
			`{"connection":"none"}`, authorization, key)
	}
	status, unheld := connection(unnamed)
	require.NotEqual(t, http.StatusUnauthorized, status, unheld)
	require.NotContains(t, unheld, "bot.no_run")

	run := w.begin(w.beginning())
	status, body = asked(t, http.DefaultClient, http.MethodGet, "http://"+addr, issuerURL, mailbox+"/mail", "", unnamed, key)
	assert.Equal(t, http.StatusOK, status, "its hub reads the mail with no run in hand: %s", body)
	status, body = connection(unnamed)
	assert.Equal(t, http.StatusForbidden, status, body)
	assert.Contains(t, body, "bot.no_run")
	status, body = reply()
	assert.Equal(t, http.StatusForbidden, status, body)
	assert.Contains(t, body, "bot.no_run")

	status, body = asked(t, http.DefaultClient, http.MethodGet, "http://"+addr, issuerURL, mailbox+"/mail", "", token(run.ID), key)
	assert.Equal(t, http.StatusOK, status, body)
	_, body = connection(token(run.ID))
	assert.Equal(t, unheld, body, "the run opens what its absence closes")

	status, body = asked(t, http.DefaultClient, http.MethodDelete, "http://"+addr, "", mailbox+"/bot-runs", "", "Bearer serveruns", nil)
	require.Equal(t, http.StatusNoContent, status, body)
	status, body = asked(t, http.DefaultClient, http.MethodGet, "http://"+addr, issuerURL, mailbox+"/mail", "", unnamed, key)
	assert.Equal(t, http.StatusOK, status, "an earlier desktop goes on: %s", body)
	status, body = reply()
	assert.Equal(t, http.StatusNotFound, status, body)
	var who []string
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT ARRAY[operation, actor_kind, actor_grn, item] FROM org_changes
		WHERE org_grn = $1 AND operation = 'forgetRegisteredBotRuns'`, w.org.String()).Scan(&who))
	assert.Equal(t, []string{"forgetRegisteredBotRuns", "person", w.owner.String(), w.bot.String()}, who)
}

// TestServeMachine_EndsTheRunsNobodyHolds holds that `serve machine`
// starts the sweep of the runs.
func TestServeMachine_EndsTheRunsNobodyHolds(t *testing.T) {
	w := newBotRunWorld(t, "machinesweep")
	run := w.begin(w.beginning())
	w.quiet(run.ID)
	serving(t, "machine", newServeKeys(t))
	assert.Eventually(t, func() bool { return runEnded(t, w.registrationWorld, run.ID) == "cut_off" }, 10*time.Second, 50*time.Millisecond)
}

// TestServeMachine_HoldsAPlaceToTheRunsItNames is the same over the server
// `serve machine` builds: at a route a bot's token opens and at the
// route that tells of a run.
func TestServeMachine_HoldsAPlaceToTheRunsItNames(t *testing.T) {
	w := newRegistrationWorld(t, "machineruns")
	keys := newServeKeys(t)
	addr, _ := serving(t, "machine", keys)
	base := "https://" + addr
	d := registeredDevice(t, w, base)
	const id = "decl-machineruns-reviewer"
	_, _, err := botpg.New(w.pool, keySpace(t, w.pool)).Declare(t.Context(), d.instance, id, object(t, "reviewer"))
	require.NoError(t, err)
	placed, key := bot.BotGRN(w.org.Identifier, id), dpoptest.NewKey(t)
	issuer, err := identity.NewIssuer(issuerURL, keys.signing, authnpg.NewSessionStore(w.pool), nil,
		identity.WithBotOwners(registrationpg.New(w.pool, nil), orgsOn(w.pool), botrecordpg.New(w.pool)),
		identity.WithDevices(apppg.New(w.pool)), identity.WithPlacedBots(botpg.New(w.pool, keySpace(t, w.pool))), identity.WithRuns(botrunpg.New(w.pool)))
	require.NoError(t, err)
	issued, err := issuer.IssueDelegation(t.Context(), identity.Delegation{
		Owner: w.org, Bot: placed, Audience: issuerURL, Scope: []string{"iam:message.send"},
		ClientID: d.instance.String(), KeyThumbprint: key.Thumbprint(t), Lifetime: time.Minute,
	})
	require.NoError(t, err)
	unnamed := "DPoP " + issued.Token
	post := func() (int, string) {
		return asked(t, d.client, http.MethodPost, base, string(testIssuer), "/messages",
			`{"recipient":"`+w.owner.String()+`","idempotencyKey":"k-1","body":"hello"}`, unnamed, key)
	}
	status, body := post()
	require.NotEqual(t, http.StatusForbidden, status, body)
	require.NotContains(t, body, "the runs of bots")

	status, own := d.token(t, url.Values{
		"grant_type": {"client_credentials"}, "client_id": {d.instance.String()},
		"client_assertion_type": {operator.ClientAssertionTypeJWT},
		"client_assertion":      {assertion(t, d.key, d.instance, testTokenURL, freshJTI(t), time.Now())},
	})
	require.Equal(t, http.StatusOK, status, "%v", own)
	status, body = asked(t, d.client, http.MethodGet, base, "", "/bots/"+url.PathEscape(placed.String())+"/runs/"+uuid.NewString(), "",
		"Bearer "+own["access_token"].(string), nil)
	assert.Equal(t, http.StatusNotFound, status, "there is no such run: %s", body)

	require.NoError(t, botrunpg.New(w.pool).Named(t.Context(), botrun.Place{Instance: d.instance}))
	status, body = post()
	assert.Equal(t, http.StatusForbidden, status, body)
	assert.Contains(t, body, "bot.no_run")
}
