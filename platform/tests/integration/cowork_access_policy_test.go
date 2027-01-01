//go:build policyservice

package integration_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/blob/memory"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/cli"
	"github.com/garamsh/garam-server/platform/internal/contact"
	contactpg "github.com/garamsh/garam-server/platform/internal/contact/postgres"
	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	"github.com/garamsh/garam-server/platform/internal/identity"
	operatorpg "github.com/garamsh/garam-server/platform/internal/operator/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	orgeventpg "github.com/garamsh/garam-server/platform/internal/orgevent/postgres"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	feedpg "github.com/garamsh/garam-server/platform/internal/policyfeed/postgres"
	relaygrpc "github.com/garamsh/garam-server/platform/internal/policyrelay/grpc"
	"github.com/garamsh/garam-server/platform/internal/registration"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/seal"
	seatpg "github.com/garamsh/garam-server/platform/internal/seat/postgres"
	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"
	"github.com/garamsh/garam-server/platform/internal/teammail"
	teammailpg "github.com/garamsh/garam-server/platform/internal/teammail/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// The cases here hold ADR-0373 against the stack's real policy service:
// a Cowork page is an Iam::Document the platform feeds, its shares, its
// listing, a bot's home and the organization's default role are
// policies the platform writes, and every page route asks the service
// about the page. Each case is one rule, asked through the routes.

// accessWorld is acme with two owners, ada and oli, three members, bob,
// cy and dee, dee in the team eng, and a bot ada registered, served by
// the browser API over the real service and the feed that delivers to
// it.
type accessWorld struct {
	*coworkHTTP
	pool *pgxpool.Pool
	rp   *realPolicy
	eng  grn.GRN
	bot  registration.Bot
	// tasks is the server's store of tasks.
	tasks *taskpg.Store
	// issuer signs the delegated tokens of ada's desktop, which asks as
	// the bot ada registered.
	issuer *identity.Issuer
	// srv answers the calls, and does what a server does on its own only
	// where a test starts it.
	srv *api.Server
	// stopDelivery stops the loop that delivers to the policy service,
	// for a test of what holds before a change is delivered. From then
	// on rp.deliver alone delivers.
	stopDelivery func()
}

