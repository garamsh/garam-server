package integration_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	accesslogpg "github.com/garamsh/garam-server/platform/internal/accesslog/postgres"
	"github.com/garamsh/garam-server/platform/internal/api"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	botpkg "github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	botswitchpg "github.com/garamsh/garam-server/platform/internal/botswitch/postgres"
	"github.com/garamsh/garam-server/platform/internal/cli"
	"github.com/garamsh/garam-server/platform/internal/contact"
	contactpg "github.com/garamsh/garam-server/platform/internal/contact/postgres"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	operatorpg "github.com/garamsh/garam-server/platform/internal/operator/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgfence"
	orgfencepg "github.com/garamsh/garam-server/platform/internal/orgfence/postgres"
	feedpg "github.com/garamsh/garam-server/platform/internal/policyfeed/postgres"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam-server/platform/internal/product"
	productpg "github.com/garamsh/garam-server/platform/internal/product/postgres"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// undoRelay is a policy service of an organization with no rule of its
// own.
type undoRelay struct{ relayed }

func (*undoRelay) ListWithBodies(context.Context, grn.GRN, grn.GRN) ([]policyrelay.Policy, error) {
	return nil, nil
}

// undoWorld is an organization served over the server's own routes, its
// changes recorded as `serve api` records them.
type undoWorld struct {
	registrationWorld
	t                 *testing.T
	admin, clusterBot grn.GRN
	// member is a person, whom a team takes.
	member    grn.GRN
	decisions *currentDecisions
	tokens    map[grn.GRN]string
	url       string
	srv       *api.Server
	routes    http.Handler
	instance  grn.GRN
}

func newUndoWorld(t *testing.T) undoWorld {
	t.Helper()
	ctx := context.Background()
	w := undoWorld{registrationWorld: newRegistrationWorld(t, "undoing"), t: t, tokens: map[grn.GRN]string{},
		admin: grnOf("user", "undoing-admin")}
	require.NoError(t, w.users.Create(ctx, user.New(w.admin, "Ann")))
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(w.org, w.admin, org.RoleOwner)))
	w.member = grn.New(grn.RootOwner, user.ServiceType, "undoing-member")
	require.NoError(t, w.users.Create(ctx, user.New(w.member, "Mel")))
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(w.org, w.member, org.RoleMember)))
	instance := instancesOf(t, w.pool, installConnector(t, w.registrationWorld), 1)[0]
	w.instance = instance
	w.clusterBot = declareClusterBot(t, w.registrationWorld, instance, "decl-undoing")
	sessions := authnpg.NewSessionStore(w.pool)
	for _, who := range []grn.GRN{w.admin, w.sender} {
		token, err := authn.NewToken()
		require.NoError(t, err)
		require.NoError(t, sessions.Create(ctx, token, authn.NewSession(who, time.Hour)))
		w.tokens[who] = token
	}
	w.declare("apiKey")

	shipped, err := cli.PoolConfig(os.Getenv("GARAM_TEST_DATABASE_URL"))
	require.NoError(t, err)
	strict := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) {
		cfg.PrepareConn = shipped.PrepareConn
		cfg.ConnConfig.RuntimeParams["garam.require_actor"] = "on"
	})
	w.decisions = newCurrentDecisions(strict)
	documents := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	keys := documents.Scoped(seal.AccessPages)
	bots, apps := botpg.New(strict, keySpace(t, strict)), apppg.New(strict)
	writes := orgfencepg.New(strict, time.Minute)
	srv := api.NewServer(userpg.New(strict), orgsOn(strict), botpg.NewExecutionStore(strict), operatorpg.New(strict), nil,
		authnpg.NewSessionStore(strict), nil, nil, nil, nil, w.decisions,
		cli.NewAuthorityService(strict, w.decisions),
		api.Config{SessionTTL: time.Hour, TokenURL: testTokenURL}).
		WithPolicyRelay(orgfence.Counted(&undoRelay{}, writes)).
		WithMemberships(feedpg.NewStore(strict)).
		WithApps(apps, apps, bots, bots, bots).WithBotRuns(botrunpg.New(strict)).
		WithBotSwitches(botswitchpg.New(strict)).
		WithRegistrations(registrationpg.New(strict, keySpace(t, strict))).
		WithBotRecords(botrecordpg.New(strict), bots).
		WithContacts(contact.NewService(contactpg.New(strict, keySpace(t, strict))), nil).
		WithProducts(productpg.New(strict, keySpace(t, strict))).
		WithFence(orgfence.New(writes, time.Second)).
		WithAccessLog(api.AccessLog{Store: accesslogpg.New(strict), Records: &logRecords{},
			Key: func(ctx context.Context, g grn.GRN) (page *seal.Page, err error) {
				err = keys.WithPages(ctx, "seal access log page", func(_ pgx.Tx, pages seal.PageKeys) error {
					page, err = pages.Write(ctx, seal.Owner{GRN: g.String()}, g.String())
					return err
				})
				return page, err
			}})
	// In the order `serve api` runs them.
	routes := apigen.HandlerWithOptions(srv, apigen.StdHTTPServerOptions{
		ErrorHandlerFunc: api.BindingError,
		Middlewares: append([]apigen.MiddlewareFunc{srv.Managing},
			cli.APIMiddlewares(func(next http.Handler) http.Handler { return next })...),
	})
	srv.UndoThrough(routes)
	w.srv, w.routes = srv, routes
	server := httptest.NewServer(routes)
	t.Cleanup(server.Close)
	w.url = server.URL
	execSQL(t, w.pool, `DELETE FROM org_changes`)
	return w
}

