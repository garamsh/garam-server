//go:build policyservice

package integration_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	botswitchpg "github.com/garamsh/garam-server/platform/internal/botswitch/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	feedpg "github.com/garamsh/garam-server/platform/internal/policyfeed/postgres"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// giversWorld is the switches' world served with the stack's policy
// service: it decides each question and holds what the screen writes.
type giversWorld struct {
	switchWorld
	relay policyrelay.Service
	rp    *realPolicy
	team  grn.GRN
}

func newGiversWorld(t *testing.T, name string) giversWorld {
	t.Helper()
	w := giversWorld{switchWorld: newSwitchWorld(t, name)}
	// An owner, who the service lets write any rule, beside an admin.
	execSQL(t, w.pool, `UPDATE org_members SET role = 'owner' WHERE org_grn = $1 AND user_grn = $2`,
		w.org.String(), w.owner.String())
	w.team = grn.New(w.org.Identifier, org.ServiceTypeGroup, "ops")
	require.NoError(t, w.orgs.CreateGroup(t.Context(), org.NewGroup(w.team, "Ops", w.org)))
	require.NoError(t, w.orgs.AddGroupMember(t.Context(), w.team, w.sender))
	w.rp = startRealPolicy(t, w.pool)
	w.rp.deliver(t)
	w.rp.deliverWhileRunning(t)
	w.relay = realRelay(w.rp)
	w.serve(t, w.pool)
	return w
}

// serve puts the server that asks the policy service in place of the
// world's.
func (w *giversWorld) serve(t *testing.T, p *pgxpool.Pool) {
	t.Helper()
	bots := botpg.New(p, keySpace(t, p))
	apps := apppg.New(p)
	srv := api.NewServer(w.users, w.orgs, botpg.NewExecutionStore(p), nil, nil, authnpg.NewSessionStore(p),
		nil, nil, nil, nil, w.rp.asked, nil, api.Config{SessionTTL: time.Hour}).
		WithApps(apps, apps, bots, bots, bots).
		WithBotRuns(botrunpg.New(p)).
		WithBotSwitches(botswitchpg.New(p)).
		WithPolicyRelay(w.relay).
		WithMemberships(feedpg.NewStore(p))
	served := httptest.NewServer(apigen.HandlerWithOptions(srv, apigen.StdHTTPServerOptions{ErrorHandlerFunc: api.BindingError}))
	t.Cleanup(served.Close)
	w.server = served
}

// delivered waits until the service holds what the platform wrote.
func (w giversWorld) delivered() {
	w.t.Helper()
	require.Eventually(w.t, func() bool { return len(outboxMarks(w.t, w.pool)) == 0 }, 10*time.Second, 50*time.Millisecond)
}

// givers is what who reads of who may give the bot work.
func (w giversWorld) givers(who grn.GRN) apigen.BotWorkGivers {
	w.t.Helper()
	read := w.read(who)
	require.NotNil(w.t, read.Giving)
	return *read.Giving
}

// give chooses as who, from what they read now.
func (w giversWorld) give(who grn.GRN, choice apigen.BotWorkChangeGivingWho, people, teams []grn.GRN) (int, string) {
	w.t.Helper()
	return w.giveFrom(who, w.givers(who).Revision, choice, people, teams)
}

func (w giversWorld) giveFrom(who grn.GRN, revision string, choice apigen.BotWorkChangeGivingWho, people, teams []grn.GRN) (int, string) {
	w.t.Helper()
	named := func(of []grn.GRN) *[]string {
		out := make([]string, len(of))
		for i, g := range of {
			out[i] = g.String()
		}
		return &out
	}
	return w.send(who, http.MethodPatch, w.of(), map[string]any{"giving": map[string]any{
		"who": choice, "revision": revision, "people": named(people), "teams": named(teams),
	}}, nil)
}

// may reports whether each of the owner, the sender and the
// administrator may chat with the bot, as the service decides it.
func (w giversWorld) may() [3]bool {
	w.t.Helper()
	return [3]bool{w.read(w.owner).MayGive, w.read(w.sender).MayGive, w.read(w.admin).MayGive}
}

// listed are the guardrails the policy service holds of the
// organization.
func (w giversWorld) listed() (out []policyrelay.Policy) {
	w.t.Helper()
	found, err := w.relay.ListWithBodies(context.Background(), w.owner, w.org)
	require.NoError(w.t, err)
	for _, p := range found {
		if p.Kind == policyrelay.KindGuardrail && p.ManagedBy == "" {
			out = append(out, p)
		}
	}
	return out
}

func (w giversWorld) kept() (out string) {
	w.t.Helper()
	require.NoError(w.t, w.pool.QueryRow(w.t.Context(),
		`SELECT coalesce(max(guardrail_grn), '') FROM bot_work_settings WHERE bot_grn = $1`, w.bot.String()).Scan(&out))
	return out
}

