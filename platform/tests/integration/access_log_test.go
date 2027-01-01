package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	accesslogpg "github.com/garamsh/garam-server/platform/internal/accesslog/postgres"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/cli"
	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	operatorpg "github.com/garamsh/garam-server/platform/internal/operator/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// logRecords is the policy service's side of the access log: records
// held newest first, read from a position as the service reads them.
type logRecords struct {
	records []policyrelay.AuditRecord
	err     error
	// asked is the last question read.
	asked policyrelay.AccessQuery
}

func (l *logRecords) ListAccess(_ context.Context, q policyrelay.AccessQuery) (policyrelay.Accessed, error) {
	l.asked = q
	var out policyrelay.Accessed
	for _, r := range l.records {
		after := q.Before == nil || r.FirstAt.Before(q.Before.At) || r.FirstAt.Equal(q.Before.At) && r.ID < q.Before.ID
		if after && len(out.Records) < q.Limit {
			out.Records = append(out.Records, r)
		}
	}
	return out, l.err
}

type accessLogWorld struct {
	p         *pgxpool.Pool
	org       grn.GRN
	ada, bob  grn.GRN
	tokens    map[grn.GRN]string
	decisions *currentDecisions
	documents *documentpg.Store
	records   *logRecords
	server    *api.Server
	url       string
}

func newAccessLogWorld(t *testing.T) *accessLogWorld {
	t.Helper()
	ctx := context.Background()
	p := pool(t)
	w := &accessLogWorld{p: p, org: orgRootGRN("acme"), records: &logRecords{}, tokens: map[grn.GRN]string{},
		ada: grn.New(grn.RootOwner, user.ServiceType, "ada"), bob: grn.New(grn.RootOwner, user.ServiceType, "bob")}
	require.NoError(t, orgpg.New(p).CreateOrg(ctx, org.NewOrganization(w.org, "acme")))
	sessions := authnpg.NewSessionStore(p)
	for who, role := range map[grn.GRN]org.Role{w.ada: org.RoleOwner, w.bob: org.RoleMember} {
		require.NoError(t, userpg.New(p).Create(ctx, user.New(who, who.Identifier)))
		require.NoError(t, orgpg.New(p).AddMember(ctx, org.NewMembership(w.org, who, role)))
		token, err := authn.NewToken()
		require.NoError(t, err)
		require.NoError(t, sessions.Create(ctx, token, authn.NewSession(who, time.Hour)))
		w.tokens[who] = token
	}
	// The rows the fixtures made are not the ones a test reads.
	execSQL(t, p, `DELETE FROM org_changes`)
	w.decisions = newCurrentDecisions(p)
	w.documents = documentpg.New(p, yjsEngine(t), spaceKeys(t))
	keys := w.documents.Scoped(seal.AccessPages)
	srv := api.NewServer(userpg.New(p), orgpg.New(p), botpg.NewExecutionStore(p), operatorpg.New(p), nil,
		sessions, nil, nil, nil, nil, w.decisions, cli.NewAuthorityService(p, w.decisions),
		api.Config{SessionTTL: time.Hour, TokenURL: "https://machine.garam.test/oauth/token"}).
		WithCowork(w.documents).
		WithAccessLog(api.AccessLog{Store: accesslogpg.New(p), Records: w.records,
			Key: func(ctx context.Context, g grn.GRN) (page *seal.Page, err error) {
				err = keys.WithPages(ctx, "seal access log page", func(_ pgx.Tx, pages seal.PageKeys) error {
					page, err = pages.Write(ctx, seal.Owner{GRN: g.String()}, g.String())
					return err
				})
				return page, err
			}})
	w.server = srv
	server := httptest.NewServer(apigen.HandlerWithOptions(srv, apigen.StdHTTPServerOptions{ErrorHandlerFunc: api.BindingError}))
	t.Cleanup(server.Close)
	w.url = server.URL
	require.NotEmpty(t, os.Getenv("GARAM_TEST_DATABASE_URL"))
	return w
}

// get reads the log as who, answering the status and the page.
func (w *accessLogWorld) get(t *testing.T, who grn.GRN, query url.Values) (int, apigen.AccessLogPage) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, w.url+"/v1/orgs/acme/access-log?"+query.Encode(), nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+w.tokens[who])
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	var page apigen.AccessLogPage
	if res.StatusCode == http.StatusOK {
		require.NoError(t, json.Unmarshal(body, &page), "%s", body)
	}
	return res.StatusCode, page
}