// declare writes how the cluster's bot signs in.
func (w undoWorld) declare(auth string) {
	w.t.Helper()
	execSQL(w.t, w.pool, `UPDATE bot_declarations SET object = jsonb_build_object(
		'apiVersion', 'bot.garam.sh/v1alpha1', 'kind', 'Bot',
		'metadata', jsonb_build_object('name', id, 'namespace', namespace),
		'spec', jsonb_build_object('persona', jsonb_build_object('role', 'Reviewer'),
			'agent', jsonb_build_object('harness', 'claude-code', 'auth', $2::text))) WHERE id = $1`,
		w.clusterBot.Identifier, auth)
}

func (w undoWorld) send(who grn.GRN, method, path, body string) (int, []byte) {
	w.t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), method,
		w.url+"/v1/orgs/"+w.org.Identifier+path, strings.NewReader(body))
	require.NoError(w.t, err)
	req.Header.Set("Authorization", "Bearer "+w.tokens[who])
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	require.NoError(w.t, err)
	defer func() { _ = res.Body.Close() }()
	answered, err := io.ReadAll(res.Body)
	require.NoError(w.t, err)
	return res.StatusCode, answered
}

// do is a change the admin makes by hand.
func (w undoWorld) do(method, path, body string) []byte {
	w.t.Helper()
	status, answered := w.send(w.admin, method, path, body)
	require.Less(w.t, status, 300, "%s %s: %s", method, path, answered)
	return answered
}

// lines are the log's, newest first.
func (w undoWorld) lines() []apigen.AccessLogLine {
	w.t.Helper()
	status, answered := w.send(w.admin, http.MethodGet, "/access-log", "")
	require.Equal(w.t, http.StatusOK, status, "%s", answered)
	var page apigen.AccessLogPage
	require.NoError(w.t, json.Unmarshal(answered, &page))
	return page.Lines
}

// line is the newest line of event.
func (w undoWorld) line(event string) apigen.AccessLogLine {
	w.t.Helper()
	for _, l := range w.lines() {
		if l.Event == event {
			return l
		}
	}
	require.Fail(w.t, "no line of "+event)
	return apigen.AccessLogLine{}
}

func (w undoWorld) undo(who grn.GRN, line string) (int, string) {
	w.t.Helper()
	status, answered := w.send(who, http.MethodPost, "/access-log/"+line+"/undo", "")
	return status, string(answered)
}