func TestBotWorkGivers_TheChoiceIsTheOneGuardrailTheServiceDecidesBy(t *testing.T) {
	w := newGiversWorld(t, "acme")

	first := w.givers(w.admin)
	assert.Equal(t, apigen.BotWorkGiversEveryone, first.Who)
	assert.Nil(t, first.People)
	assert.Nil(t, first.Policies)
	assert.Equal(t, [3]bool{true, true, true}, w.may())
	assert.Nil(t, w.read(w.sender).Giving, "a member reads no policy")

	status, body := w.give(w.owner, apigen.BotWorkGiveChosen, []grn.GRN{w.admin}, nil)
	require.Equal(t, http.StatusOK, status, body)
	chosen := w.givers(w.admin)
	assert.Equal(t, apigen.BotWorkGiversChosen, chosen.Who)
	require.NotNil(t, chosen.People)
	assert.Equal(t, []apigen.TaskPerson{{Id: w.admin.String(), Name: "Ann"}}, *chosen.People)
	assert.Nil(t, chosen.Teams)
	assert.NotEqual(t, first.Revision, chosen.Revision)
	assert.Equal(t, [3]bool{false, false, true}, w.may(), "an administrator not chosen is refused too")
	require.Len(t, w.listed(), 1)
	made := w.listed()[0].ID
	assert.Equal(t, grn.New(w.org.Identifier, "policy", made).String(), w.kept())

	status, body = w.giveFrom(w.owner, first.Revision, apigen.BotWorkGiveEveryone, nil, nil)
	assert.Equal(t, http.StatusConflict, status, body)
	assert.Contains(t, body, "bot.work_changed")
	assert.Equal(t, [3]bool{false, false, true}, w.may())

	status, body = w.give(w.owner, apigen.BotWorkGiveChosen, nil, []grn.GRN{w.team})
	require.Equal(t, http.StatusOK, status, body)
	teamed := w.givers(w.admin)
	require.NotNil(t, teamed.Teams)
	assert.Equal(t, []apigen.ContactName{{Id: w.team.String(), Name: new("Ops")}}, *teamed.Teams)
	assert.Nil(t, teamed.People)
	assert.Equal(t, [3]bool{false, true, false}, w.may())
	require.Len(t, w.listed(), 1)
	assert.Equal(t, made, w.listed()[0].ID, "the same guardrail says the new choice")

	status, body = w.give(w.owner, apigen.BotWorkGiveEveryone, nil, nil)
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, apigen.BotWorkGiversEveryone, w.givers(w.admin).Who)
	assert.Equal(t, [3]bool{true, true, true}, w.may())
	assert.Empty(t, w.listed())
	assert.Empty(t, w.kept())
	assert.Nil(t, w.read(w.admin).ChangedBy, "who may give is no turn of the switch")
}

func TestBotWorkGivers_ARuleWrittenByHandIsNotChangedHere(t *testing.T) {
	w := newGiversWorld(t, "acme")
	write := func(text string) string {
		t.Helper()
		id, err := policyrelay.NewID()
		require.NoError(t, err)
		as := policyrelay.Write{Writer: w.owner, Org: w.org, ID: id}
		body := policyrelay.Body{Kind: policyrelay.KindGuardrail, Text: text}
		require.NoError(t, w.relay.Create(t.Context(), as, "by hand", body))
		require.NoError(t, w.relay.Activate(t.Context(), as))
		return id
	}
	refused := func() {
		t.Helper()
		status, body := w.give(w.owner, apigen.BotWorkGiveChosen, []grn.GRN{w.admin}, nil)
		assert.Equal(t, http.StatusConflict, status, body)
		assert.Contains(t, body, "bot.work_by_hand")
	}

	// A rule on another action bears on no chat.
	write(`forbid (principal, action == Iam::Action::"project.delete", resource);`)
	assert.Equal(t, apigen.BotWorkGiversEveryone, w.givers(w.admin).Who)

	id := write(`forbid (principal == Iam::User::"` + w.sender.String() + `", action == Iam::Action::"bot.chat", resource);`)
	read := w.givers(w.admin)
	assert.Equal(t, apigen.BotWorkGiversWritten, read.Who)
	require.NotNil(t, read.Policies)
	assert.Equal(t, []string{id}, *read.Policies)
	refused()
	require.NoError(t, w.relay.Delete(t.Context(), policyrelay.Write{Writer: w.owner, Org: w.org, ID: id}))

	// The screen's own guardrail, its text changed where policies are.
	status, body := w.give(w.owner, apigen.BotWorkGiveChosen, []grn.GRN{w.admin}, nil)
	require.Equal(t, http.StatusOK, status, body)
	var own string
	for _, p := range w.listed() {
		if grn.New(w.org.Identifier, "policy", p.ID).String() == w.kept() {
			own = p.ID
		}
	}
	require.NotEmpty(t, own)
	as := policyrelay.Write{Writer: w.owner, Org: w.org, ID: own}
	version, err := w.relay.AppendVersion(t.Context(), as, policyrelay.Body{Kind: policyrelay.KindGuardrail,
		Text: `forbid (principal, action == Iam::Action::"bot.chat", resource == Iam::Bot::"` + w.bot.String() + `")
  when { principal == Iam::User::"` + w.sender.String() + `" };`})
	require.NoError(t, err)
	require.NoError(t, w.relay.RollBack(t.Context(), as, version))
	read = w.givers(w.admin)
	assert.Equal(t, apigen.BotWorkGiversWritten, read.Who)
	assert.Nil(t, read.People)
	require.NotNil(t, read.Policies)
	assert.Equal(t, []string{own}, *read.Policies)
	refused()
	status, body = w.give(w.owner, apigen.BotWorkGiveEveryone, nil, nil)
	assert.Equal(t, http.StatusConflict, status, body)
}

