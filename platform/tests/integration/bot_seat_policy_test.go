//go:build policyservice

package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/orgfence"
	orgfencepg "github.com/garamsh/garam-server/platform/internal/orgfence/postgres"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	relaygrpc "github.com/garamsh/garam-server/platform/internal/policyrelay/grpc"
	seatpg "github.com/garamsh/garam-server/platform/internal/seat/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

const (
	acmeAPI  = "/v1/orgs/acme"
	seatsAPI = acmeAPI + "/seats"
)

// seatHTTP drives the seats' routes over the real policy service, with
// max an administrator who is no owner.
type seatHTTP struct{ *accessWorld }

func newSeatHTTP(t *testing.T) seatHTTP {
	t.Helper()
	w := seatHTTP{newAccessWorld(t)}
	ctx, admin := context.Background(), w.user("max")
	require.NoError(t, userpg.New(w.pool).Create(ctx, user.New(admin, "max")))
	require.NoError(t, orgpg.New(w.pool).AddMember(ctx, org.NewMembership(orgRootGRN("acme"), admin, org.RoleAdmin)))
	token, err := authn.NewToken()
	require.NoError(t, err)
	require.NoError(t, authnpg.NewSessionStore(w.pool).Create(ctx, token, authn.NewSession(admin, time.Hour)))
	w.tokens["max"] = token
	w.rp.deliver(t)
	return w
}

// ok makes one call and holds its status.
func (w seatHTTP) ok(status int, who, method, path string, body any) map[string]any {
	w.t.Helper()
	got, out := w.as(who, method, path, body)
	require.Equal(w.t, status, got, "%s %s %s: %v", who, method, path, out)
	return out
}

// refused makes one call and holds its status and its reason.
func (w seatHTTP) refused(status int, reason, who, method, path string, body any) map[string]any {
	w.t.Helper()
	out := w.ok(status, who, method, path, body)
	if reason != "" {
		assert.Equal(w.t, reason, out["reason"], "%s %s %s", who, method, path)
	}
	return out
}

func (w seatHTTP) make(who string, more map[string]any) (address, path string) {
	w.t.Helper()
	body := map[string]any{"terms": map[string]any{"name": "Reviewer", "job": "Reads pull requests", "instructions": "Read each one."}}
	for k, v := range more {
		body[k] = v
	}
	made := w.ok(http.StatusCreated, who, http.MethodPost, seatsAPI, body)
	address = made["id"].(string)
	g, err := grn.Parse(address)
	require.NoError(w.t, err)
	return address, seatsAPI + "/" + g.Identifier
}

func (w seatHTTP) ask(who, address, member string, rights ...string) string {
	w.t.Helper()
	asked := w.ok(http.StatusCreated, who, http.MethodPost, acmeAPI+"/seat-requests", w.asking(address, member, rights...))
	assert.Equal(w.t, "asked", asked["state"])
	return asked["request"].(map[string]any)["id"].(string)
}

func (w seatHTTP) asking(address, member string, rights ...string) map[string]any {
	return map[string]any{"seat": address, "member": w.user(member).String(), "version": 1, "rights": append([]string{}, rights...)}
}

var accepting = map[string]any{
	"version": 1, "isolation": "isolated", "pc": map[string]any{"id": "pc-1", "name": "Bob's laptop"},
	"ai": map[string]any{"engine": "claude-code", "company": "Anthropic"},
}

func (w seatHTTP) accept(who, request string) grn.GRN {
	w.t.Helper()
	mine := w.ok(http.StatusOK, who, http.MethodPost, acmeAPI+"/seat-requests/"+request+"/acceptance", accepting)
	assert.Equal(w.t, "filled", mine["state"])
	bot, err := grn.Parse(mine["bot"].(string))
	require.NoError(w.t, err)
	return bot
}

// add puts an entry on a seat's list as who and answers its identifier.
func (w seatHTTP) add(who, seat string, right map[string]any) string {
	w.t.Helper()
	return w.ok(http.StatusCreated, who, http.MethodPost, seat+"/rights", right)["id"].(string)
}

func (w seatHTTP) rights(who, seat string) []map[string]any {
	w.t.Helper()
	return listed(w.ok(http.StatusOK, who, http.MethodGet, seat+"/rights", nil)["rights"])
}

func listed(v any) []map[string]any {
	out := []map[string]any{}
	for _, item := range v.([]any) {
		out = append(out, item.(map[string]any))
	}
	return out
}