// undone undoes the newest line of event, and reads the two lines the
// log then has of it.
func (w undoWorld) undone(event string) (first, undoing apigen.AccessLogLine) {
	w.t.Helper()
	line := w.line(event)
	require.True(w.t, line.Undoable, "%s is offered", event)
	status, body := w.undo(w.admin, line.Id)
	require.Equal(w.t, http.StatusNoContent, status, body)
	lines := w.lines()
	undoing = lines[0]
	for _, l := range lines {
		if l.Id == line.Id {
			first = l
		}
	}
	require.NotNil(w.t, first.UndoneBy, "the first says it was undone")
	require.NotNil(w.t, undoing.Undoes, "the undoing says what it undid")
	assert.Equal(w.t, undoing.Id, first.UndoneBy.Id)
	assert.Equal(w.t, first.Id, undoing.Undoes.Id)
	assert.False(w.t, first.Undoable)
	assert.False(w.t, undoing.Undoable, "an undoing is not undone")
	status, body = w.undo(w.admin, undoing.Id)
	assert.Equal(w.t, http.StatusConflict, status, body)
	status, body = w.undo(w.admin, first.Id)
	assert.Equal(w.t, http.StatusConflict, status, body)
	assert.Contains(w.t, body, "undo_none")
	assert.Contains(w.t, body, "changedBy")
	return first, undoing
}

func (w undoWorld) count(query string, args ...any) (n int) {
	w.t.Helper()
	require.NoError(w.t, w.pool.QueryRow(context.Background(), query, args...).Scan(&n))
	return n
}

func (w undoWorld) team(name string) (path string, g string) {
	w.t.Helper()
	var group struct {
		Grn string `json:"grn"`
	}
	require.NoError(w.t, json.Unmarshal(w.do("POST", "/groups", `{"name": "`+name+`"}`), &group))
	return "/groups/" + group.Grn[strings.LastIndex(group.Grn, "/")+1:], group.Grn
}

// Who was put into a team or taken out of it is undone, each of the two
// lines of an undoing names the other, and neither is undone again.
func TestAccessLogUndo_AMembershipOfATeamIsPutBack(t *testing.T) {
	w := newUndoWorld(t)
	team, g := w.team("ops")
	inTeam := func() int {
		return w.count(`SELECT count(*) FROM group_members WHERE group_grn = $1 AND member_grn = $2`, g, w.member.String())
	}
	w.do("POST", team+"/members", `{"memberGrn": "`+w.member.String()+`"}`)
	w.undone("addGroupMember")
	assert.Zero(t, inTeam())

	w.do("POST", team+"/members", `{"memberGrn": "`+w.member.String()+`"}`)
	w.do("DELETE", team+"/members/"+url.PathEscape(w.member.String()), "")
	w.undone("removeGroupMember")
	assert.Equal(t, 1, inTeam())
}

