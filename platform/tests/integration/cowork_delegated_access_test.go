//go:build policyservice

package integration_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam/lib/grn"
)

const delegatedIdentifier = "https://garam.test/api"

// delegatedKey is the key the case's issuer signs tokens with.
func delegatedKey(t *testing.T) *signer.Key {
	t.Helper()
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(private)
	require.NoError(t, err)
	key, err := signer.ParseKey(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	require.NoError(t, err)
	return key
}

// deskSessions holds the one session a desktop's delegated tokens
// stand behind.
type deskSessions struct{ owner grn.GRN }

func (deskSessions) Get(context.Context, string) (*authn.Session, error) {
	return nil, authn.ErrSessionNotFound
}

func (s deskSessions) GetByID(_ context.Context, id string) (*authn.Session, error) {
	if id != "sid-desk" {
		return nil, authn.ErrSessionNotFound
	}
	return &authn.Session{User: s.owner, ID: id, Kind: authn.SessionCLI, Key: "device-key", ExpiresAt: time.Now().Add(time.Hour)}, nil
}

// deskOrStored is a desktop's one session, and those the store holds.
type deskOrStored struct {
	deskSessions
	stored *authnpg.SessionStore
}

func (s deskOrStored) Get(ctx context.Context, token string) (*authn.Session, error) {
	return s.stored.Get(ctx, token)
}

func (s deskOrStored) GetByID(ctx context.Context, id string) (*authn.Session, error) {
	if id == "sid-desk" {
		return s.deskSessions.GetByID(ctx, id)
	}
	return s.stored.GetByID(ctx, id)
}

// asBot sends one call as the bot ada registered, by its delegated
// token for ada's desktop, and answers the status and the body.
func (w *accessWorld) asBot(method, path string, body any, scope ...string) (int, string) {
	w.t.Helper()
	return w.asDelegated(w.toBot(scope...), method, path, body)
}

// toBot is what a token of the bot ada registered is issued for, for
// ada's desktop.
func (w *accessWorld) toBot(scope ...string) identity.Delegation {
	return identity.Delegation{
		Owner: w.user("ada"), Bot: w.bot.GRN, Scope: scope, ClientID: "grn:acme/iam/instance/one", SessionID: "sid-desk",
	}
}

// asDelegated sends one call by the token of a delegation to garam's
// own routes, proved by a key made for it.
func (w *accessWorld) asDelegated(d identity.Delegation, method, path string, body any) (int, string) {
	w.t.Helper()
	held, err := w.issue(d)
	require.NoError(w.t, err)
	return w.asHolding(held, method, path, body)
}

// heldToken is a delegated token with the key it is bound to.
type heldToken struct {
	token string
	key   *dpoptest.Key
}

// issue issues a token as d says, bound to a key of its own.
func (w *accessWorld) issue(d identity.Delegation) (heldToken, error) {
	w.t.Helper()
	key := dpoptest.NewKey(w.t)
	d.Audience, d.KeyThumbprint, d.Lifetime = delegatedIdentifier, key.Thumbprint(w.t), signer.MaxDelegationLifetime
	issued, err := w.issuer.IssueDelegation(context.Background(), d)
	return heldToken{token: issued.Token, key: key}, err
}

// asHolding sends one call under a token issued before, with a proof of
// its key, and answers the status and the body.
func (w *accessWorld) asHolding(held heldToken, method, path string, body any) (int, string) {
	w.t.Helper()
	var in io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		require.NoError(w.t, err)
		in = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, w.server.URL+path, in)
	require.NoError(w.t, err)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", dpop.TokenType+" "+held.token)
	claims := dpoptest.Claims(method, delegatedIdentifier+strings.SplitN(path, "?", 2)[0], time.Now())
	claims["ath"] = dpop.TokenHash(held.token)
	req.Header.Set(dpop.Header, held.key.Sign(w.t, held.key.Header(w.t), claims))
	res, err := http.DefaultClient.Do(req)
	require.NoError(w.t, err)
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	require.NoError(w.t, err)
	return res.StatusCode, string(raw)
}

// shareOfBot is the id of the share of a page with the bot.
func (w *accessWorld) shareOfBot(page string) string {
	w.t.Helper()
	var id string
	require.NoError(w.t, w.pool.QueryRow(context.Background(),
		`SELECT id::text FROM cowork_shares WHERE node_id = $1 AND recipient_grn = $2`,
		page, w.bot.GRN.String()).Scan(&id))
	return id
}