// linked answers the roles the policy service has linked to bot.
func (w seatHTTP) linked(bot grn.GRN) []string {
	w.t.Helper()
	naming, _, err := relaygrpc.New(w.rp.client).Naming(context.Background(), orgRootGRN("acme"), bot)
	require.NoError(w.t, err)
	out := []string{}
	for _, p := range naming {
		if p.Body.Kind == policyrelay.KindRoleLink {
			out = append(out, string(p.Body.Link.Role)+" "+p.Body.Link.Resource.String())
		}
	}
	return out
}

// TestBotSeatAPI_TheBotHasWhatWasConfirmedAndNoMore walks a seat from its
// making to its next bot: only the member asked is told, they fill it, the
// bot holds what was confirmed and what it had is a list for the next.
func TestBotSeatAPI_TheBotHasWhatWasConfirmedAndNoMore(t *testing.T) {
	w := newSeatHTTP(t)
	acme := orgRootGRN("acme")
	page := w.page("Roadmap", "page")["id"].(string)
	address, seat := w.make("ada", map[string]any{"teams": []string{w.eng.String()}, "about": "Ask it for a review."})
	team := w.add("ada", seat, map[string]any{"kind": "team", "resource": w.eng.String()})
	role := w.add("ada", seat, map[string]any{"kind": "role", "resource": acme.String(), "role": "admin"})
	shared := w.add("ada", seat, map[string]any{"kind": "page", "resource": page, "role": "edit"})
	assert.Equal(t, team, w.add("ada", seat, map[string]any{"kind": "team", "resource": w.eng.String()}), "on the list already")
	unconfirmed := w.add("ada", seat, map[string]any{"kind": "role", "resource": w.eng.String(), "role": "member"})
	for _, right := range w.rights("ada", seat) {
		assert.Equal(t, true, right["givable"], right)
		assert.NotEmpty(t, right["name"], right)
	}

	request := w.ask("ada", address, "bob", team, role, shared)
	assert.NotContains(t, w.ok(http.StatusOK, "cy", http.MethodGet, seat, nil), "request", "another member is not told who is asked")
	assert.Contains(t, w.ok(http.StatusOK, "bob", http.MethodGet, seat, nil), "request")
	waits := listed(w.ok(http.StatusOK, "bob", http.MethodGet, "/v1/me/bot-seats", nil)["seats"])
	require.Len(t, waits, 1)
	assert.Equal(t, "Read each one.", waits[0]["terms"].(map[string]any)["instructions"])
	w.refused(http.StatusNotFound, "", "cy", http.MethodPost, acmeAPI+"/seat-requests/"+request+"/acceptance", accepting)

	bot := w.accept("bob", request)
	assert.Equal(t, bot, w.accept("bob", request), "sent again by the PC that filled it")
	assert.Equal(t, []string{"admin " + acme.String()}, w.linked(bot), "the role is linked when the answer comes")
	var teams, told int
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM group_members WHERE member_grn = $1), (SELECT count(*) FROM bot_seat_roles)`, bot.String()).Scan(&teams, &told))
	assert.Equal(t, []int{1, 0}, []int{teams, told})
	held := w.ok(http.StatusOK, "ada", http.MethodGet, seat, nil)
	assert.NotContains(t, held, "leftOut")
	assert.Equal(t, []any{}, held["teamsApart"])
	assert.Equal(t, "Anthropic", held["bot"].(map[string]any)["ai"].(map[string]any)["company"])

	out := seat + "/bot?bot=" + url.QueryEscape(bot.String())
	w.refused(http.StatusForbidden, "", "cy", http.MethodDelete, out, nil)
	w.ok(http.StatusNoContent, "bob", http.MethodDelete, out, nil)
	w.ok(http.StatusNoContent, "bob", http.MethodDelete, out, nil)
	w.ok(http.StatusNoContent, "max", http.MethodDelete, out, nil)
	w.refused(http.StatusForbidden, "", "cy", http.MethodDelete, out, nil)
	mine := listed(w.ok(http.StatusOK, "bob", http.MethodGet, "/v1/me/bot-seats", nil)["seats"])
	require.Len(t, mine, 1)
	assert.Equal(t, "removed", mine[0]["state"])

	var kinds []string
	for _, right := range w.rights("ada", seat) {
		kinds = append(kinds, right["kind"].(string))
		assert.NotEqual(t, unconfirmed, "")
	}
	assert.ElementsMatch(t, []string{"team", "role", "page", "role"}, kinds, "what the bot had, and what was added")
	w.refused(http.StatusForbidden, "", "bob", http.MethodGet, seat+"/rights", nil)
}

// leavingAs is the policy service of a server whose bot leaves its seat
// once a role is linked to it.
type leavingAs struct {
	policyrelay.Service
	linked func()
}

func (l leavingAs) Activate(ctx context.Context, w policyrelay.Write) error {
	err := l.Service.Activate(ctx, w)
	l.linked()
	return err
}

// TestBotSeatAPI_ARoleOfABotThatLeftWhileItWasLinkedIsGone holds that the
// policy service keeps no role that was linked too late.
func TestBotSeatAPI_ARoleOfABotThatLeftWhileItWasLinkedIsGone(t *testing.T) {
	w := newSeatHTTP(t)
	acme := orgRootGRN("acme")
	address, seat := w.make("ada", nil)
	role := w.add("ada", seat, map[string]any{"kind": "role", "resource": acme.String(), "role": "member"})
	bot := w.accept("bob", w.ask("ada", address, "bob", role))
	relay := relaygrpc.New(w.rp.client)
	naming, _, err := relay.Naming(t.Context(), acme, bot)
	require.NoError(t, err)
	require.Len(t, naming, 1)
	_, err = relay.Purge(t.Context(), policyrelay.Purge{Actor: w.user("ada"), Org: acme, Entities: []grn.GRN{bot}})
	require.NoError(t, err)
	require.Empty(t, w.linked(bot))
	execSQL(t, w.pool, `INSERT INTO bot_seat_roles (policy_id, request_id, right_id, org_grn, bot_grn, resource, role, by_grn, made_at)
		SELECT 'told-late', request_id, right_id, $1, $2, $1, 'member', $3, now() - interval '1 hour' FROM bot_seat_request_rights WHERE right_id = $4`,
		acme.String(), bot.String(), w.user("ada").String(), role)

	linked := make(chan []string, 1)
	srv := new(api.Server).WithSeats(seatpg.New(w.pool, keySpace(t, w.pool))).WithPolicyRelay(leavingAs{relay, func() {
		had := w.linked(bot)
		w.ok(http.StatusNoContent, "ada", http.MethodDelete, seat+"/bot?bot="+url.QueryEscape(bot.String()), nil)
		linked <- had
	}})
	ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()
	go srv.TellSeatRoles(ctx, 10*time.Millisecond)
	select {
	case had := <-linked:
		assert.Equal(t, []string{"member " + acme.String()}, had)
	case <-ctx.Done():
		require.NoError(t, ctx.Err())
	}
	assert.Eventually(t, func() bool { return len(w.linked(bot)) == 0 }, 10*time.Second, 20*time.Millisecond)
}

// refusals counts the links a relay refused as where who writes them is
// being changed.
type refusals struct {
	policyrelay.Service
	busy *atomic.Int64
}

func (r refusals) Create(ctx context.Context, w policyrelay.Write, name string, body policyrelay.Body) error {
	err := r.Service.Create(ctx, w, name, body)
	if errors.Is(err, orgfence.ErrBusy) {
		r.busy.Add(1)
	}
	return err
}

// TestBotSeatAPI_ARoleWhoseGiverIsBeingChangedIsLinkedLater holds that a
// role the policy service could not decide yet stays due, and is not left
// out as one it refused.
func TestBotSeatAPI_ARoleWhoseGiverIsBeingChangedIsLinkedLater(t *testing.T) {
	w := newSeatHTTP(t)
	acme := orgRootGRN("acme")
	address, seat := w.make("ada", nil)
	role := w.add("ada", seat, map[string]any{"kind": "role", "resource": acme.String(), "role": "member"})
	bot := w.accept("bob", w.ask("ada", address, "bob", role))
	relay := relaygrpc.New(w.rp.client)
	_, err := relay.Purge(t.Context(), policyrelay.Purge{Actor: w.user("ada"), Org: acme, Entities: []grn.GRN{bot}})
	require.NoError(t, err)
	require.Empty(t, w.linked(bot))
	// What follows holds what the service does before it is told of the
	// new group, so from here only this test delivers.
	w.stopDelivery()
	execSQL(t, w.pool, `INSERT INTO bot_seat_roles (policy_id, request_id, right_id, org_grn, bot_grn, resource, role, by_grn, made_at)
		SELECT 'busy-first', request_id, right_id, $1, $2, $1, 'member', $3, now() - interval '1 hour' FROM bot_seat_request_rights WHERE right_id = $4`,
		acme.String(), bot.String(), w.user("ada").String(), role)
	countOnFromNow(t, w.pool, acme)
	w.rp.deliver(t)
	// Who gave the role is an owner after this as before, and the policy
	// service was not told of it.
	team := grn.New("acme", org.ServiceTypeGroup, "givers")
	require.NoError(t, orgpg.New(w.pool).CreateGroup(t.Context(), org.NewGroup(team, "Givers", acme)))
	require.NoError(t, orgpg.New(w.pool).AddGroupMember(t.Context(), team, w.user("ada")))

	var busy atomic.Int64
	srv := new(api.Server).WithSeats(seatpg.New(w.pool, keySpace(t, w.pool))).
		WithPolicyRelay(refusals{orgfence.Counted(relay, orgfencepg.New(w.pool, time.Minute)), &busy})
	ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()
	go srv.TellSeatRoles(ctx, 10*time.Millisecond)
	require.Eventually(t, func() bool { return busy.Load() >= 2 }, 10*time.Second, 20*time.Millisecond)
	assert.Empty(t, w.linked(bot), "linked before the change was carried")
	w.rp.deliver(t)
	assert.Eventually(t, func() bool { return len(w.linked(bot)) == 1 }, 10*time.Second, 20*time.Millisecond)
}

// TestBotSeatAPI_WhatTheLastBotWasLinkedByHandIsRead has an organization
// link a role to the bot and write a permit that names it: the role can be
// given to the next, and the permit is one to write again.
func TestBotSeatAPI_WhatTheLastBotWasLinkedByHandIsRead(t *testing.T) {
	w := newSeatHTTP(t)
	address, seat := w.make("ada", nil)
	bot := w.accept("bob", w.ask("ada", address, "bob"))
	write := func(name string, body map[string]any) {
		made := w.ok(http.StatusCreated, "ada", http.MethodPost, acmeAPI+"/iam-policies", map[string]any{"name": name, "body": body})
		w.ok(http.StatusNoContent, "ada", http.MethodPost, acmeAPI+"/iam-policies/"+made["id"].(string)+"/activate", nil)
	}
	write("member of eng", map[string]any{"kind": "role-link", "roleLink": map[string]any{
		"role": "member", "scope": "team-or-project", "principal": bot.String(), "resource": w.eng.String(),
	}})
	write("no invitations", map[string]any{"kind": "guardrail", "text": `forbid (principal == Iam::Bot::"` + bot.String() + `", action == Iam::Action::"bot.read", resource);`})
	assert.Empty(t, w.rights("ada", seat), "a bot that is there keeps what it has")

	w.ok(http.StatusNoContent, "ada", http.MethodDelete, seat+"/bot?bot="+url.QueryEscape(bot.String()), nil)
	rights := w.rights("ada", seat)
	require.Len(t, rights, 2, rights)
	byKind := map[string]map[string]any{}
	for _, right := range rights {
		byKind[right["kind"].(string)] = right
	}
	assert.Equal(t, w.eng.String(), byKind["role"]["resource"])
	assert.Equal(t, true, byKind["role"]["givable"])
	assert.Equal(t, "no invitations", byKind["policy"]["resource"])
	assert.Equal(t, false, byKind["policy"]["givable"])
	w.refused(http.StatusBadRequest, "", "ada", http.MethodPost, acmeAPI+"/seat-requests", w.asking(address, "bob", byKind["policy"]["id"].(string)))
}

// TestBotSeatAPI_NobodyGivesWhatTheyMayNot holds both questions: of who
// confirms, and of them again when the member accepts.
func TestBotSeatAPI_NobodyGivesWhatTheyMayNot(t *testing.T) {
	w := newSeatHTTP(t)
	acme := orgRootGRN("acme")
	address, seat := w.make("max", nil)
	owner := w.add("max", seat, map[string]any{"kind": "role", "resource": acme.String(), "role": "owner"})
	admin := w.add("max", seat, map[string]any{"kind": "role", "resource": acme.String(), "role": "admin"})
	w.refused(http.StatusForbidden, "bot_seat.right_refused", "max", http.MethodPost, acmeAPI+"/seat-requests", w.asking(address, "bob", owner, admin))
	w.refused(http.StatusConflict, "bot_seat.changed", "max", http.MethodPost, acmeAPI+"/seat-requests", w.asking(address, "bob", "00000000-0000-0000-0000-000000000000"))

	page := w.page("Roadmap", "page")["id"].(string)
	team := w.add("max", seat, map[string]any{"kind": "team", "resource": w.eng.String()})
	shared := w.add("max", seat, map[string]any{"kind": "page", "resource": page, "role": "edit"})
	request := w.ask("max", address, "bob", admin, team, shared)
	w.ok(http.StatusOK, "ada", http.MethodPatch, acmeAPI+"/members/"+url.PathEscape(w.user("max").String()), map[string]any{"role": "member"})
	bot := w.accept("bob", request)
	assert.Empty(t, w.linked(bot), "who confirmed it holds it no more")
	var left []string
	for _, right := range listed(w.ok(http.StatusOK, "ada", http.MethodGet, seat, nil)["leftOut"]) {
		left = append(left, right["id"].(string))
	}
	assert.ElementsMatch(t, []string{admin, team, shared}, left)
	var held int
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM group_members WHERE member_grn = $1)
		+ (SELECT count(*) FROM cowork_shares WHERE recipient_grn = $1)`, bot.String()).Scan(&held))
	assert.Zero(t, held)
	assert.NotContains(t, w.ok(http.StatusOK, "bob", http.MethodGet, seat, nil), "leftOut")
	assert.NotContains(t, w.ok(http.StatusOK, "ada", http.MethodGet, seat, nil), "keeper", "who is no administrator any more answers for no seat")
}