func TestAccessLogUndo_ARoleASuspensionANameAndAnInvitationArePutBack(t *testing.T) {
	w := newUndoWorld(t)
	member := "/members/" + url.PathEscape(w.member.String())
	role := func() (r string) {
		require.NoError(t, w.pool.QueryRow(context.Background(),
			`SELECT role FROM org_members WHERE org_grn = $1 AND user_grn = $2`, w.org.String(), w.member.String()).Scan(&r))
		return r
	}
	w.do("PATCH", member, `{"role": "admin"}`)
	w.undone("updateOrgMember")
	assert.Equal(t, "member", role())

	suspended := func() int {
		return w.count(`SELECT count(*) FROM org_members WHERE user_grn = $1 AND suspended_at IS NOT NULL`, w.member.String())
	}
	w.do("PUT", member+"/suspension", "")
	w.undone("suspendOrgMember")
	assert.Zero(t, suspended())
	w.do("PUT", member+"/suspension", "")
	w.do("DELETE", member+"/suspension", "")
	w.undone("resumeOrgMember")
	assert.Equal(t, 1, suspended())

	team, g := w.team("ops")
	w.do("PATCH", team, `{"name": "platform"}`)
	w.undone("updateGroup")
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM groups WHERE grn = $1 AND name = 'ops'`, g))

	w.do("POST", "/invitations", `{"role": "member"}`)
	w.undone("createInvitation")
	assert.Zero(t, w.count(`SELECT count(*) FROM invitations WHERE org_grn = $1`, w.org.String()))
}

// A line is refused where the thing changed since, and says who changed
// it; and one whose update holds not all it changed is not undone.
func TestAccessLogUndo_WhatChangedSinceStays(t *testing.T) {
	w := newUndoWorld(t)
	team, g := w.team("ops")
	w.do("PATCH", team, `{"name": "platform"}`)
	first := w.line("updateGroup")
	w.do("PATCH", team, `{"name": "infra"}`)
	status, body := w.undo(w.admin, first.Id)
	require.Equal(t, http.StatusConflict, status, body)
	assert.Contains(t, body, "undo_changed")
	assert.Contains(t, body, "changedBy")
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM groups WHERE grn = $1 AND name = 'infra'`, g))
	for _, l := range w.lines() {
		if l.Id == first.Id {
			assert.False(t, l.Undoable)
		}
	}

	// A change no line tells of is found by the press itself.
	line := w.line("updateGroup")
	execSQL(t, w.pool, `UPDATE groups SET name = 'quietly' WHERE grn = $1`, g)
	status, body = w.undo(w.admin, line.Id)
	assert.Equal(t, http.StatusConflict, status, body)
	assert.Contains(t, body, "undo_changed")
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM groups WHERE grn = $1 AND name = 'quietly'`, g))
	assert.Zero(t, w.count(`SELECT count(*) FROM org_changes WHERE undone_by IS NOT NULL`))

	w.do("PATCH", team, `{"name": "ops", "about": "on call"}`)
	both := w.line("updateGroup")
	assert.False(t, both.Undoable)
	status, body = w.undo(w.admin, both.Id)
	assert.Equal(t, http.StatusConflict, status, body)
	assert.Contains(t, body, "undo_none")

	status, body = w.undo(w.admin, "c999999")
	assert.Equal(t, http.StatusNotFound, status, body)
}

// The reverse asks what it asks by hand: who may not make it is neither
// offered it nor let through.
func TestAccessLogUndo_WhoMayNotMakeTheReverseDoesNot(t *testing.T) {
	w := newUndoWorld(t)
	team, g := w.team("ops")
	w.do("POST", team+"/members", `{"memberGrn": "`+w.member.String()+`"}`)
	line := w.line("addGroupMember")

	status, body := w.undo(w.sender, line.Id)
	assert.Equal(t, http.StatusForbidden, status, body)

	w.decisions.forbid(w.admin, org.ActionGroupMemberRemove)
	assert.False(t, w.line("addGroupMember").Undoable)
	status, body = w.undo(w.admin, line.Id)
	assert.Equal(t, http.StatusForbidden, status, body)
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM group_members WHERE group_grn = $1`, g))
}

// Turning a bot's switch back on passes the refusal of a bot on a
// subscription, as turning it by hand does.
func TestAccessLogUndo_ASwitchTurnsNoSubscriptionOn(t *testing.T) {
	w := newUndoWorld(t)
	work := "/bots/" + w.clusterBot.Identifier + "/work"
	rowOn := func() int { return w.count(`SELECT count(*) FROM bot_work_settings WHERE switched_on`) }

	w.do("PATCH", work, `{"startsItself": false}`)
	w.undone("updateBotWork")
	assert.Equal(t, 1, rowOn())

	w.do("PATCH", work, `{"startsItself": false}`)
	off := w.line("updateBotWork")
	require.True(t, off.Undoable)
	w.declare("subscription")
	assert.False(t, w.line("updateBotWork").Undoable)
	status, body := w.undo(w.admin, off.Id)
	assert.Equal(t, http.StatusForbidden, status, body)
	assert.Contains(t, body, "bot.subscription")
	assert.Zero(t, rowOn())
}