// TestDocumentAccess_ADelegatedTokenIsAskedAsTheBotAndItsOwnerOnEveryPath
// holds ADR-0374 decision 4 at every route a bot reaches a page by: a
// page restricted to the bot and another member, whose list does not
// hold the bot's owner, is not the owner's, so the bot acting for them
// does not reach it either, whether the route answers one page or a
// list of them. The same calls reach the pages before they are
// restricted.
func TestDocumentAccess_ADelegatedTokenIsAskedAsTheBotAndItsOwnerOnEveryPath(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	slug := w.bot.GRN.Identifier
	bot := w.bot.GRN.String()

	secret := w.page("Secret plans", "page")
	todoStatus, todo := w.as("ada", http.MethodPost, nodes, map[string]any{
		"name": "Secret to-do", "type": "todo", "todo": map[string]any{"assignee": bot},
	})
	require.Equal(t, http.StatusCreated, todoStatus, todo)
	secretID, todoID := secret["id"].(string), todo["id"].(string)
	// Hub is open to all; a page under it that links it is restricted, so
	// Hub's views and backlinks are what would name that page.
	hub := w.page("Hub", "page")
	hubID := hub["id"].(string)
	noteStatus, note := w.as("ada", http.MethodPost, pages, map[string]any{
		"title": "Secret note", "kind": "page", "parent": hubID, "body": "See " + document.LinkTo("Hub", hubID),
	})
	require.Equal(t, http.StatusCreated, noteStatus, note)
	hubStatus, hub := w.as("ada", http.MethodGet, pages+"/"+hubID, nil)
	require.Equal(t, http.StatusOK, hubStatus, hub)
	view := hub["sheet"].(map[string]any)["views"].([]any)[0].(map[string]any)["id"].(string)
	ids := []string{secretID, todoID, note["id"].(string)}
	for _, id := range ids {
		w.shareWith(id, w.bot.GRN, "edit")
	}
	shared := w.shareOfBot(secretID)
	// A chat room is not shared; it is under a page that is, and the
	// restriction of that page is its own.
	status, room := w.as("ada", http.MethodPost, pages, map[string]any{"title": "Secret room", "kind": "chat_room", "parent": secretID})
	require.Equal(t, http.StatusCreated, status, room)
	roomID := room["id"].(string)
	status, out := w.as("ada", http.MethodPut, nodes+"/"+roomID+"/room/members", map[string]any{"members": []string{bot}})
	require.Equal(t, http.StatusOK, status, out)
	base := "/v1/orgs/acme/registered-bots/" + slug + "/cowork"

	type call struct {
		name, method, path string
		body               any
		scope              []string
		// lists are the routes that answer many pages, so a refusal is
		// an answer that holds none of them.
		lists bool
	}
	read, write := "iam:document.read", "iam:document.write"
	calls := func() []call {
		return []call{
			{name: "page", method: http.MethodGet, path: pages + "/" + secretID, scope: []string{read}},
			{name: "old node", method: http.MethodGet, path: nodes + "/" + secretID, scope: []string{read}},
			{name: "change page", method: http.MethodPatch, path: pages + "/" + secretID,
				body: map[string]any{"version": versionOf(secret), "title": "Taken"}, scope: []string{write}},
			{name: "page list", method: http.MethodGet, path: pages, scope: []string{read}, lists: true},
			{name: "old node list", method: http.MethodGet, path: nodes, scope: []string{read}, lists: true},
			{name: "tree", method: http.MethodGet, path: "/v1/orgs/acme/cowork/tree", scope: []string{read}, lists: true},
			{name: "page tree", method: http.MethodGet, path: "/v1/orgs/acme/cowork/page-tree", scope: []string{read}, lists: true},
			{name: "search", method: http.MethodGet, path: "/v1/orgs/acme/cowork/search?q=Secret", scope: []string{read}, lists: true},
			{name: "page search", method: http.MethodGet, path: "/v1/orgs/acme/cowork/page-search?q=Secret", scope: []string{read}, lists: true},
			{name: "backlinks", method: http.MethodGet, path: nodes + "/" + hubID + "/backlinks", scope: []string{read}, lists: true},
			{name: "page backlinks", method: http.MethodGet, path: pages + "/" + hubID + "/backlinks", scope: []string{read}, lists: true},
			{name: "view", method: http.MethodPost, path: pages + "/" + hubID + "/views/" + view + "/query",
				body: map[string]any{"timeZone": "Asia/Seoul"}, scope: []string{read}, lists: true},
			{name: "shared list", method: http.MethodGet, path: base + "/shared", scope: []string{read}, lists: true},
			{name: "shared page", method: http.MethodGet, path: base + "/shared/" + shared, scope: []string{read}},
			{name: "change shared", method: http.MethodPatch, path: base + "/shared/" + shared,
				body: map[string]any{"version": versionOf(secret), "body": "By the bot"}, scope: []string{write}},
			{name: "comment shared", method: http.MethodPost, path: base + "/shared/" + shared + "/comments",
				body: map[string]any{"body": "noted"}, scope: []string{write, "iam:document.comment"}},
			{name: "room messages", method: http.MethodGet, path: base + "/nodes/" + roomID + "/room/messages", scope: []string{read, "iam:message.send"}},
			{name: "say in room", method: http.MethodPost, path: base + "/nodes/" + roomID + "/room/messages",
				body: map[string]any{"body": "hello"}, scope: []string{"iam:message.send", "iam:document.comment"}},
			{name: "run on to-do", method: http.MethodPost, path: base + "/nodes/" + todoID + "/runs",
				body: map[string]any{"outcome": "done"}, scope: []string{write}},
			{name: "run on page", method: http.MethodPost, path: base + "/pages/" + todoID + "/runs",
				body: map[string]any{"outcome": "done"}, scope: []string{write}},
		}
	}
	holds := func(out string) bool {
		for _, id := range append([]string{roomID}, ids...) {
			if strings.Contains(out, id) {
				return true
			}
		}
		return strings.Contains(out, "Secret")
	}

	// Control: shared with the bot by the default role and its shares,
	// every call is answered.
	for _, c := range calls() {
		status, out := w.asBot(c.method, c.path, c.body, c.scope...)
		assert.Less(t, status, 300, "before the restriction, %s: %s", c.name, out)
		if c.lists {
			assert.True(t, holds(out), "before the restriction, %s lists the pages: %s", c.name, out)
		}
	}
	// The role a page says the bot holds is the lower of the bot's and of
	// its owner's: ada, who may do anything, and the bot, who edits.
	for _, id := range ids {
		assert.Equal(t, "edit", w.roleOfBot(id), "acting for a manager, an editor edits")
	}

	// The pages are restricted to oli and the bot: the bot's owner, ada,
	// is not on the list.
	for _, id := range ids {
		status, out := w.as("ada", http.MethodPut, nodes+"/"+id+"/sharing", map[string]any{
			"shares":     []map[string]any{{"recipient": w.user("ada").String(), "role": "manage"}},
			"listedOnly": true,
		})
		require.Equal(t, http.StatusOK, status, out)
		status, out = w.as("ada", http.MethodPut, nodes+"/"+id+"/sharing", map[string]any{
			"shares": []map[string]any{
				{"recipient": w.user("oli").String(), "role": "manage"},
				{"recipient": bot, "role": "edit"},
			},
			"listedOnly": true,
		})
		require.Equal(t, http.StatusOK, status, out)
		status, _ = w.as("ada", http.MethodGet, pages+"/"+id, nil)
		require.Contains(t, []int{http.StatusForbidden, http.StatusNotFound}, status, "ada is not on the list")
	}
	shared = w.shareOfBot(secretID)

	for _, c := range calls() {
		status, out := w.asBot(c.method, c.path, c.body, c.scope...)
		if c.lists && status == http.StatusOK {
			assert.False(t, holds(out), "%s lists a page its owner may not read: %s", c.name, out)
			continue
		}
		assert.Contains(t, []int{http.StatusForbidden, http.StatusNotFound}, status,
			"%s reached a page its owner may not read: %s", c.name, out)
	}
}