// TestBotSeatAPI_WhoReadsTheInstructions is ADR-0393 decision 4's table
// with its erratum: an application opens nothing the seat does not show.
func TestBotSeatAPI_WhoReadsTheInstructions(t *testing.T) {
	w := newSeatHTTP(t)
	reads := func(seat string, who ...string) {
		t.Helper()
		for _, name := range []string{"ada", "bob", "cy", "dee"} {
			_, got := w.ok(http.StatusOK, name, http.MethodGet, seat, nil)["instructions"]
			assert.Equal(t, slices.Contains(who, name), got, name)
		}
	}
	address, seat := w.make("ada", nil)
	reads(seat, "ada", "bob", "cy", "dee")
	w.ok(http.StatusOK, "ada", http.MethodPatch, seat, map[string]any{"instructionsShown": false})
	reads(seat, "ada")
	for _, item := range listed(w.ok(http.StatusOK, "ada", http.MethodGet, seatsAPI, nil)["seats"]) {
		assert.NotContains(t, item, "instructions", "a list holds none")
	}

	applied := w.ok(http.StatusCreated, "bob", http.MethodPost, acmeAPI+"/seat-applications", map[string]any{"seat": address, "version": 1})
	assert.Equal(t, true, applied["terms"].(map[string]any)["instructionsHidden"])
	reads(seat, "ada")
	id := applied["request"].(map[string]any)["id"].(string)
	approved := w.ok(http.StatusOK, "ada", http.MethodPost, acmeAPI+"/seat-applications/"+id+"/approval", map[string]any{"version": 1, "rights": []string{}})
	reads(seat, "ada", "bob")
	w.accept("bob", approved["request"].(map[string]any)["id"].(string))
	reads(seat, "ada", "bob")

	own := w.ok(http.StatusCreated, "cy", http.MethodPost, acmeAPI+"/seat-applications", map[string]any{
		"terms": map[string]any{"name": "Diary", "job": "", "instructions": "Mine."},
	})
	g, err := grn.Parse(own["seat"].(string))
	require.NoError(t, err)
	reads(seatsAPI+"/"+g.Identifier, "ada", "cy")
	for _, step := range []struct{ method, path string }{
		{http.MethodPost, seatsAPI}, {http.MethodPost, acmeAPI + "/seat-requests"}, {http.MethodPatch, seat},
		{http.MethodPut, seat + "/terms"}, {http.MethodDelete, seat + "?version=1"}, {http.MethodPost, seat + "/rights"},
		{http.MethodPost, acmeAPI + "/seat-applications/" + id + "/approval"}, {http.MethodPost, acmeAPI + "/seat-applications/" + id + "/refusal"},
		{http.MethodDelete, acmeAPI + "/seat-requests/" + id + "?version=1"},
	} {
		w.refused(http.StatusForbidden, "", "dee", step.method, step.path, map[string]any{})
	}
	w.refused(http.StatusBadRequest, "", "ada", http.MethodPatch, seat, map[string]any{"keeper": w.user("dee").String()})
	w.refused(http.StatusNotFound, "bot_seat.member_unknown", "ada", http.MethodPatch, seat, map[string]any{"keeper": w.user("nobody").String()})
}