func TestAccessLogUndo_TwoPressesAtOnceUndoOnce(t *testing.T) {
	w := newUndoWorld(t)
	team, _ := w.team("ops")
	w.do("POST", team+"/members", `{"memberGrn": "`+w.member.String()+`"}`)
	line := w.line("addGroupMember")
	var wg sync.WaitGroup
	statuses := make([]int, 4)
	for i := range statuses {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses[i], _ = w.undo(w.admin, line.Id)
		}()
	}
	wg.Wait()
	done := 0
	for _, status := range statuses {
		if status == http.StatusNoContent {
			done++
		}
	}
	assert.Equal(t, 1, done, "%v", statuses)
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM org_changes WHERE operation = 'removeGroupMember'`))
}

// A project, what a team was given and the organization's own settings
// are put back as a team's are.
func TestAccessLogUndo_AProjectAGrantAndSettingsArePutBack(t *testing.T) {
	w := newUndoWorld(t)
	var project struct {
		Grn string `json:"grn"`
	}
	require.NoError(t, json.Unmarshal(w.do("POST", "/projects", `{"name": "apollo"}`), &project))
	path := "/projects/" + project.Grn[strings.LastIndex(project.Grn, "/")+1:]

	w.do("PATCH", path, `{"name": "gemini"}`)
	w.undone("updateProject")
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM projects WHERE grn = $1 AND name = 'apollo'`, project.Grn))

	members := `SELECT count(*) FROM project_members WHERE project_grn = $1 AND member_grn = $2`
	w.do("POST", path+"/members", `{"memberGrn": "`+w.member.String()+`"}`)
	w.undone("addProjectMember")
	assert.Zero(t, w.count(members, project.Grn, w.member.String()))
	w.do("POST", path+"/members", `{"memberGrn": "`+w.member.String()+`"}`)
	w.do("DELETE", path+"/members/"+url.PathEscape(w.member.String()), "")
	w.undone("removeProjectMember")
	assert.Equal(t, 1, w.count(members, project.Grn, w.member.String()))

	team, g := w.team("ops")
	grants := `SELECT count(*) FROM group_grants WHERE group_grn = $1 AND resource_grn = $2`
	w.do("PUT", team+"/grants", `{"resourceGrn": "`+project.Grn+`", "role": "member"}`)
	w.undone("putGroupGrant")
	assert.Zero(t, w.count(grants, g, project.Grn))

	var before string
	require.NoError(t, w.pool.QueryRow(context.Background(),
		`SELECT name FROM orgs WHERE grn = $1`, w.org.String()).Scan(&before))
	w.do("PATCH", "", `{"name": "Renamed"}`)
	w.undone("updateOrg")
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM orgs WHERE grn = $1 AND name = $2`, w.org.String(), before))

	w.do("PUT", "/bot-work", `{"stopped": true}`)
	w.undone("updateOrgBotWork")
	assert.Zero(t, w.count(`SELECT count(*) FROM orgs WHERE grn = $1 AND bot_work_stopped`, w.org.String()))
}

// before has the next press find meanwhile done between what it read
// and what it asks.
func (w undoWorld) before(meanwhile func()) {
	w.srv.UndoThrough(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		meanwhile()
		w.routes.ServeHTTP(out, r)
	}))
}

func member(g grn.GRN) string { return "/members/" + url.PathEscape(g.String()) }

func (w undoWorld) lineByID(id string) apigen.AccessLogLine {
	w.t.Helper()
	for _, l := range w.lines() {
		if l.Id == id {
			return l
		}
	}
	require.Fail(w.t, "no line "+id)
	return apigen.AccessLogLine{}
}

func TestAccessLogUndo_AnAcceptedInvitationIsNotOffered(t *testing.T) {
	w := newUndoWorld(t)
	w.do("POST", "/invitations", `{"role": "member"}`)
	line := w.line("createInvitation")
	require.True(t, line.Undoable)
	execSQL(t, w.pool, `UPDATE invitations SET accepted_at = now(), accepted_by = $1 WHERE org_grn = $2`,
		w.member.String(), w.org.String())
	assert.False(t, w.line("createInvitation").Undoable)
	status, body := w.undo(w.admin, line.Id)
	assert.NotEqual(t, http.StatusNoContent, status, body)
}

// A line of a member above the member role is offered to who could
// press it.
func TestAccessLogUndo_AnOwnersAndAnAdministratorsRole(t *testing.T) {
	w := newUndoWorld(t)
	w.do("PATCH", member(w.member), `{"role": "owner"}`)
	line := w.line("updateOrgMember")
	require.True(t, line.Undoable)
	w.decisions.forbid(w.admin, org.ActionOwnerManage)
	assert.False(t, w.line("updateOrgMember").Undoable)
	status, body := w.undo(w.admin, line.Id)
	assert.Equal(t, http.StatusForbidden, status, body)

	// Of an administrator, by who holds no administrator's role.
	w = newUndoWorld(t)
	w.do("PATCH", member(w.member), `{"role": "admin"}`)
	line = w.line("updateOrgMember")
	require.True(t, line.Undoable)
	w.decisions.forbid(w.admin, org.ActionOrgUpdate)
	assert.False(t, w.line("updateOrgMember").Undoable)
	status, body = w.undo(w.admin, line.Id)
	assert.Equal(t, http.StatusForbidden, status, body)
}

// A reverse that would leave no owner is refused as it is by hand.
func TestAccessLogUndo_TheLastOwnerStays(t *testing.T) {
	w := newUndoWorld(t)
	w.do("PATCH", member(w.member), `{"role": "owner"}`)
	line := w.line("updateOrgMember")
	execSQL(t, w.pool, `UPDATE org_members SET role = 'admin' WHERE org_grn = $1 AND user_grn <> $2 AND role = 'owner'`,
		w.org.String(), w.member.String())
	status, body := w.undo(w.admin, line.Id)
	assert.NotEqual(t, http.StatusNoContent, status, body)
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM org_members WHERE org_grn = $1 AND user_grn = $2 AND role = 'owner'`,
		w.org.String(), w.member.String()))
}