// TestDocumentAccess_OnARestrictedPageTheListIsTheMostAPersonHolds holds
// that where a page is shared only to those listed the role of the list
// is the most a person holds there, the organization's default role
// above it or not, for a person, a team, a bot, a bot acting for its
// owner, a page under it and the page shared with a bot; and that on a
// page not restricted the higher of the default and the share holds.
func TestDocumentAccess_OnARestrictedPageTheListIsTheMostAPersonHolds(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	slug := w.bot.GRN.Identifier
	bot := w.bot.GRN.String()
	secret := w.page("Secret", "page")
	id := secret["id"].(string)
	under := w.child("Under", id)
	underID := under["id"].(string)
	status, out := w.share(id, map[string]any{
		"shares": []map[string]any{
			{"recipient": w.user("ada").String(), "role": "manage"},
			{"recipient": w.user("bob").String(), "role": "view"},
			{"recipient": w.user("cy").String(), "role": "comment"},
			{"recipient": w.user("oli").String(), "role": "edit"},
			{"recipient": w.eng.String(), "role": "view"},
			{"recipient": bot, "role": "view"},
		},
		"listedOnly": true,
	})
	require.Equal(t, http.StatusOK, status, out)
	shared := w.shareOfBot(id)

	for who, role := range map[string]string{"bob": "view", "cy": "comment", "dee": "view"} {
		status, page := w.as(who, http.MethodGet, pages+"/"+id, nil)
		require.Equal(t, http.StatusOK, status, page)
		access, _ := page["access"].(map[string]any)
		assert.Equal(t, role, access["role"], "what %s may do is what the list gives", who)
		assert.Equal(t, http.StatusForbidden, w.edit(who, secret), "%s edits a page the list gives %s", who, role)
		assert.Equal(t, http.StatusForbidden, w.edit(who, under), "%s edits a page under it", who)
		status, _ = w.as(who, http.MethodPut, nodes+"/"+id+"/sharing", map[string]any{"shares": []map[string]any{}})
		assert.Equal(t, http.StatusForbidden, status, "%s changes who it is shared with", who)
	}
	assert.Equal(t, http.StatusCreated, w.comment("cy", id), "a comment role comments")
	assert.Equal(t, http.StatusForbidden, w.comment("bob", id), "a view role does not")

	// oli owns the organization, and the list gives them edit.
	status, page := w.as("oli", http.MethodGet, pages+"/"+id, nil)
	require.Equal(t, http.StatusOK, status, page)
	access, _ := page["access"].(map[string]any)
	assert.Equal(t, "edit", access["role"], "an owner's role adds nothing to the list")
	status, _ = w.as("oli", http.MethodPut, nodes+"/"+id+"/sharing", map[string]any{"shares": []map[string]any{}})
	assert.Equal(t, http.StatusForbidden, status, "an owner the list gives edit changes who it is shared with")

	assert.Equal(t, "view", w.roleOfBot(id), "a bot the list gives view says so, its owner a manager")
	assert.Equal(t, "view", w.roleOfBot(underID))
	base := "/v1/orgs/acme/registered-bots/" + slug + "/cowork"
	const write, comment = "iam:document.write", "iam:document.comment"
	for name, call := range map[string]struct {
		method, path string
		body         any
	}{
		"page":           {http.MethodPatch, pages + "/" + id, map[string]any{"version": versionOf(secret), "title": "By the bot"}},
		"under":          {http.MethodPatch, pages + "/" + underID, map[string]any{"version": versionOf(under), "title": "By the bot"}},
		"shared":         {http.MethodPatch, base + "/shared/" + shared, map[string]any{"version": versionOf(secret), "body": "By the bot"}},
		"comment shared": {http.MethodPost, base + "/shared/" + shared + "/comments", map[string]any{"body": "noted"}},
	} {
		status, out := w.asBot(call.method, call.path, call.body, write, comment)
		assert.Equal(t, http.StatusForbidden, status, "a bot the list gives view, acting for a manager, on %s: %s", name, out)
	}

	// Who a page is shared with is a person's to change: the route takes
	// no bot's token, whatever its scope.
	status, denied := w.asBot(http.MethodPut, nodes+"/"+id+"/sharing", map[string]any{"shares": []map[string]any{}}, write, "iam:document.manage")
	assert.Equal(t, http.StatusUnauthorized, status, denied)

	open := w.page("Open", "page")
	w.shareWith(open["id"].(string), w.user("bob"), "view")
	assert.Equal(t, http.StatusOK, w.edit("bob", open), "not restricted, the default role above the share holds")
	status, page = w.as("bob", http.MethodGet, pages+"/"+open["id"].(string), nil)
	require.Equal(t, http.StatusOK, status, page)
	access, _ = page["access"].(map[string]any)
	assert.Equal(t, "edit", access["role"], "and access.role says what is done")
}