func newAccessWorld(t *testing.T) *accessWorld {
	t.Helper()
	ctx := context.Background()
	p := pool(t)
	truncate(t, p)
	rp := startRealPolicy(t, p)
	orgs, users, sessions := orgpg.New(p).WithKeys(keySpace(t, p)), userpg.New(p), authnpg.NewSessionStore(p)
	acme := orgRootGRN("acme")
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(acme, "acme")))
	asBeforeTheMove(t, p)
	w := &accessWorld{coworkHTTP: &coworkHTTP{t: t, tokens: map[string]string{}}, pool: p, rp: rp}
	for name, role := range map[string]org.Role{
		"ada": org.RoleOwner, "oli": org.RoleOwner,
		"bob": org.RoleMember, "cy": org.RoleMember, "dee": org.RoleMember,
	} {
		who := grn.New(grn.RootOwner, user.ServiceType, name)
		require.NoError(t, users.Create(ctx, user.New(who, name)))
		require.NoError(t, orgs.AddMember(ctx, org.NewMembership(acme, who, role)))
		token, err := authn.NewToken()
		require.NoError(t, err)
		require.NoError(t, sessions.Create(ctx, token, authn.NewSession(who, time.Hour)))
		w.tokens[name] = token
	}
	w.eng = grn.New("acme", "group", "eng")
	require.NoError(t, orgs.CreateGroup(ctx, org.NewGroup(w.eng, "eng", acme)))
	require.NoError(t, orgs.AddGroupMember(ctx, w.eng, w.user("dee")))

	regs := registrationpg.New(p, keySpace(t, p))
	requested, err := regs.Request(ctx, acme, w.user("ada"), offer)
	require.NoError(t, err)
	w.bot, err = regs.Approve(ctx, requested.GRN, requested.SoulVersion)
	require.NoError(t, err)
	rp.deliver(t)

	svc := policyfeed.NewService(rp.store, rp.sender, slog.New(slog.DiscardHandler),
		policyfeed.Config{Poll: 50 * time.Millisecond, MaxBackoff: 100 * time.Millisecond})
	loop, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); _ = svc.Run(loop) }()
	w.stopDelivery = func() { stop(); <-done }
	t.Cleanup(w.stopDelivery)
	gate := policyfeed.NewGate(rp.store, svc, 10*time.Second)

	documents := documentpg.New(p, yjsEngine(t), spaceKeys(t)).WithFiles(filesIn(memory.New()))
	w.store, w.acme = documents, acme
	tasks := taskpg.New(documents.Scoped(seal.Tasks))
	documents.NameTaskErrands(tasks)
	documents.WithNotices(tasks).WithTaskMoves(tasks)
	w.tasks = tasks
	issuer, err := identity.NewIssuer(delegatedIdentifier, delegatedKey(t), deskOrStored{deskSessions{owner: w.user("ada")}, sessions}, nil,
		identity.WithDPoP(dpop.NewVerifier(dpoptest.NewStore(nil), nil)),
		identity.WithBotOwners(regs, orgs, botrecordpg.New(p)), identity.WithErrands(documents), identity.WithTaskErrands(tasks), identity.WithDevices(apppg.New(p)),
		identity.WithPlacedBots(botpg.New(p, keySpace(t, p))), identity.WithRuns(botrunpg.New(p)))
	require.NoError(t, err)
	w.issuer = issuer

	w.srv = api.NewServer(users, orgs, botpg.NewExecutionStore(p), operatorpg.New(p), nil,
		sessions, nil, nil, nil, nil, rp.asked,
		cli.NewAuthorityService(p, rp.asked),
		api.Config{SessionTTL: time.Hour, TokenURL: "https://machine.garam.test/oauth/token"}).
		WithFeed(gate).
		WithRegistrations(regs).WithBotRuns(botrunpg.New(p)).
		WithBotRecords(botrecordpg.New(p), botpg.New(p, keySpace(t, p))).
		WithIdentity(issuer).
		WithPolicyRelay(relaygrpc.New(rp.client)).
		WithMemberships(feedpg.NewStore(p)).
		WithOrgEvents(orgeventpg.New(p, keySpace(t, p))).
		WithCowork(documents).
		WithTasks(tasks).
		WithSkills(documents).
		WithContacts(contact.NewService(contactpg.New(p, keySpace(t, p))), nil).
		WithTeamMail(teammail.NewService(teammailpg.New(p, keySpace(t, p)))).
		WithSeats(seatpg.New(p, keySpace(t, p)))
	w.server = httptest.NewServer(apigen.HandlerWithOptions(w.srv, apigen.StdHTTPServerOptions{
		ErrorHandlerFunc: api.BindingError,
		Middlewares:      []apigen.MiddlewareFunc{api.WithOutsideWords, api.Deprecations},
	}))
	t.Cleanup(w.server.Close)
	return w
}

func (w *accessWorld) user(name string) grn.GRN {
	return grn.New(grn.RootOwner, user.ServiceType, name)
}

const (
	pages = "/v1/orgs/acme/cowork/pages"
	nodes = "/v1/orgs/acme/cowork/nodes"
)

// as sends one call and answers its status and what it said.
func (w *accessWorld) as(who, method, path string, body any) (int, map[string]any) {
	w.t.Helper()
	status, _, out := w.do(who, method, path, body)
	return status, out
}

// defaultRole sets the role acme's members hold on its pages as ada.
func (w *accessWorld) defaultRole(role string) {
	w.t.Helper()
	status, out := w.as("ada", http.MethodPatch, "/v1/orgs/acme", map[string]any{"coworkDefaultRole": role})
	require.Equal(w.t, http.StatusOK, status, out)
}

// share sets who a page is shared with as ada.
func (w *accessWorld) share(id string, body map[string]any) (int, map[string]any) {
	w.t.Helper()
	return w.as("ada", http.MethodPut, nodes+"/"+id+"/sharing", body)
}

func (w *accessWorld) shareWith(id string, recipient grn.GRN, role string) {
	w.t.Helper()
	status, out := w.share(id, map[string]any{"shares": []map[string]any{{"recipient": recipient.String(), "role": role}}})
	require.Equal(w.t, http.StatusOK, status, out)
}

// child makes a page under parent as ada.
func (w *accessWorld) child(title, parent string) map[string]any {
	w.t.Helper()
	status, out := w.as("ada", http.MethodPost, pages, map[string]any{"title": title, "parent": parent})
	require.Equal(w.t, http.StatusCreated, status, out)
	return out
}