// Who left and came back is changed by none of the lines before.
func TestAccessLogUndo_WhoCameBackIsNotChangedByAnOldLine(t *testing.T) {
	w := newUndoWorld(t)
	ctx := context.Background()
	team, g := w.team("ops")
	w.do("POST", team+"/members", `{"memberGrn": "`+w.member.String()+`"}`)
	w.do("DELETE", team+"/members/"+url.PathEscape(w.member.String()), "")
	taken := w.line("removeGroupMember")
	w.do("PUT", member(w.member)+"/suspension", "")
	w.do("DELETE", member(w.member)+"/suspension", "")
	resumed := w.line("resumeOrgMember")
	require.NoError(t, w.orgs.RemoveMember(ctx, w.org, w.member, ""))
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(w.org, w.member, org.RoleMember)))

	for _, line := range []apigen.AccessLogLine{resumed, taken} {
		assert.False(t, w.lineByID(line.Id).Undoable)
		status, body := w.undo(w.admin, line.Id)
		assert.Equal(t, http.StatusConflict, status, body)
		assert.Contains(t, body, "undo_changed")
	}
	assert.Zero(t, w.count(`SELECT count(*) FROM org_members WHERE user_grn = $1 AND suspended_at IS NOT NULL`, w.member.String()))
	assert.Zero(t, w.count(`SELECT count(*) FROM group_members WHERE group_grn = $1`, g))
}

// A deletion of an account suspends and takes it back, which changes no
// role.
func TestAccessLogUndo_ADeletionTakenBackLeavesTheRoleUndoable(t *testing.T) {
	w := newUndoWorld(t)
	w.do("PATCH", member(w.member), `{"role": "admin"}`)
	execSQL(t, w.pool, `UPDATE org_members SET suspended_at = now(), suspended_by_deletion = true WHERE user_grn = $1`, w.member.String())
	execSQL(t, w.pool, `UPDATE org_members SET suspended_at = NULL, suspended_by_deletion = false WHERE user_grn = $1`, w.member.String())
	assert.True(t, w.line("updateOrgMember").Undoable)
	w.undone("updateOrgMember")
}