func (w *accessLogWorld) changed(t *testing.T, at time.Time, kind, item string) {
	t.Helper()
	execSQL(t, w.p, `INSERT INTO org_changes (org_grn, at, operation, kind, item, actor_kind, actor_grn)
		VALUES ($1, $2, 'updateThing', $3, $4, 'person', $5)`, w.org.String(), at, kind, item, w.ada.String())
}

// Lines of one time, of both of the platform's tables and of the policy
// service's records, are each answered once however the pages are cut.
func TestAccessLog_PagesLoseNoLineOfOneTime(t *testing.T) {
	w := newAccessLogWorld(t)
	at := time.Now().UTC().Add(-time.Minute).Truncate(time.Microsecond)
	helper := grn.New(w.org.Identifier, "bot", "reg-1")
	execSQL(t, w.p, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version)
		VALUES ($1, $2, $3, 'Helper', 'active', 'on_this_pc', 'Reads.', 1)`, helper.String(), w.org.String(), w.bob.String())
	execSQL(t, w.p, `DELETE FROM org_changes`)
	for range 5 {
		w.changed(t, at, "members", w.bob.String())
		execSQL(t, w.p, `INSERT INTO registered_bot_access_traces (bot_grn, actor, target, opened_at, recorded_at)
			VALUES ($1, 'owner', 'chat', $2, $2)`, helper.String(), at)
	}
	for id := int64(5); id > 0; id-- {
		w.records.records = append(w.records.records, policyrelay.AuditRecord{ID: id, Kind: policyrelay.AuditWrite,
			FirstAt: at, LastAt: at, Count: 1, Subject: w.ada.String(), Outcome: "created", PolicyIDs: []string{"p1"}})
	}
	for _, size := range []string{"1", "3", "4"} {
		var ids []string
		query := url.Values{"pageSize": {size}}
		for range 20 {
			status, page := w.get(t, w.ada, query)
			require.Equal(t, http.StatusOK, status)
			for _, l := range page.Lines {
				ids = append(ids, l.Id)
			}
			if page.NextPageToken == nil {
				break
			}
			query.Set("pageToken", *page.NextPageToken)
		}
		assert.Len(t, ids, 15, "pageSize %s: %v", size, ids)
		slices.Sort(ids)
		assert.Len(t, slices.Compact(ids), 15, "pageSize %s", size)
	}
}

func TestAccessLog_ATokenReadsItsOwnQuestionAlone(t *testing.T) {
	w := newAccessLogWorld(t)
	at := time.Now().UTC().Add(-time.Minute)
	w.changed(t, at, "members", w.bob.String())
	w.changed(t, at, "members", w.bob.String())
	status, page := w.get(t, w.ada, url.Values{"pageSize": {"1"}})
	require.Equal(t, http.StatusOK, status)
	require.NotNil(t, page.NextPageToken)
	token := *page.NextPageToken

	status, _ = w.get(t, w.ada, url.Values{"pageSize": {"2"}, "pageToken": {token}})
	assert.Equal(t, http.StatusOK, status)
	status, _ = w.get(t, w.ada, url.Values{"pageToken": {token}, "kind": {"members"}})
	assert.Equal(t, http.StatusBadRequest, status)
	altered := []byte(token)
	altered[len(altered)/2] ^= 1
	status, _ = w.get(t, w.ada, url.Values{"pageToken": {string(altered)}})
	assert.Equal(t, http.StatusBadRequest, status)
	status, _ = w.get(t, w.bob, url.Values{})
	assert.Equal(t, http.StatusForbidden, status)
}

// A page the reader may not read is neither named on its line nor found
// by its title.
func TestAccessLog_APageTheReaderMayNotReadIsNotFoundByItsTitle(t *testing.T) {
	ctx := context.Background()
	w := newAccessLogWorld(t)
	made, err := w.documents.CreateNode(ctx, w.org, w.ada.String(), document.NodeDraft{Title: "Quarterly layoffs", Kind: document.NodePage})
	require.NoError(t, err)
	execSQL(t, w.p, `DELETE FROM org_changes`)
	w.changed(t, time.Now().UTC().Add(-time.Minute), "skills", made.ID)
	search := url.Values{"q": {"layoffs"}}

	status, page := w.get(t, w.ada, search)
	require.Equal(t, http.StatusOK, status)
	require.Len(t, page.Lines, 1)
	require.NotNil(t, page.Lines[0].Item)
	require.NotNil(t, page.Lines[0].Item.Name)
	assert.Equal(t, "Quarterly layoffs", *page.Lines[0].Item.Name)

	w.decisions.forbidOn(w.ada, org.ActionDocumentRead, grn.New(w.org.Identifier, "document", made.ID))
	status, page = w.get(t, w.ada, search)
	require.Equal(t, http.StatusOK, status)
	assert.Empty(t, page.Lines)
	status, page = w.get(t, w.ada, url.Values{})
	require.Equal(t, http.StatusOK, status)
	require.Len(t, page.Lines, 1)
	assert.Nil(t, page.Lines[0].Item)
}

// A page is answered whole or not at all.
func TestAccessLog_ASourceThatDoesNotAnswerRefusesThePage(t *testing.T) {
	w := newAccessLogWorld(t)
	w.changed(t, time.Now().UTC().Add(-time.Minute), "members", w.bob.String())
	w.records.err = errors.New("down")
	status, _ := w.get(t, w.ada, url.Values{})
	assert.Equal(t, http.StatusServiceUnavailable, status)
}

// A bot's opening is a line for a reader who may register bots; another
// is told that openings are held back.
func TestAccessLog_OpeningsAreAskedForWithBotRegistration(t *testing.T) {
	w := newAccessLogWorld(t)
	helper := grn.New(w.org.Identifier, "bot", "reg-1")
	execSQL(t, w.p, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version)
		VALUES ($1, $2, $3, 'Helper', 'active', 'on_this_pc', 'Reads.', 1)`, helper.String(), w.org.String(), w.bob.String())
	execSQL(t, w.p, `INSERT INTO registered_bot_access_traces (bot_grn, actor, target, opened_at)
		VALUES ($1, 'owner', 'chat', now() - interval '1 minute')`, helper.String())
	execSQL(t, w.p, `DELETE FROM org_changes`)

	status, page := w.get(t, w.ada, url.Values{})
	require.Equal(t, http.StatusOK, status)
	require.Len(t, page.Lines, 1)
	assert.Equal(t, "bot.chat-opened", page.Lines[0].Event)
	require.NotNil(t, page.Lines[0].Who.Grn)
	assert.Equal(t, w.bob.String(), *page.Lines[0].Who.Grn)
	assert.False(t, page.OpenedWithheld)

	w.decisions.forbid(w.ada, org.ActionBotRegister)
	status, page = w.get(t, w.ada, url.Values{})
	require.Equal(t, http.StatusOK, status)
	assert.Empty(t, page.Lines)
	assert.True(t, page.OpenedWithheld)
}