// edit changes the title of a page as who and answers the status.
func (w *accessWorld) edit(who string, page map[string]any) int {
	w.t.Helper()
	status, _ := w.as(who, http.MethodPatch, pages+"/"+page["id"].(string),
		map[string]any{"version": versionOf(page), "title": "changed by " + who})
	return status
}

func (w *accessWorld) comment(who, id string) int {
	w.t.Helper()
	status, _ := w.as(who, http.MethodPost, nodes+"/"+id+"/comments", map[string]any{"body": "noted"})
	return status
}

// refused is a status of a page the caller may not reach: the service
// said no, or the page does not exist for the caller.
func refused(t *testing.T, status int, msg string) {
	t.Helper()
	assert.Contains(t, []int{http.StatusForbidden, http.StatusNotFound}, status, msg)
}

// mentions says whether what a route answered names the page.
func mentions(out map[string]any, id string) bool {
	raw, _ := json.Marshal(out)
	return strings.Contains(string(raw), id)
}

// TestDocumentAccess_AMemberHoldsTheDefaultRoleAndNothingMoreOnAPage
// holds the role of ADR-0356 decision 9: an organization's members read
// its pages, the default role gives them more, and a member who is
// given none more neither comments, edits, shares nor publishes.
func TestDocumentAccess_AMemberHoldsTheDefaultRoleAndNothingMoreOnAPage(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	page := w.page("Plans", "page")
	id := page["id"].(string)

	status, _ := w.as("bob", http.MethodGet, pages+"/"+id, nil)
	assert.Equal(t, http.StatusOK, status, "a member reads")
	assert.Equal(t, http.StatusForbidden, w.comment("bob", id), "not comments")
	refused(t, w.edit("bob", page), "not edits")
	status, _ = w.share(id, nil)
	assert.Equal(t, http.StatusOK, status, "the control: an owner shares")
	status, _ = w.as("bob", http.MethodPut, nodes+"/"+id+"/sharing", map[string]any{"shares": []any{}})
	refused(t, status, "not shares")
	status, _ = w.as("bob", http.MethodPut, nodes+"/"+id+"/publication", nil)
	refused(t, status, "not publishes")
	status, _ = w.as("bob", http.MethodPost, pages, map[string]any{"title": "Mine", "parent": id})
	refused(t, status, "not makes a page under it")
	status, _ = w.as("bob", http.MethodDelete, pages+"/"+id, nil)
	refused(t, status, "not trashes it")

	w.defaultRole("comment")
	assert.Equal(t, http.StatusCreated, w.comment("bob", id), "the default role comment")
	refused(t, w.edit("bob", page), "still not edits")

	w.defaultRole("edit")
	assert.Equal(t, http.StatusOK, w.edit("bob", page), "the default role edit")
	status, _ = w.as("bob", http.MethodPut, nodes+"/"+id+"/sharing", map[string]any{"shares": []any{}})
	refused(t, status, "edit does not share")

	w.defaultRole("view")
	refused(t, w.edit("cy", page), "the default role taken back")
}

// TestDocumentAccess_AShareIsOnePermitThatReachesThePageAndWhatIsUnderIt
// shares a page with a member and shows what the role carries, that it
// reaches a page made under it later and one moved under it, and that
// taking the share away takes the access.
func TestDocumentAccess_AShareIsOnePermitThatReachesThePageAndWhatIsUnderIt(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	top := w.page("Plans", "page")
	topID := top["id"].(string)
	beside := w.page("Beside", "page")
	w.shareWith(topID, w.user("bob"), "edit")

	assert.Equal(t, http.StatusOK, w.edit("bob", top), "the share edits the page")
	under := w.child("Under", topID)
	assert.Equal(t, http.StatusOK, w.edit("bob", under), "and one made under it")
	refused(t, w.edit("bob", beside), "not a page beside it")
	refused(t, w.edit("cy", top), "not another member")

	moved := w.page("Moved in", "page")
	status, out := w.as("ada", http.MethodPost, pages+"/"+moved["id"].(string)+"/move", map[string]any{"parent": topID})
	require.Equal(t, http.StatusOK, status, out)
	status, moved = w.as("ada", http.MethodGet, pages+"/"+moved["id"].(string), nil)
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, http.StatusOK, w.edit("bob", moved), "a page moved under it takes what it gives")
	status, out = w.as("ada", http.MethodPost, pages+"/"+moved["id"].(string)+"/move", map[string]any{})
	require.Equal(t, http.StatusOK, status, out)
	status, moved = w.as("ada", http.MethodGet, pages+"/"+moved["id"].(string), nil)
	require.Equal(t, http.StatusOK, status)
	refused(t, w.edit("bob", moved), "and taken out of it, loses it")

	status, out = w.share(topID, map[string]any{"shares": []any{}})
	require.Equal(t, http.StatusOK, status, out)
	status, top = w.as("ada", http.MethodGet, pages+"/"+topID, nil)
	require.Equal(t, http.StatusOK, status)
	refused(t, w.edit("bob", top), "a share taken away takes the access")
}