// TestDocumentAccess_AClustersBotIsHeldToThePageForItsOrganization holds
// ADR-0373 and ADR-0382 together: the token a cluster's bot is signed
// speaks for the organization and stands behind no session, and what it
// reaches is the bot's alone. The organization's own reach opens no page
// shared only to those listed, no scope is passed over, and the token is
// refused once its declaration is deleted or its device cut.
func TestDocumentAccess_AClustersBotIsHeldToThePageForItsOrganization(t *testing.T) {
	w := newAccessWorld(t)
	ctx := context.Background()
	device := instancesOf(t, w.pool, connectorIn(t, w.pool, "acme"), 1)[0]
	const id = "decl-acme-reviewer"
	_, _, err := botpg.New(w.pool).Declare(ctx, device, id, object(t, "reviewer"))
	require.NoError(t, err)
	placed := grn.New("acme", "bot", id)
	// The world's own loop delivers the bot to the policy service.
	require.Eventually(t, func() bool { return len(outboxMarks(t, w.pool)) == 0 }, 10*time.Second, 50*time.Millisecond)

	ask := func(method, path string, body any, scope ...string) (int, string) {
		return w.asDelegated(identity.Delegation{
			Owner: grn.Org("acme"), Bot: placed, Scope: scope, ClientID: device.String(),
		}, method, path, body)
	}
	const read, write = "iam:document.read", "iam:document.write"
	page := w.page("Plans", "page")
	path := pages + "/" + page["id"].(string)
	change := func() map[string]any {
		_, now := w.as("ada", http.MethodGet, path, nil)
		return map[string]any{"version": versionOf(now), "title": "By the bot " + time.Now().String()}
	}

	// Its worker role gives it every page of the organization that is not
	// shut (ADR-0373 decision 2), and no share names it.
	status, raw := ask(http.MethodGet, path, nil, read)
	require.Equal(t, http.StatusOK, status, raw)
	assert.Contains(t, raw, `"role":"view"`, "a token that only reads is answered no more")
	status, raw = ask(http.MethodPatch, path, change(), write)
	require.Equal(t, http.StatusOK, status, raw)
	status, _ = ask(http.MethodPatch, path, change(), read)
	assert.Equal(t, http.StatusForbidden, status, "the scope is the token's own")

	w.list(page["id"].(string), true)
	status, raw = ask(http.MethodGet, path, nil, read)
	assert.Contains(t, []int{http.StatusForbidden, http.StatusNotFound}, status, raw)
	status, raw = ask(http.MethodGet, pages, nil, read)
	require.Equal(t, http.StatusOK, status, raw)
	assert.NotContains(t, raw, page["id"].(string), "nor is it in a list")
	w.list(page["id"].(string), false)
	status, raw = ask(http.MethodGet, path, nil, read)
	require.Equal(t, http.StatusOK, status, "opened again: "+raw)

	// A stream it holds open asks this again at each keep-alive.
	held := func(issued time.Time) error {
		return w.issuer.StillAccepted(ctx, identity.Accepted{
			Owner: grn.Org("acme"), Bot: placed, ClientID: device.String(), IssuedAt: issued})
	}
	apps, keys := apppg.New(w.pool), connectorKeys(t)
	require.NoError(t, apps.BindKey(ctx, device, keys[0], nil))
	require.NoError(t, held(time.Now()))
	require.NoError(t, apps.RevokeKey(ctx, device, keys[0].KID()))
	require.ErrorIs(t, held(time.Now()), identity.ErrDelegationRefused, "the key that asked was withdrawn")
	require.NoError(t, apps.BindKey(ctx, device, keys[1], nil))
	require.NoError(t, held(time.Now().Add(time.Minute)), "a token asked for with the key it holds now")

	// A bot declared where no trigger marks it for the feed is one the
	// policy service has not heard of, which is asked again.
	unmarked := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) {
		cfg.ConnConfig.RuntimeParams["session_replication_role"] = "replica"
	})
	_, _, err = botpg.New(unmarked).Declare(ctx, device, "decl-acme-unheard", object(t, "unheard"))
	require.NoError(t, err)
	execSQL(t, w.pool, `INSERT INTO bot_identifiers (grn, kind) VALUES ('grn:acme/iam/bot/decl-acme-unheard', 'declared')`)
	status, raw = w.asDelegated(identity.Delegation{
		Owner: grn.Org("acme"), Bot: grn.New("acme", "bot", "decl-acme-unheard"), Scope: []string{read}, ClientID: device.String(),
	}, http.MethodGet, path, nil)
	assert.Equal(t, http.StatusServiceUnavailable, status, raw)

	// A token of a declaration that was deleted since is accepted no
	// more, and none is issued.
	token := func() identity.Delegation {
		return identity.Delegation{Owner: grn.Org("acme"), Bot: placed, Scope: []string{read}, ClientID: device.String()}
	}
	before, err := w.issue(token())
	require.NoError(t, err)
	status, raw = w.asHolding(before, http.MethodGet, path, nil)
	require.Equal(t, http.StatusOK, status, raw)
	_, err = botpg.New(w.pool).Tombstone(ctx, device, id)
	require.NoError(t, err)
	status, raw = w.asHolding(before, http.MethodGet, path, nil)
	assert.Equal(t, http.StatusUnauthorized, status, raw)
	_, err = w.issue(token())
	assert.ErrorIs(t, err, identity.ErrNotDelegable)

	_, err = w.pool.Exec(ctx, `DELETE FROM instances WHERE grn = $1`, device.String())
	require.NoError(t, err)
	require.ErrorIs(t, held(time.Now().Add(time.Minute)), identity.ErrDelegationRefused, "the device is gone")
}