// The sign-in a change was made in is told on the reader's own lines
// alone.
func TestAccessLog_TheSignInIsOnTheReadersOwnLines(t *testing.T) {
	w := newAccessLogWorld(t)
	sessions, err := authnpg.NewSessionStore(w.p).List(context.Background(), w.ada)
	require.NoError(t, err)
	require.Len(t, sessions, 1)
	at := time.Now().UTC().Add(-time.Minute)
	for i, who := range []grn.GRN{w.ada, w.bob} {
		execSQL(t, w.p, `INSERT INTO org_changes (org_grn, at, operation, kind, item, actor_kind, actor_grn)
			VALUES ($1, $2, 'updateThing', 'members', $3, 'person', $3)`,
			w.org.String(), at.Add(-time.Duration(i)*time.Second), who.String())
	}
	// The trigger takes the sign-in from the request, which this write is
	// of none, so it is set after.
	execSQL(t, w.p, `UPDATE org_changes SET session_id = $1`, sessions[0].ID)

	status, page := w.get(t, w.ada, url.Values{})
	require.Equal(t, http.StatusOK, status)
	require.Len(t, page.Lines, 2)
	assert.NotNil(t, page.Lines[0].SignIn)
	assert.Nil(t, page.Lines[1].SignIn)
}

// What a search found is asked of the reader again on each page.
func TestAccessLog_ALaterPageFindsWhatTheReaderStillReads(t *testing.T) {
	w := newAccessLogWorld(t)
	made, err := w.documents.CreateNode(context.Background(), w.org, w.ada.String(),
		document.NodeDraft{Title: "Quarterly layoffs", Kind: document.NodePage})
	require.NoError(t, err)
	execSQL(t, w.p, `DELETE FROM org_changes`)
	for range 2 {
		w.changed(t, time.Now().UTC().Add(-time.Minute), "skills", made.ID)
	}
	query := url.Values{"q": {"layoffs"}, "pageSize": {"1"}}
	status, page := w.get(t, w.ada, query)
	require.Equal(t, http.StatusOK, status)
	require.NotNil(t, page.NextPageToken)
	query.Set("pageToken", *page.NextPageToken)
	status, page = w.get(t, w.ada, query)
	require.Equal(t, http.StatusOK, status)
	require.Len(t, page.Lines, 1)

	w.decisions.forbidOn(w.ada, org.ActionDocumentRead, grn.New(w.org.Identifier, "document", made.ID))
	status, page = w.get(t, w.ada, query)
	require.Equal(t, http.StatusOK, status)
	assert.Empty(t, page.Lines)
}