// TestDocumentAccess_TheRoleOfAShareIsWhatItCarries holds each of the
// four roles against the routes that ask for their action.
func TestDocumentAccess_TheRoleOfAShareIsWhatItCarries(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	page := w.page("Plans", "page")
	id := page["id"].(string)

	w.shareWith(id, w.user("bob"), "comment")
	assert.Equal(t, http.StatusCreated, w.comment("bob", id))
	refused(t, w.edit("bob", page), "comment does not edit")

	w.shareWith(id, w.user("bob"), "edit")
	assert.Equal(t, http.StatusOK, w.edit("bob", page))
	status, _ := w.as("bob", http.MethodPut, nodes+"/"+id+"/publication", nil)
	refused(t, status, "edit does not publish")

	w.shareWith(id, w.user("bob"), "manage")
	status, out := w.as("bob", http.MethodPut, nodes+"/"+id+"/publication", nil)
	assert.Equal(t, http.StatusOK, status, out)
	status, out = w.as("bob", http.MethodPut, nodes+"/"+id+"/sharing", map[string]any{"shares": []map[string]any{
		{"recipient": w.user("cy").String(), "role": "edit"},
		{"recipient": w.user("bob").String(), "role": "manage"},
	}})
	assert.Equal(t, http.StatusOK, status, "manage shares: %v", out)
}

// TestDocumentAccess_AShareWithATeamReachesWhoeverIsInIt shares a page
// with a team and shows its member edits it and another does not.
func TestDocumentAccess_AShareWithATeamReachesWhoeverIsInIt(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	page := w.page("Plans", "page")
	w.shareWith(page["id"].(string), w.eng, "edit")

	assert.Equal(t, http.StatusOK, w.edit("dee", page), "dee is in eng")
	refused(t, w.edit("bob", page), "bob is not")
}

// TestDocumentAccess_APageSharedOnlyToThoseListedIsForbiddenToEveryoneElse
// lists bob on a page and shows the others, an owner among them, are
// refused it by every route that names it and miss it in every list,
// the tree, the search and the agenda, while the page beside it is
// untouched.
func TestDocumentAccess_APageSharedOnlyToThoseListedIsForbiddenToEveryoneElse(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	secret := w.page("Secret plans", "page")
	id := secret["id"].(string)
	under := w.child("Secret notes", id)
	open := w.page("Open plans", "page")

	status, out := w.share(id, map[string]any{
		"shares":     []map[string]any{{"recipient": w.user("bob").String(), "role": "view"}},
		"listedOnly": true,
	})
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, true, out["listedOnly"])

	for _, who := range []string{"ada", "bob"} {
		status, _ = w.as(who, http.MethodGet, pages+"/"+id, nil)
		assert.Equal(t, http.StatusOK, status, "%s is listed", who)
		status, _ = w.as(who, http.MethodGet, pages+"/"+under["id"].(string), nil)
		assert.Equal(t, http.StatusOK, status, "%s reaches what is under it", who)
	}
	for _, who := range []string{"cy", "oli"} {
		for _, path := range []string{pages + "/" + id, pages + "/" + under["id"].(string)} {
			status, _ = w.as(who, http.MethodGet, path, nil)
			refused(t, status, who+" "+path)
		}
		refused(t, w.edit(who, secret), who+" edits")
		assert.Contains(t, []int{http.StatusForbidden, http.StatusNotFound}, w.comment(who, id), who+" comments")

		status, out = w.as(who, http.MethodGet, pages, nil)
		require.Equal(t, http.StatusOK, status)
		assert.False(t, mentions(out, id), who+": the list omits it")
		assert.True(t, mentions(out, open["id"].(string)), who+": the list holds the page beside it")
		status, out = w.as(who, http.MethodGet, "/v1/orgs/acme/cowork/page-tree", nil)
		require.Equal(t, http.StatusOK, status)
		assert.False(t, mentions(out, id), who+": the tree omits it")
		assert.False(t, mentions(out, under["id"].(string)), who+": and what is under it")
		status, out = w.as(who, http.MethodGet, "/v1/orgs/acme/cowork/page-search?q="+url.QueryEscape("Secret"), nil)
		require.Equal(t, http.StatusOK, status)
		assert.False(t, mentions(out, id), who+": the search omits it")
		status, out = w.as(who, http.MethodGet, "/v1/orgs/acme/cowork/my-schedule", nil)
		require.Equal(t, http.StatusOK, status)
		assert.False(t, mentions(out, id), who+": the agenda omits it")
	}
	status, _ = w.as("cy", http.MethodGet, pages+"/"+open["id"].(string), nil)
	assert.Equal(t, http.StatusOK, status, "the page beside it is untouched")

	status, out = w.share(id, map[string]any{"shares": []map[string]any{
		{"recipient": w.user("bob").String(), "role": "view"}, {"recipient": w.user("ada").String(), "role": "manage"},
	}, "listedOnly": false})
	require.Equal(t, http.StatusOK, status, out)
	status, _ = w.as("cy", http.MethodGet, pages+"/"+id, nil)
	assert.Equal(t, http.StatusOK, status, "listing lifted")
}