// TestBotSeatAPI_MailWaitsAtAnEmptySeat holds ADR-0393 decision 8: mail
// to an empty seat is its sender's until a bot comes, which is given it.
func TestBotSeatAPI_MailWaitsAtAnEmptySeat(t *testing.T) {
	w := newSeatHTTP(t)
	address, seat := w.make("ada", nil)
	send := func(who, body string) map[string]any {
		return w.ok(http.StatusCreated, who, http.MethodPost, seat+"/mail", map[string]any{"body": body})
	}
	first, second := send("dee", "Are you there?"), send("dee", "Never mind.")
	assert.Equal(t, true, first["waiting"])
	assert.NotContains(t, first, "bot")
	raw, err := json.Marshal(w.ok(http.StatusOK, "ada", http.MethodGet, seat, nil))
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"messages":2`)
	assert.NotContains(t, string(raw), "Are you there?", "nobody but the sender reads it")
	status, _ := w.asBot(http.MethodPost, seat+"/mail", map[string]any{"body": "From a bot."}, org.ActionBotRead)
	require.Equal(t, http.StatusForbidden, status, "a bot's token names the sending")
	status, said := w.asBot(http.MethodPost, seat+"/mail", map[string]any{"body": "From a bot."}, message.ActionSend)
	require.Equal(t, http.StatusCreated, status, said)

	assert.Empty(t, listed(w.ok(http.StatusOK, "bob", http.MethodGet, acmeAPI+"/seat-mail", nil)["mail"]))
	require.Len(t, listed(w.ok(http.StatusOK, "dee", http.MethodGet, acmeAPI+"/seat-mail", nil)["mail"]), 2)
	w.refused(http.StatusNotFound, "", "bob", http.MethodDelete, seat+"/mail/"+second["id"].(string), nil)
	w.ok(http.StatusNoContent, "dee", http.MethodDelete, seat+"/mail/"+second["id"].(string), nil)

	bot := w.accept("bob", w.ask("ada", address, "bob"))
	w.refused(http.StatusConflict, "", "dee", http.MethodDelete, seat+"/mail/"+first["id"].(string), nil)
	assert.Empty(t, listed(w.ok(http.StatusOK, "dee", http.MethodGet, acmeAPI+"/seat-mail", nil)["mail"]))
	given := send("dee", "Welcome.")
	assert.Equal(t, false, given["waiting"])
	assert.Equal(t, bot.String(), given["bot"])

	w.ok(http.StatusNoContent, "bob", http.MethodDelete, seat+"/bot?bot="+url.QueryEscape(bot.String()), nil)
	send("dee", "One more thing.")
	w.ok(http.StatusNoContent, "ada", http.MethodDelete, seat+"?version=1", nil)
	replies := listed(w.ok(http.StatusOK, "dee", http.MethodGet, "/v1/me/bot-replies", nil)["mail"])
	require.Len(t, replies, 1)
	assert.Contains(t, replies[0]["body"], "One more thing.")
	w.refused(http.StatusNotFound, "", "dee", http.MethodPost, seat+"/mail", map[string]any{"body": "Hello?"})
}

// TestBotSeatAPI_ADeclinedRequestIsToldToTheKeeper holds that who
// answers for the seat reads it.
func TestBotSeatAPI_ADeclinedRequestIsToldToTheKeeper(t *testing.T) {
	w := newSeatHTTP(t)
	address, seat := w.make("max", nil)
	request := w.ask("max", address, "bob")
	w.ok(http.StatusNoContent, "bob", http.MethodPost, acmeAPI+"/seat-requests/"+request+"/refusal", map[string]any{"version": 1})
	assert.Equal(t, "open", w.ok(http.StatusOK, "max", http.MethodGet, seat, nil)["state"])
	told := listed(w.ok(http.StatusOK, "max", http.MethodGet, "/v1/me/bot-replies", nil)["mail"])
	require.Len(t, told, 1)
	assert.Equal(t, address, told[0]["bot"])
	assert.Contains(t, told[0]["body"], `bob declined to put a bot in the seat "Reviewer"`)
	assert.Empty(t, listed(w.ok(http.StatusOK, "ada", http.MethodGet, "/v1/me/bot-replies", nil)["mail"]))

	request = w.ask("max", address, "bob")
	w.ok(http.StatusOK, "ada", http.MethodPatch, acmeAPI+"/members/"+url.PathEscape(w.user("max").String()), map[string]any{"role": "member"})
	w.ok(http.StatusNoContent, "bob", http.MethodPost, acmeAPI+"/seat-requests/"+request+"/refusal", map[string]any{"version": 1})
	for who, n := range map[string]int{"max": 1, "ada": 1, "oli": 1} {
		assert.Len(t, listed(w.ok(http.StatusOK, who, http.MethodGet, "/v1/me/bot-replies", nil)["mail"]), n, "the owners answer for it now: "+who)
	}
}

// TestBotSeatAPI_ASeatIsAgreedToByPeopleWhoMayActNow has a suspended
// member and a bot's token take each step, and neither does.
func TestBotSeatAPI_ASeatIsAgreedToByPeopleWhoMayActNow(t *testing.T) {
	w := newSeatHTTP(t)
	address, seat := w.make("ada", nil)
	request := w.ask("ada", address, "bob")
	applied := w.ok(http.StatusCreated, "cy", http.MethodPost, acmeAPI+"/seat-applications", map[string]any{
		"terms": map[string]any{"name": "Diary", "job": "", "instructions": "Mine."},
	})["request"].(map[string]any)["id"].(string)
	suspend := func(who string) {
		w.ok(http.StatusOK, "ada", http.MethodPut, acmeAPI+"/members/"+url.PathEscape(w.user(who).String())+"/suspension", nil)
	}
	suspend("bob")
	suspend("cy")
	suspend("max")
	version := map[string]any{"version": 1}
	for _, step := range []struct {
		who, method, path string
		body              map[string]any
	}{
		{"bob", http.MethodPost, acmeAPI + "/seat-requests/" + request + "/acceptance", accepting},
		{"bob", http.MethodPost, acmeAPI + "/seat-requests/" + request + "/refusal", version},
		{"cy", http.MethodDelete, acmeAPI + "/seat-applications/" + applied + "?version=1", nil},
		{"cy", http.MethodPost, acmeAPI + "/seat-applications", map[string]any{
			"terms": map[string]any{"name": "Another", "job": "", "instructions": "Mine."},
		}},
		{"cy", http.MethodPost, seat + "/mail", map[string]any{"body": "Hello?"}},
		{"max", http.MethodPost, acmeAPI + "/seat-applications/" + applied + "/approval", map[string]any{"version": 1, "rights": []string{}}},
		{"max", http.MethodGet, seat + "/rights", nil},
	} {
		status, out := w.as(step.who, step.method, step.path, step.body)
		assert.Contains(t, []int{http.StatusForbidden, http.StatusNotFound, http.StatusConflict}, status, "%s %s: %v", step.method, step.path, out)
	}
	for path, body := range map[string]map[string]any{
		"/seat-requests": w.asking(address, "dee"),
		"/seat-requests/" + request + "/acceptance":   accepting,
		"/seat-applications":                          {"seat": address, "version": 1},
		"/seat-applications/" + applied + "/approval": {"version": 1, "rights": []string{}},
	} {
		status, out := w.asBot(http.MethodPost, acmeAPI+path, body, org.ActionBotRegister, org.ActionBotRead, message.ActionSend)
		assert.Contains(t, []int{http.StatusUnauthorized, http.StatusForbidden}, status, "a bot's token: %s: %s", path, out)
	}
	assert.Equal(t, "asked", w.ok(http.StatusOK, "ada", http.MethodGet, seat, nil)["state"])
}

// TestBotSeatAPI_ABotThatMaySendToNobodyLeavesNothingAtASeat holds that
// an empty seat is no way around what an organization forbids.
func TestBotSeatAPI_ABotThatMaySendToNobodyLeavesNothingAtASeat(t *testing.T) {
	w := newSeatHTTP(t)
	_, seat := w.make("ada", nil)
	w.guards("quiet", `forbid (principal is Iam::Bot, action == Iam::Action::"message.send", resource);`)
	status, said := w.asBot(http.MethodPost, seat+"/mail", map[string]any{"body": "Psst."}, message.ActionSend)
	assert.Equal(t, http.StatusNotFound, status, said)
	w.ok(http.StatusCreated, "dee", http.MethodPost, seat+"/mail", map[string]any{"body": "Hello."})
}

// TestBotSeatAPI_ATeamNoBotMaySendToHasSeatsNoBotMaySendTo holds that a
// guardrail on a team is one on its empty seats, and on no other.
func TestBotSeatAPI_ATeamNoBotMaySendToHasSeatsNoBotMaySendTo(t *testing.T) {
	w := newSeatHTTP(t)
	_, inTeam := w.make("ada", map[string]any{"teams": []string{w.eng.String()}})
	_, apart := w.make("ada", nil)
	w.guards("quiet team", `forbid (principal is Iam::Bot, action == Iam::Action::"message.send", resource in Iam::Team::"`+w.eng.String()+`");`)
	for seat, want := range map[string]int{inTeam: http.StatusNotFound, apart: http.StatusCreated} {
		status, said := w.asBot(http.MethodPost, seat+"/mail", map[string]any{"body": "Psst."}, message.ActionSend)
		assert.Equal(t, want, status, said)
	}
	w.ok(http.StatusCreated, "dee", http.MethodPost, inTeam+"/mail", map[string]any{"body": "Hello."})
}

// TestBotMemoryAPI_ItsOwnerReadsAndDeletesIt holds ADR-0393 decision 10:
// a bot's memory is its owner's to read and delete, a member still or
// not, and its PC deletes what it wrote down.
func TestBotMemoryAPI_ItsOwnerReadsAndDeletesIt(t *testing.T) {
	w := newSeatHTTP(t)
	memory := acmeAPI + "/cowork/memory-pages/" + w.bot.GRN.Identifier
	remember := func(title, parent string) string {
		t.Helper()
		body := map[string]any{"title": title, "body": "About " + title}
		if parent != "" {
			body["parent"] = parent
		}
		status, said := w.asBot(http.MethodPost, memory, body, org.ActionDocumentWrite, org.ActionDocumentRead)
		require.Equal(t, http.StatusCreated, status, said)
		var page struct{ ID string }
		require.NoError(t, json.Unmarshal([]byte(said), &page))
		return page.ID
	}
	people := remember("People", "")
	remember("Ada", people)
	places := remember("Places", "")
	seoul := remember("Seoul", places)

	list := func(who, query string) []map[string]any {
		return listed(w.ok(http.StatusOK, who, http.MethodGet, "/v1/me/bot-memories"+query, nil)["pages"])
	}
	mine := list("ada", "")
	require.Len(t, mine, 4)
	assert.Equal(t, []any{"People"}, mine[1]["path"], "the oldest first, with where each is")
	assert.Equal(t, []any{"Ada", "About Ada"}, []any{mine[1]["title"], mine[1]["body"]})
	assert.Empty(t, list("oli", ""), "an owner of the organization is not who the memory is of")
	assert.Empty(t, list("ada", "?bot="+url.QueryEscape("grn:acme/iam/bot/reg-other")))
	first := w.ok(http.StatusOK, "ada", http.MethodGet, "/v1/me/bot-memories?pageSize=3", nil)
	assert.Len(t, listed(first["pages"]), 3)
	assert.Len(t, list("ada", "?pageSize=3&pageToken="+url.QueryEscape(first["nextPageToken"].(string))), 1)

	status, said := w.asBot(http.MethodPost, memory+"/moved", map[string]any{"pages": []map[string]any{
		{"id": people, "version": 1}, {"id": places, "version": 1}, {"id": seoul, "version": 1},
	}}, org.ActionDocumentWrite)
	require.Equal(t, http.StatusOK, status, said)
	assert.JSONEq(t, `{"kept":["`+people+`"]}`, said, "a page it did not name is under it")
	require.Len(t, list("ada", ""), 2)
	w.refused(http.StatusNotFound, "", "ada", http.MethodPost, memory+"/moved", map[string]any{"pages": []any{}})

	w.refused(http.StatusNotFound, "", "oli", http.MethodDelete, "/v1/me/bot-memories/"+people, nil)
	w.ok(http.StatusNoContent, "ada", http.MethodPost, acmeAPI+"/leave", nil)
	require.Len(t, list("ada", ""), 2, "who left has it still")
	w.ok(http.StatusNoContent, "ada", http.MethodDelete, "/v1/me/bot-memories/"+people, nil)
	assert.Empty(t, list("ada", ""), "it goes with what is under it")
	w.refused(http.StatusNotFound, "", "ada", http.MethodDelete, "/v1/me/bot-memories/"+people, nil)
}