// A rule's own name is searched for a reader who may read the rules.
func TestAccessLog_RulesAreSearchedByNameForWhoReadsThem(t *testing.T) {
	w := newAccessLogWorld(t)
	status, _ := w.get(t, w.ada, url.Values{"q": {"quarter"}})
	require.Equal(t, http.StatusOK, status)
	require.NotNil(t, w.records.asked.Search)
	assert.Equal(t, "quarter", w.records.asked.Search.Name)

	w.decisions.forbid(w.ada, org.ActionPolicyRead)
	status, _ = w.get(t, w.ada, url.Values{"q": {"quarter"}})
	require.Equal(t, http.StatusOK, status)
	assert.Empty(t, w.records.asked.Search.Name)
}

// A name a row holds, of a thing or of what it was, is told with the
// thing alone, and a thing that is gone is named to a reader who may
// read every one of its kind.
func TestAccessLog_AHeldNameGoesWithItsThing(t *testing.T) {
	w := newAccessLogWorld(t)
	kept, gone := grn.New(w.org.Identifier, "group", "kept"), grn.New(w.org.Identifier, "group", "gone")
	execSQL(t, w.p, `INSERT INTO groups (grn, org_grn, name, roles, policies, created_at, updated_at)
		VALUES ($1, $2, 'Kept', '{}', '{}', now(), now())`, kept.String(), w.org.String())
	execSQL(t, w.p, `DELETE FROM org_changes`)
	execSQL(t, w.p, `INSERT INTO org_changes (org_grn, at, operation, kind, item, item_name, before, actor_kind, actor_grn)
		VALUES ($1, now() - interval '1 minute', 'deleteGroup', 'teams', $2, 'Old team', '{"name": "Old team"}', 'person', $3)`,
		w.org.String(), gone.String(), w.ada.String())

	status, page := w.get(t, w.ada, url.Values{})
	require.Equal(t, http.StatusOK, status)
	require.Len(t, page.Lines, 1)
	require.NotNil(t, page.Lines[0].Item)
	require.NotNil(t, page.Lines[0].Item.Name)
	require.NotNil(t, page.Lines[0].Before)
	require.NotNil(t, page.Lines[0].Before.Name)

	w.decisions.forbidOn(w.ada, org.ActionGroupRead, kept)
	status, page = w.get(t, w.ada, url.Values{})
	require.Equal(t, http.StatusOK, status)
	require.Len(t, page.Lines, 1)
	assert.Nil(t, page.Lines[0].Item)
	assert.Nil(t, page.Lines[0].Before)
	status, page = w.get(t, w.ada, url.Values{"q": {"Old team"}})
	require.Equal(t, http.StatusOK, status)
	assert.Empty(t, page.Lines, "nor is it found by that name")

	// Nor do names the reader may not be told count as more found.
	execSQL(t, w.p, `INSERT INTO org_changes (org_grn, operation, kind, item, item_name, actor_kind)
		SELECT $1, 'deleteGroup', 'teams', $2 || n, 'Old team ' || n, 'person' FROM generate_series(1, 60) n`,
		w.org.String(), gone.String())
	status, page = w.get(t, w.ada, url.Values{"q": {"Old team"}})
	require.Equal(t, http.StatusOK, status)
	require.NotNil(t, page.QHasMore)
	assert.False(t, *page.QHasMore)
}