// TestDocumentAccess_APageSharedOnlyToThoseListedNeedsAPersonOrATeamToManageIt
// refuses a list that would leave nobody to manage the page, and one
// that gives a bot manage, which a bot never holds.
func TestDocumentAccess_APageSharedOnlyToThoseListedNeedsAPersonOrATeamToManageIt(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	page := w.page("Plans", "page")
	id := page["id"].(string)
	status, out := w.share(id, map[string]any{
		"shares":     []map[string]any{{"recipient": w.user("bob").String(), "role": "view"}},
		"listedOnly": true,
	})
	require.Equal(t, http.StatusOK, status, out)
	manager := false
	for _, s := range out["shares"].([]any) {
		share := s.(map[string]any)
		if share["recipient"] == w.user("ada").String() {
			manager = share["role"] == "manage"
		}
	}
	assert.True(t, manager, "the sharer who listed the page is listed with manage")

	status, out = w.share(id, map[string]any{"shares": []map[string]any{{"recipient": w.user("bob").String(), "role": "view"}}})
	assert.Equal(t, http.StatusBadRequest, status, "a list with nobody to manage it: %v", out)
	assert.Contains(t, out["detail"], "manage")

	status, out = w.share(id, map[string]any{"shares": []map[string]any{{"recipient": w.bot.GRN.String(), "role": "manage"}}})
	assert.Equal(t, http.StatusBadRequest, status, "a bot never manages: %v", out)

	status, out = w.share(id, map[string]any{"shares": []map[string]any{
		{"recipient": w.eng.String(), "role": "manage"},
	}})
	assert.Equal(t, http.StatusOK, status, "a team may manage it: %v", out)
	status, _ = w.as("dee", http.MethodGet, pages+"/"+id, nil)
	assert.Equal(t, http.StatusOK, status, "and so lists its members")
}

// TestDocumentAccess_ABotsMemoryIsTheBotsAndItsOwnersAlone writes a
// page into a bot's memory as the member who registered it and shows
// another member, an owner of the organization among them, is refused
// it, while the bot's owner is not.
func TestDocumentAccess_ABotsMemoryIsTheBotsAndItsOwnersAlone(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	// A bot writes its own memory, so the page is written as the bot
	// does, through the store. The memory routes are the bot's and its
	// owner's alone; the forbid is what holds where the default role or
	// a share would reach the page another way, so it is asked of the
	// service directly.
	remembered, err := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t)).Remember(context.Background(), orgRootGRN("acme"), w.bot.GRN,
		document.NodeDraft{Title: "Lesson", Kind: document.NodePage})
	require.NoError(t, err)
	require.Eventually(t, func() bool { return len(outboxMarks(t, w.pool)) == 0 }, 10*time.Second, 50*time.Millisecond,
		"the service holds the bot's home")

	page := grn.New("acme", "document", remembered.ID)
	may := func(who grn.GRN) bool {
		d, err := w.rp.asked.Evaluate(context.Background(), policydecision.Question{
			Subject: who, Action: "iam:document.read", Resource: page, Current: true,
		})
		require.NoError(t, err)
		return d.Allowed
	}
	assert.True(t, may(w.bot.GRN), "the bot reads it")
	assert.True(t, may(w.user("ada")), "so does the member who registered it")
	assert.False(t, may(w.user("bob")), "another member does not, the default role notwithstanding")
	assert.False(t, may(w.user("oli")), "nor an owner of the organization")
}