func TestAccessLogUndo_WhatIsStoredAndNotAppliedSaysSo(t *testing.T) {
	w := newUndoWorld(t)
	team, g := w.team("ops")
	w.do("POST", team+"/members", `{"memberGrn": "`+w.member.String()+`"}`)
	line := w.line("addGroupMember")
	w.srv.UndoThrough(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		w.routes.ServeHTTP(httptest.NewRecorder(), r)
		out.WriteHeader(http.StatusServiceUnavailable)
	}))
	status, body := w.undo(w.admin, line.Id)
	assert.Equal(t, http.StatusServiceUnavailable, status, body)
	assert.Zero(t, w.count(`SELECT count(*) FROM group_members WHERE group_grn = $1`, g))
}

// What lands between the press and its write is not written over.
func TestAccessLogUndo_ARoleChangedUnderThePressStays(t *testing.T) {
	w := newUndoWorld(t)
	w.do("PATCH", member(w.member), `{"role": "admin"}`)
	line := w.line("updateOrgMember")
	w.before(func() {
		execSQL(t, w.pool, `UPDATE org_members SET role = 'owner' WHERE user_grn = $1`, w.member.String())
	})
	status, body := w.undo(w.admin, line.Id)
	assert.Equal(t, http.StatusConflict, status, body)
	assert.Contains(t, body, "undo_changed")
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM org_members WHERE user_grn = $1 AND role = 'owner'`, w.member.String()))
}

func TestAccessLogUndo_AnotherOrganizationsLineIsNotThere(t *testing.T) {
	w := newUndoWorld(t)
	other := grnOf("org", "undoing-other")
	execSQL(t, w.pool, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'Other', now(), now())`, other.String())
	var id string
	require.NoError(t, w.pool.QueryRow(context.Background(), `INSERT INTO org_changes
		(org_grn, operation, kind, item, member_grn, actor_kind)
		VALUES ($1, 'addGroupMember', 'teams', $1 || '/x', $2, 'person')
		RETURNING 'c' || id`, other.String(), w.member.String()).Scan(&id))
	status, body := w.undo(w.admin, id)
	assert.Equal(t, http.StatusNotFound, status, body)
}