func TestBotWorkGivers_AChoiceNamesMembersAndTeamsOfTheOrganization(t *testing.T) {
	w := newGiversWorld(t, "acme")
	stranger := grnOf("user", "givingbad-stranger")
	require.NoError(t, w.users.Create(t.Context(), user.New(stranger, "Sid")))

	for name, c := range map[string]struct {
		who           apigen.BotWorkChangeGivingWho
		people, teams []grn.GRN
	}{
		"chosen with nobody":       {who: apigen.BotWorkGiveChosen},
		"everyone with somebody":   {who: apigen.BotWorkGiveEveryone, people: []grn.GRN{w.admin}},
		"somebody of no org":       {who: apigen.BotWorkGiveChosen, people: []grn.GRN{stranger}},
		"a bot as a person":        {who: apigen.BotWorkGiveChosen, people: []grn.GRN{w.bot}},
		"a team that is not there": {who: apigen.BotWorkGiveChosen, teams: []grn.GRN{grn.New(w.org.Identifier, org.ServiceTypeGroup, "gone")}},
		"another org's team":       {who: apigen.BotWorkGiveChosen, teams: []grn.GRN{grn.New("rival", org.ServiceTypeGroup, "ops")}},
	} {
		status, body := w.give(w.owner, c.who, c.people, c.teams)
		assert.Equal(t, http.StatusBadRequest, status, "%s: %s", name, body)
	}
	assert.Empty(t, w.listed())
	status, body := w.give(w.owner, apigen.BotWorkGiveChosen, []grn.GRN{w.sender}, []grn.GRN{w.team})
	assert.Equal(t, http.StatusOK, status, "the control: %s", body)
}

// A change that takes a rule away or rewrites it is judged as any
// loosening of a guardrail is: an administrator's only where the rule is
// certain not to reach them, an owner's otherwise (ADR-0473).
func TestBotWorkGivers_WhatAnAdministratorMayChange(t *testing.T) {
	w := newGiversWorld(t, "acme")
	both := []grn.GRN{w.admin, w.sender}
	status, body := w.give(w.admin, apigen.BotWorkGiveChosen, both, nil)
	require.Equal(t, http.StatusOK, status, body)
	status, body = w.give(w.admin, apigen.BotWorkGiveChosen, []grn.GRN{w.admin}, nil)
	require.Equal(t, http.StatusOK, status, "narrowed, keeping themselves: %s", body)
	status, body = w.give(w.admin, apigen.BotWorkGiveEveryone, nil, nil)
	require.Equal(t, http.StatusOK, status, "a rule that never reached them: %s", body)
	assert.Equal(t, [3]bool{true, true, true}, w.may())

	status, body = w.give(w.admin, apigen.BotWorkGiveChosen, []grn.GRN{w.sender}, nil)
	require.Equal(t, http.StatusOK, status, "a new rule, which leaves them out: %s", body)
	for _, change := range []struct {
		who    apigen.BotWorkChangeGivingWho
		people []grn.GRN
	}{{who: apigen.BotWorkGiveEveryone}, {who: apigen.BotWorkGiveChosen, people: []grn.GRN{w.admin}}} {
		status, body = w.give(w.admin, change.who, change.people, nil)
		assert.Equal(t, http.StatusForbidden, status, body)
		assert.Contains(t, body, "iam:org.delete")
		assert.Equal(t, [3]bool{false, true, false}, w.may())
		assert.Equal(t, apigen.BotWorkGiversChosen, w.givers(w.admin).Who)
		assert.NotEmpty(t, w.kept())
	}
	status, body = w.give(w.owner, apigen.BotWorkGiveEveryone, nil, nil)
	assert.Equal(t, http.StatusOK, status, "the control: %s", body)
	assert.Equal(t, [3]bool{true, true, true}, w.may())
}