// TestDocumentAccess_AnAccessSentAgainIsHeldAsItWas holds that an access
// the policy service already holds is taken when the feed sends it
// again: a default role set to what it is, a restriction, a bot's home
// and a share, as the feed marks each when it is started anew. None is
// set aside, and each still decides.
func TestDocumentAccess_AnAccessSentAgainIsHeldAsItWas(t *testing.T) {
	ctx := context.Background()
	w := newAccessWorld(t)
	w.defaultRole("edit")
	secret := w.page("Secret", "page")
	id := secret["id"].(string)
	w.listOnly(id, "bob")
	_, err := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t)).Remember(ctx, orgRootGRN("acme"), w.bot.GRN,
		document.NodeDraft{Title: "Lesson", Kind: document.NodePage})
	require.NoError(t, err)
	settled := func() {
		require.Eventually(t, func() bool {
			return countRows(t, w.pool, `SELECT count(*) FROM policy_outbox WHERE set_aside_at IS NULL`) == 0
		}, 10*time.Second, 50*time.Millisecond, "the feed is delivered")
	}
	settled()

	w.defaultRole("edit")
	execSQL(t, w.pool, `SELECT policy_outbox_mark('Iam::DocumentAccess', 'restrict ' || cowork_document_grn(org_grn, id)) FROM cowork_nodes`)
	execSQL(t, w.pool, `SELECT policy_outbox_mark('Iam::DocumentAccess', 'share ' || cowork_document_grn(n.org_grn, n.id) || ' ' || s.recipient_grn)
		FROM cowork_shares s JOIN cowork_nodes n ON n.id = s.node_id`)
	settled()
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM policy_outbox WHERE set_aside_at IS NOT NULL`), "none is refused")

	status, _ := w.as("bob", http.MethodGet, pages+"/"+id, nil)
	assert.Equal(t, http.StatusOK, status, "who is listed reads it")
	status, _ = w.as("cy", http.MethodGet, pages+"/"+id, nil)
	assert.Equal(t, http.StatusNotFound, status, "who is not does not")
	assert.Equal(t, http.StatusOK, w.edit("cy", w.page("Open", "page")), "the default role holds elsewhere")
}

// TestDocumentAccess_TheRoutesOfEveryFamilyAskOnThePage shows a member
// who holds view alone is refused by each family of page routes that
// writes or reaches under a page: the page, its values, its sheet, its
// file, its room, its live channel and its sharing, and that the page
// is left as it was.
func TestDocumentAccess_TheRoutesOfEveryFamilyAskOnThePage(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	page := w.page("Plans", "page")
	id := page["id"].(string)
	room := w.page("Talk", "chat_room")
	roomID := room["id"].(string)
	base := pages + "/" + id
	calls := []struct {
		name, method, path string
		body               any
	}{
		{"change", http.MethodPatch, base, map[string]any{"version": 1, "title": "Taken"}},
		{"properties", http.MethodPatch, base + "/properties", map[string]any{"version": 1, "properties": map[string]any{}}},
		{"sheet", http.MethodPut, base + "/sheet", map[string]any{"version": 1}},
		{"file", http.MethodPut, base + "/file?version=1", []byte("bytes")},
		{"live push", http.MethodPost, base + "/live/updates", []byte{0}},
		{"move", http.MethodPost, base + "/move", map[string]any{}},
		{"trash", http.MethodDelete, base, nil},
		{"meeting", http.MethodPost, base + "/room/meetings", map[string]any{"title": "Sync"}},
		{"comment", http.MethodPost, nodes + "/" + id + "/comments", map[string]any{"body": "noted"}},
		{"share", http.MethodPut, nodes + "/" + id + "/sharing", map[string]any{"shares": []any{}}},
		{"publish", http.MethodPut, nodes + "/" + id + "/publication", nil},
		{"message", http.MethodPost, nodes + "/" + roomID + "/room/messages", map[string]any{"body": "hello"}},
		{"create under", http.MethodPost, pages, map[string]any{"title": "Mine", "parent": id}},
	}
	for _, c := range calls {
		status, _ := w.as("bob", c.method, c.path, c.body)
		refused(t, status, c.name)
		assert.NotEqual(t, http.StatusOK, status, c.name)
		assert.NotEqual(t, http.StatusCreated, status, c.name)
	}
	status, got := w.as("ada", http.MethodGet, base, nil)
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, "Plans", got["title"], "the page is as it was")
}

// TestDocumentAccess_APageSaysItIsSharedAndItsSharingWhoManagesIt reads
// the mark a list gives a page shared with somebody else, and the people
// the policy service says manage it: by their role in the organization,
// by a share with them or with their team, and not by the role on a page
// shared only to those listed.
func TestDocumentAccess_APageSaysItIsSharedAndItsSharingWhoManagesIt(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	id := w.page("Plans", "page")["id"].(string)
	alone := w.page("Mine", "page")["id"].(string)
	w.shareWith(alone, w.user("ada"), "manage")
	status, out := w.share(id, map[string]any{"shares": []map[string]any{
		{"recipient": w.user("bob").String(), "role": "view"}, {"recipient": w.eng.String(), "role": "manage"},
	}})
	require.Equal(t, http.StatusOK, status, out)
	managers := func(who string) any {
		status, out := w.as(who, http.MethodGet, nodes+"/"+id+"/sharing?managers=true", nil)
		require.Equal(t, http.StatusOK, status, out)
		return out["managers"]
	}
	want := []any{w.user("ada").String(), w.user("dee").String(), w.user("oli").String()}
	assert.ElementsMatch(t, want, managers("ada"))
	assert.NotContains(t, out, "managers", "a write asks about nobody")
	_, out = w.as("ada", http.MethodGet, nodes+"/"+id+"/sharing", nil)
	assert.NotContains(t, out, "managers", "nor a read that does not want them")

	shared := func(who string) map[string]any {
		status, out := w.as(who, http.MethodGet, pages, nil)
		require.Equal(t, http.StatusOK, status, out)
		marks := map[string]any{}
		for _, p := range out["pages"].([]any) {
			p := p.(map[string]any)
			if p["id"] == id || p["id"] == alone {
				marks[p["id"].(string)] = p["shared"]
			}
		}
		return marks
	}
	assert.Equal(t, map[string]any{id: true, alone: nil}, shared("ada"), "a share with the caller alone is no mark")
	assert.Equal(t, map[string]any{id: true, alone: true}, shared("bob"))

	assert.ElementsMatch(t, want, managers("bob"), "whoever reads the list reads who manages")

	status, out = w.share(id, map[string]any{
		"shares":     []map[string]any{{"recipient": w.eng.String(), "role": "manage"}},
		"listedOnly": true,
	})
	require.Equal(t, http.StatusOK, status, out)
	assert.ElementsMatch(t, []any{w.user("ada").String(), w.user("dee").String()}, managers("ada"),
		"an owner who is not listed does not manage it")
}

func TestDocumentAccess_ASharingSaysWhatAPageAboveNarrows(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	top := w.page("Plans", "page")["id"].(string)
	under := w.child("Notes", top)["id"].(string)

	status, out := w.share(top, map[string]any{"shares": []map[string]any{}, "listedOnly": true})
	require.Equal(t, http.StatusOK, status, out)
	assert.NotContains(t, out, "listedAbove", "a page is not above itself")
	shares := out["shares"]
	require.NotEmpty(t, shares, "narrowing lists the caller")
	status, out = w.share(top, map[string]any{"shares": shares, "listedOnly": true})
	require.Equal(t, http.StatusOK, status, "the list as answered is taken back: %v", out)

	status, out = w.as("ada", http.MethodGet, nodes+"/"+under+"/sharing", nil)
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, top, out["listedAbove"])
	assert.Equal(t, false, out["listedOnly"])
}