// A command line's session and a bot's token press nothing.
func TestAccessLogUndo_OnlyAPersonsOwnSessionPresses(t *testing.T) {
	w := newUndoWorld(t)
	ctx := context.Background()
	team, g := w.team("ops")
	w.do("POST", team+"/members", `{"memberGrn": "`+w.member.String()+`"}`)
	line := w.line("addGroupMember")

	token, err := authn.NewToken()
	require.NoError(t, err)
	require.NoError(t, authnpg.NewSessionStore(w.pool).Create(ctx, token, authn.NewSession(w.admin, time.Hour)))
	execSQL(t, w.pool, `UPDATE sessions SET kind = 'cli' WHERE token_hash = $1`, authn.HashToken(token))
	w.tokens[w.admin] = token
	status, body := w.undo(w.admin, line.Id)
	assert.Equal(t, http.StatusForbidden, status, body)

	bots := botpg.New(w.pool, keySpace(t, w.pool))
	record := connectedOn(t, w.pool, []grn.GRN{w.instance})[0]
	require.NoError(t, record.mint(ctx, bots, "decl-undoing", "garam_bt_undoing"))
	w.tokens[w.clusterBot] = "garam_bt_undoing"
	status, body = w.undo(w.clusterBot, line.Id)
	assert.Equal(t, http.StatusUnauthorized, status, body)
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM group_members WHERE group_grn = $1`, g))
}

func TestAccessLogUndo_ABotsSwitchAndNameArePutBack(t *testing.T) {
	w := newUndoWorld(t)
	bot := "/bots/" + w.clusterBot.Identifier
	off := func() int {
		return w.count(`SELECT count(*) FROM bot_switch_offs WHERE bot_grn = $1`, w.clusterBot.String())
	}
	w.do("PUT", bot+"/switch-off", "")
	w.undone("switchOffBot")
	assert.Zero(t, off())
	w.do("PUT", bot+"/switch-off", "")
	w.do("DELETE", bot+"/switch-off", "")
	w.undone("switchOnBot")
	assert.Equal(t, 1, off())
	w.do("DELETE", bot+"/switch-off", "")

	// A name is a bot record's, which no declared bot's identifier takes.
	recorded := botpkg.BotGRN(w.clusterBot.Organization, "mira")
	execSQL(t, w.pool, `INSERT INTO bots (grn, org_grn, provisioning_state, runtime_state, created_at, updated_at)
		VALUES ($1, $2, 'pending', 'unknown', now(), now())`, recorded.String(), w.org.String())
	execSQL(t, w.pool, `INSERT INTO bot_executions (bot_grn, updated_at) VALUES ($1, now())`, recorded.String())
	bot = "/bots/mira"

	w.do("PATCH", bot, `{"name": "Ada"}`)
	// The first name is not taken off again.
	assert.False(t, w.line("renameBot").Undoable)
	w.do("PATCH", bot, `{"name": "Grace"}`)
	w.undone("renameBot")
	assert.Contains(t, string(w.do("GET", bot, "")), `"Ada"`)
}

func TestAccessLogUndo_AContactSettingsARoleAndAProductArePutBack(t *testing.T) {
	w := newUndoWorld(t)
	ctx := context.Background()
	team, g := w.team("ops")
	second := grn.New(grn.RootOwner, user.ServiceType, "undoing-second")
	require.NoError(t, w.users.Create(ctx, user.New(second, "Sam")))
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(w.org, second, org.RoleMember)))
	for _, m := range []grn.GRN{second, w.member} {
		w.do("POST", team+"/members", `{"memberGrn": "`+m.String()+`"}`)
	}
	w.do("PATCH", team, `{"contact": "`+second.String()+`"}`)
	w.do("PATCH", team, `{"contact": "`+w.member.String()+`"}`)
	w.undone("updateGroup")
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM groups WHERE grn = $1 AND contact_grn = $2`, g, second.String()))

	settings := func() (role string, errands bool) {
		require.NoError(t, w.pool.QueryRow(ctx, `SELECT cowork_default_role, errands FROM orgs WHERE grn = $1`,
			w.org.String()).Scan(&role, &errands))
		return role, errands
	}
	role, errands := settings()
	other := "viewer"
	if role == other {
		other = "editor"
	}
	w.do("PATCH", "", `{"documentsDefaultRole": "`+other+`", "errands": `+strconv.FormatBool(!errands)+`}`)
	w.undone("updateOrg")
	roleAfter, errandsAfter := settings()
	assert.Equal(t, role, roleAfter)
	assert.Equal(t, errands, errandsAfter)

	var project struct {
		Grn string `json:"grn"`
	}
	require.NoError(t, json.Unmarshal(w.do("POST", "/projects", `{"name": "apollo"}`), &project))
	grant := func(role string) {
		w.do("PUT", team+"/grants", `{"resourceGrn": "`+project.Grn+`", "role": "`+role+`"}`)
	}
	grant("member")
	grant("admin")
	w.undone("putGroupGrant")
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM group_grants WHERE group_grn = $1 AND role = 'member'`, g))

	products := productpg.New(w.pool, keySpace(t, w.pool))
	p, err := products.Create(ctx, w.org, product.Draft{Name: "mugs", Manager: w.admin.String()})
	require.NoError(t, err)
	_, err = products.Promote(ctx, w.org, p.ID, product.Promotion{Title: "Mugs", Summary: "Made to order"})
	require.NoError(t, err)
	_, err = products.AddProcess(ctx, w.org, p.ID, product.ProcessDraft{Name: "make", Owner: w.admin.String()})
	require.NoError(t, err)
	w.do("PUT", "/products/"+p.ID+"/publication", `{"published": true}`)
	w.undone("publishProduct")
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM products WHERE id::text = $1 AND NOT published`, p.ID))
}