// bobsBot registers a bot of bob's in the organization at, and one
// opening of its chat.
func (w *accessLogWorld) bobsBot(t *testing.T, at grn.GRN, id string) grn.GRN {
	t.Helper()
	g := grn.New(at.Identifier, "bot", id)
	execSQL(t, w.p, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version)
		VALUES ($1, $2, $3, 'Helper', 'active', 'on_this_pc', 'Reads.', 1)`, g.String(), at.String(), w.bob.String())
	execSQL(t, w.p, `INSERT INTO registered_bot_access_traces (bot_grn, actor, target, opened_at)
		VALUES ($1, 'owner', 'chat', now() - interval '1 minute')`, g.String())
	return g
}

func events(page apigen.AccessLogPage) []string {
	out := []string{}
	for _, l := range page.Lines {
		out = append(out, l.Event)
	}
	slices.Sort(out)
	return out
}

// Another organization's changes, openings and count are none of this
// one's.
func TestAccessLog_AnotherOrganizationsLinesAreNotRead(t *testing.T) {
	w := newAccessLogWorld(t)
	globex := orgRootGRN("globex")
	require.NoError(t, orgpg.New(w.p).CreateOrg(context.Background(), org.NewOrganization(globex, "globex")))
	w.bobsBot(t, globex, "reg-9")
	execSQL(t, w.p, `DELETE FROM org_changes`)
	for _, kind := range []string{"person", "machine"} {
		execSQL(t, w.p, `INSERT INTO org_changes (org_grn, operation, kind, item, item_name, actor_kind, actor_grn)
			VALUES ($1, 'updateThing', 'members', $2, 'Elsewhere', $3, $2)`, globex.String(), w.bob.String(), kind)
	}

	for _, query := range []url.Values{{}, {"q": {"Elsewhere"}}, {"who": {w.bob.String()}}} {
		status, page := w.get(t, w.ada, query)
		require.Equal(t, http.StatusOK, status)
		assert.Empty(t, page.Lines, "%v", query)
		require.NotNil(t, page.AutomaticCount)
		assert.Zero(t, *page.AutomaticCount, "%v", query)
	}
}

// Each condition of a question leaves out what it does not ask for.
func TestAccessLog_AConditionLeavesOutWhatItDoesNotAsk(t *testing.T) {
	w := newAccessLogWorld(t)
	helper := w.bobsBot(t, w.org, "reg-1")
	execSQL(t, w.p, `INSERT INTO registered_bot_access_traces (bot_grn, actor, target, opened_at)
		VALUES ($1, 'owner', 'credential', now() - interval '1 minute')`, helper.String())
	execSQL(t, w.p, `DELETE FROM org_changes`)
	row := func(operation, actorKind string, actor grn.GRN, age time.Duration) {
		t.Helper()
		execSQL(t, w.p, `INSERT INTO org_changes (org_grn, at, operation, kind, item, actor_kind, actor_grn)
			VALUES ($1, $2, $3, 'members', $4, $5, $6)`,
			w.org.String(), time.Now().UTC().Add(-age), operation, w.bob.String(), actorKind, actor.String())
	}
	row("byAda", "person", w.ada, time.Minute)
	row("byBob", "person", w.bob, time.Minute)
	row("byGaram", "garam", w.ada, time.Minute)
	row("longAgo", "person", w.ada, 8*24*time.Hour)

	past := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	month := time.Now().UTC().Add(-30 * 24 * time.Hour).Format(time.RFC3339)
	for _, tt := range []struct {
		name  string
		query url.Values
		want  []string
		count int32
	}{
		{"nothing asked", url.Values{}, []string{"bot.chat-opened", "byAda", "byBob"}, 1},
		{"by one", url.Values{"who": {w.ada.String()}}, []string{"byAda"}, 1},
		{"with the automatic", url.Values{"automatic": {"true"}}, []string{"bot.chat-opened", "byAda", "byBob", "byGaram"}, 1},
		{"refusals", url.Values{"result": {"denied"}}, []string{}, 0},
		{"one kind", url.Values{"kind": {"members"}}, []string{"byAda", "byBob"}, 1},
		{"from long ago", url.Values{"from": {month}}, []string{"bot.chat-opened", "byAda", "byBob", "longAgo"}, 1},
		{"to an hour ago", url.Values{"from": {month}, "to": {past}}, []string{"longAgo"}, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			status, page := w.get(t, w.ada, tt.query)
			require.Equal(t, http.StatusOK, status)
			assert.Equal(t, tt.want, events(page))
			require.NotNil(t, page.AutomaticCount)
			assert.Equal(t, tt.count, *page.AutomaticCount)
		})
	}
}

// oneRule is a policy service that lists one rule, "p1".
type oneRule struct{ policyrelay.Service }

func (oneRule) List(context.Context, grn.GRN, grn.GRN) ([]policyrelay.Policy, error) {
	return []policyrelay.Policy{{ID: "p1", Name: "Layoffs"}}, nil
}

// What the reader may not read is not named on a line, under whichever
// permission it is read, nor found by its name.
func TestAccessLog_WhatTheReaderMayNotReadIsNotNamed(t *testing.T) {
	w := newAccessLogWorld(t)
	w.bobsBot(t, w.org, "reg-1")
	execSQL(t, w.p, `DELETE FROM org_changes`)
	w.server.WithPolicyRelay(oneRule{})
	w.records.records = []policyrelay.AuditRecord{{ID: 1, Kind: policyrelay.AuditWrite, FirstAt: time.Now().UTC().Add(-time.Minute),
		Subject: w.ada.String(), Outcome: "rule.updated", PolicyIDs: []string{"p1"}, NameFrom: "No layoffs", NameTo: "Layoffs"}}

	status, page := w.get(t, w.ada, url.Values{})
	require.Equal(t, http.StatusOK, status)
	require.Len(t, page.Lines, 2)
	for _, l := range page.Lines {
		require.NotNil(t, l.Item, l.Event)
	}

	w.decisions.forbid(w.ada, org.ActionPolicyRead)
	w.decisions.forbid(w.ada, org.ActionBotRead)
	status, page = w.get(t, w.ada, url.Values{})
	require.Equal(t, http.StatusOK, status)
	require.Len(t, page.Lines, 2)
	for _, l := range page.Lines {
		assert.Nil(t, l.Item, l.Event)
		if l.Before != nil {
			assert.Nil(t, l.Before.Name, l.Event)
		}
		if l.After != nil {
			assert.Nil(t, l.After.Name, l.Event)
		}
	}

	execSQL(t, w.p, `INSERT INTO org_changes (org_grn, operation, kind, item, actor_kind)
		VALUES ($1, 'updateThing', 'members', $2, 'person')`, w.org.String(), w.bob.String())
	w.records.records = nil
	status, page = w.get(t, w.ada, url.Values{"kind": {"members"}, "q": {"bob"}})
	require.Equal(t, http.StatusOK, status)
	require.Len(t, page.Lines, 1)
	require.NotNil(t, page.Lines[0].Item)
	w.decisions.forbid(w.ada, org.ActionOrgMemberList)
	status, page = w.get(t, w.ada, url.Values{"kind": {"members"}})
	require.Equal(t, http.StatusOK, status)
	require.Len(t, page.Lines, 1)
	assert.Nil(t, page.Lines[0].Item)
	status, page = w.get(t, w.ada, url.Values{"kind": {"members"}, "q": {"bob"}})
	require.Equal(t, http.StatusOK, status)
	assert.Empty(t, page.Lines)
}

// A member, who asked and where a thing was placed are left out where
// the reader may not read them: a GRN's identifier says a name too.
func TestAccessLog_WhoAndWhereTheReaderMayNotReadAreLeftOut(t *testing.T) {
	w := newAccessLogWorld(t)
	project := grn.New(w.org.Identifier, "project", "acquire-initech")
	execSQL(t, w.p, `INSERT INTO projects (grn, org_grn, name, roles, policies, created_at, updated_at)
		VALUES ($1, $2, 'Acquire', '{}', '{}', now(), now())`, project.String(), w.org.String())
	execSQL(t, w.p, `DELETE FROM org_changes`)
	execSQL(t, w.p, `INSERT INTO org_changes (org_grn, operation, kind, item, member_grn, asked_by, after, actor_kind)
		VALUES ($1, 'addProjectMember', 'projects', $2, $3, ARRAY[$3], jsonb_build_object('place', $2::text), 'person')`,
		w.org.String(), project.String(), w.bob.String())
	line := func() apigen.AccessLogLine {
		t.Helper()
		status, page := w.get(t, w.ada, url.Values{})
		require.Equal(t, http.StatusOK, status)
		require.Len(t, page.Lines, 1)
		return page.Lines[0]
	}

	l := line()
	require.NotNil(t, l.Member)
	require.NotNil(t, l.AskedBy)
	require.NotNil(t, l.After)
	require.NotNil(t, l.After.Place)

	w.decisions.forbid(w.ada, org.ActionOrgMemberList)
	w.decisions.forbidOn(w.ada, org.ActionProjectRead, project)
	l = line()
	assert.Nil(t, l.Member)
	assert.Nil(t, l.AskedBy)
	assert.Nil(t, l.After)
}

// A thing of a type the log cannot name is not told.
func TestAccessLog_AThingOfAnUnknownTypeIsNotTold(t *testing.T) {
	w := newAccessLogWorld(t)
	execSQL(t, w.p, `INSERT INTO org_changes (org_grn, operation, kind, item, item_name, actor_kind)
		VALUES ($1, 'updateThing', 'bots', $2, 'Lay off', 'person')`,
		w.org.String(), grn.New(w.org.Identifier, "task", "t1").String())

	status, page := w.get(t, w.ada, url.Values{})
	require.Equal(t, http.StatusOK, status)
	require.Len(t, page.Lines, 1)
	assert.Nil(t, page.Lines[0].Item)
}

// A line is called by the operation that made it, and by the change's
// own name only where no operation is known.
func TestAccessLog_ALineIsCalledByItsOperation(t *testing.T) {
	w := newAccessLogWorld(t)
	execSQL(t, w.p, `INSERT INTO org_changes (org_grn, operation, event, kind, item, before, after, actor_kind)
		VALUES ($1, 'setOrgMember', 'member_role_changed', 'members', $2, '{"role": "member"}', '{"role": "admin"}', 'person'),
		       ($1, NULL, 'member_suspended', 'members', $2, '{"role": "member"}', '{"role": "member"}', 'person')`,
		w.org.String(), w.bob.String())

	status, page := w.get(t, w.ada, url.Values{})
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, []string{"member_suspended", "setOrgMember"}, events(page))
}

// A bot's owner is found in the changes as in the openings.
func TestAccessLog_ABotsOwnerIsSearched(t *testing.T) {
	w := newAccessLogWorld(t)
	execSQL(t, w.p, `INSERT INTO org_changes (org_grn, operation, kind, item, actor_kind, actor_grn, owner_grn)
		VALUES ($1, 'updateThing', 'bots', $2, 'bot', $2, $3)`,
		w.org.String(), grn.New(w.org.Identifier, "bot", "reg-7").String(), w.bob.String())
	execSQL(t, w.p, `INSERT INTO org_changes (org_grn, operation, kind, item, actor_kind, owner_grn)
		VALUES ($1, 'updateThing', 'bots', 'x', 'garam', $2)`, w.org.String(), w.bob.String())

	status, page := w.get(t, w.ada, url.Values{"q": {"bob"}})
	require.Equal(t, http.StatusOK, status)
	assert.Len(t, page.Lines, 1)
	require.NotNil(t, page.AutomaticCount)
	assert.EqualValues(t, 1, *page.AutomaticCount)
}

// A search that did not look at every name held says there is more.
func TestAccessLog_NamesLeftUnreadAreSaidToBeMore(t *testing.T) {
	w := newAccessLogWorld(t)
	held := func(n int) bool {
		t.Helper()
		execSQL(t, w.p, `DELETE FROM org_changes`)
		execSQL(t, w.p, `INSERT INTO org_changes (org_grn, operation, kind, item, item_name, actor_kind)
			SELECT $1, 'deleteGroup', 'teams', $2 || n, 'Old team', 'person' FROM generate_series(1, $3::int) n`,
			w.org.String(), grn.New(w.org.Identifier, "group", "gone-").String(), n)
		w.decisions.forbidOn(w.ada, org.ActionGroupRead, grn.New(w.org.Identifier, "group", "kept"))
		status, page := w.get(t, w.ada, url.Values{"q": {"Old team"}})
		require.Equal(t, http.StatusOK, status)
		require.NotNil(t, page.QHasMore)
		return *page.QHasMore
	}
	execSQL(t, w.p, `INSERT INTO groups (grn, org_grn, name, roles, policies, created_at, updated_at)
		VALUES ($1, $2, 'Kept', '{}', '{}', now(), now())`, grn.New(w.org.Identifier, "group", "kept").String(), w.org.String())
	// The reader may not read every group, so no gone one is named to
	// them and none of these counts as found.
	assert.False(t, held(1000))
	assert.True(t, held(1001))
}

// A NUL character is refused as a search, not passed to the database.
func TestAccessLog_ASearchHoldingNulIsRefused(t *testing.T) {
	w := newAccessLogWorld(t)
	status, _ := w.get(t, w.ada, url.Values{"q": {"a\x00b"}})
	assert.Equal(t, http.StatusBadRequest, status)
}

// Reading the log records no refusal of the reader: only the question
// of whether they may read it is one a refusal of is theirs.
func TestAccessLog_ReadingItAsksOnlyAsAProbe(t *testing.T) {
	w := newAccessLogWorld(t)
	w.bobsBot(t, w.org, "reg-1")
	w.changed(t, time.Now().UTC().Add(-time.Minute), "members", w.bob.String())
	for _, action := range []string{org.ActionBotRegister, org.ActionOrgMemberList, org.ActionPolicyRead} {
		w.decisions.forbid(w.ada, action)
	}
	w.decisions.unprobed = nil

	for _, query := range []url.Values{{}, {"q": {"bob"}}} {
		status, _ := w.get(t, w.ada, query)
		require.Equal(t, http.StatusOK, status)
	}
	assert.Equal(t, []string{org.ActionAuditRead, org.ActionAuditRead}, w.decisions.unprobed)
}

// A thing whose type no GRN is declared for is found by the name its row
// holds on every page, as any other.
func TestAccessLog_AHeldNameOfABareItemIsSearched(t *testing.T) {
	w := newAccessLogWorld(t)
	for _, kind := range []string{"products", "connectors", "members", "mail", "skills"} {
		t.Run(kind, func(t *testing.T) {
			execSQL(t, w.p, `DELETE FROM org_changes`)
			execSQL(t, w.p, `INSERT INTO org_changes (org_grn, operation, kind, item, item_name, actor_kind)
				SELECT $1, 'updateThing', $2, 'left behind', 'Old name', 'person' FROM generate_series(1, 2)`,
				w.org.String(), kind)
			query := url.Values{"q": {"Old name"}, "pageSize": {"1"}}
			status, page := w.get(t, w.ada, query)
			require.Equal(t, http.StatusOK, status)
			if page.NextPageToken != nil {
				query.Set("pageToken", *page.NextPageToken)
				status, _ = w.get(t, w.ada, query)
				require.Equal(t, http.StatusOK, status)
			}
		})
	}
}

// The line of a service turned off names which one.
func TestAccessLog_AServiceTurnedOffIsNamed(t *testing.T) {
	w := newAccessLogWorld(t)
	execSQL(t, w.p, `INSERT INTO org_changes (org_grn, operation, kind, item, actor_kind, actor_grn)
		VALUES ($1, 'setOrgService', 'organization', 'cowork', 'person', $2)`, w.org.String(), w.ada.String())
	status, page := w.get(t, w.ada, url.Values{})
	require.Equal(t, http.StatusOK, status)
	require.Len(t, page.Lines, 1)
	require.NotNil(t, page.Lines[0].Item)
	require.NotNil(t, page.Lines[0].Item.Name)
	assert.Equal(t, "cowork", *page.Lines[0].Item.Name)
}
