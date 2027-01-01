package integration_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/seat"
	"github.com/garamsh/garam/lib/grn"
)

// things are one of each kind of what a bot may be given.
type things struct {
	team, project grn.GRN
	open, shut    string
}

func (w seatWorld) things(t *testing.T) things {
	t.Helper()
	ctx, slug := t.Context(), w.org.Identifier
	out := things{team: grn.New(slug, org.ServiceTypeGroup, slug+"-ops"), project: grn.New(slug, org.ServiceTypeProject, slug+"-site")}
	require.NoError(t, w.orgs.CreateGroup(ctx, org.NewGroup(out.team, "Ops", w.org)))
	require.NoError(t, w.orgs.CreateProject(ctx, org.NewProject(out.project, "Site", w.org)))
	execSQL(t, w.pool, `INSERT INTO connections (org_grn, name, provider, connected_by, status, sealed_access_token) VALUES ($1, 'slack', 'slack', $2, 'connected', '\x00')`,
		w.org.String(), w.admin.String())
	page := func(parent any, listed bool) string {
		var id string
		require.NoError(t, w.pool.QueryRow(ctx, `INSERT INTO cowork_nodes (org_grn, title, kind, author_grn, editor_grn, size, position, parent_id, listed_only)
			VALUES ($1, 'Plan', 'page', $2, $2, 0, 'a', $3::uuid, $4) RETURNING id::text`, w.org.String(), w.admin.String(), parent, listed).Scan(&id))
		return id
	}
	out.shut = page(nil, true)
	execSQL(t, w.pool, `INSERT INTO cowork_shares (node_id, recipient_grn, role, shared_by) VALUES ($1::uuid, $2, 'manage', $2)`, out.shut, w.admin.String())
	out.open = page(out.shut, false)
	return out
}

func (w seatWorld) rights(t testing.TB, s grn.GRN) []seat.Right {
	t.Helper()
	list, _, err := w.seats.Rights(t.Context(), w.org, s)
	require.NoError(t, err)
	return list
}

func rightIDs(list []seat.Right) []string {
	out := make([]string, len(list))
	for i, r := range list {
		out[i] = r.ID
	}
	return out
}

func kindsOf(list []seat.Right) []string {
	out := make([]string, len(list))
	for i, r := range list {
		out[i] = string(r.Kind) + " " + r.Resource + " " + r.Role
	}
	slices.Sort(out)
	return out
}

func (w seatWorld) askWith(t testing.TB, s grn.GRN, rights []string) seat.Seat {
	t.Helper()
	now, err := w.seats.Get(t.Context(), w.org, s)
	require.NoError(t, err)
	asked, err := w.seats.Ask(t.Context(), w.org, s, w.admin, w.owner, now.Last.Number, rights)
	require.NoError(t, err)
	return asked
}

func (w seatWorld) fillWith(t testing.TB, asked seat.Seat, may []string) grn.GRN {
	t.Helper()
	a := acceptance(asked.Last.Number, laptop)
	a.May = may
	m, err := w.seats.Accept(t.Context(), w.org, w.owner, asked.Request.ID, a)
	require.NoError(t, err)
	return m.Bot
}

func (w seatWorld) holds(t testing.TB, bot grn.GRN) int {
	t.Helper()
	return w.count(t, `SELECT (SELECT count(*) FROM group_members WHERE member_grn = $1) + (SELECT count(*) FROM project_members WHERE member_grn = $1)
		+ (SELECT count(*) FROM connection_allowed_bots WHERE bot_grn = $1) + (SELECT count(*) FROM cowork_shares WHERE recipient_grn = $1)`, bot.String())
}

// TestBotSeatRights_TheNextBotHasWhatWasConfirmedAndNoMore holds
// ADR-0393 decision 5: what a bot had is listed when it leaves and
// gives nothing, the next one has what was confirmed of it, and what
// who confirmed may not give any more is left out and named.
func TestBotSeatRights_TheNextBotHasWhatWasConfirmedAndNoMore(t *testing.T) {
	ctx := t.Context()
	w := newSeatWorld(t, "seatrights")
	has := w.things(t)
	made := w.make(t)
	_, err := w.seats.Create(ctx, w.org, w.admin, seat.Draft{Terms: seat.Terms{Name: "Other", Instructions: "x"}})
	require.NoError(t, err)
	assert.Empty(t, w.rights(t, made.GRN))

	// An administrator adds to it for a first bot too. The page beneath
	// is given after the one that shuts it.
	added := map[seat.RightKind]seat.Right{}
	for _, r := range []seat.Right{
		{Kind: seat.RightTeam, Resource: has.team.String()},
		{Kind: seat.RightProject, Resource: has.project.String()},
		{Kind: seat.RightAppConnection, Resource: "slack"},
		{Kind: seat.RightPage, Resource: has.open, Role: "view"},
		{Kind: seat.RightPage, Resource: has.shut, Role: "edit"},
		{Kind: seat.RightRole, Resource: w.org.String(), Role: "member"},
	} {
		one, err := w.seats.AddRight(ctx, w.org, made.GRN, r)
		require.NoError(t, err)
		again, err := w.seats.AddRight(ctx, w.org, made.GRN, r)
		require.NoError(t, err)
		assert.Equal(t, one, again, "what is there already is answered as it is")
		added[r.Kind] = one
	}
	assert.Equal(t, "Ops", added[seat.RightTeam].Name)
	list := w.rights(t, made.GRN)
	require.Len(t, list, 6)
	bot := w.fillWith(t, w.askWith(t, made.GRN, rightIDs(list)), rightIDs(list))
	assert.Equal(t, 5, w.holds(t, bot))
	due, err := w.seats.RolesDue(ctx, bot)
	require.NoError(t, err)
	require.Len(t, due, 1)
	assert.Equal(t, []any{w.admin, w.org, org.RoleMember}, []any{due[0].By, due[0].Resource, due[0].Role})
	late, err := w.seats.RolesDue(ctx, grn.GRN{})
	require.NoError(t, err)
	assert.Empty(t, late, "the request that gave it tells it")
	taken, down := 0, errors.New("the policy service is down")
	take := func(answer error) func(context.Context) error {
		return func(context.Context) error { taken++; return answer }
	}
	require.ErrorIs(t, w.seats.RoleTold(ctx, due[0], false, take(down)), down)
	waits, err := w.seats.RolesDue(ctx, bot)
	require.NoError(t, err)
	assert.Equal(t, due, waits, "one that was not taken is told again")
	require.NoError(t, w.seats.RoleTold(ctx, due[0], false, take(nil)))
	assert.Equal(t, 2, taken)
	for _, given := range []bool{false, true} {
		require.NoError(t, w.seats.RoleTold(ctx, due[0], given, take(nil)))
		assert.Equal(t, 2, taken, "what another replica told stays as it is")
	}
	assert.Equal(t, []string{"role " + w.org.String() + " member"}, kindsOf(w.kept(t, made.GRN).LeftOut), "the policy service refused it to who confirmed it")

	// What the bot was given since is listed with the rest. A share of a
	// task's page alone is the task's.
	require.NoError(t, w.seats.RemoveRight(ctx, w.org, made.GRN, added[seat.RightTeam].ID))
	require.NoError(t, w.seats.RemoveRight(ctx, w.org, made.GRN, added[seat.RightTeam].ID))
	assert.Equal(t, 5, w.holds(t, bot), "it takes nothing from the bot in the seat")
	execSQL(t, w.pool, `INSERT INTO cowork_shares (node_id, recipient_grn, role, shared_by, page_only) VALUES ($1::uuid, $2, 'comment', $3, true)`,
		has.open, bot.String(), w.admin.String())
	require.NoError(t, w.seats.Remove(ctx, w.org, made.GRN, w.admin, bot))
	assert.Zero(t, w.holds(t, bot), "the list gives nothing")
	list, left, err := w.seats.Rights(ctx, w.org, made.GRN)
	require.NoError(t, err)
	assert.Equal(t, bot, left)
	require.Len(t, list, 6)
	had := []seat.Right{{Kind: seat.RightRole, Resource: has.team.String(), Role: "admin"}, {Kind: seat.RightPolicy, Resource: "by hand"}}
	require.NoError(t, w.seats.ReadLeft(ctx, w.org, made.GRN, bot, had))
	require.NoError(t, w.seats.ReadLeft(ctx, w.org, made.GRN, bot, nil), "it is read once")
	list, left, err = w.seats.Rights(ctx, w.org, made.GRN)
	require.NoError(t, err)
	assert.Zero(t, left)
	require.Len(t, list, 8)

	policy := slices.IndexFunc(list, func(r seat.Right) bool { return r.Kind == seat.RightPolicy })
	_, err = w.seats.Ask(ctx, w.org, made.GRN, w.admin, w.owner, 1, []string{list[policy].ID})
	require.ErrorIs(t, err, seat.ErrPolicyRight)
	_, err = w.seats.Ask(ctx, w.org, made.GRN, w.admin, w.owner, 1, []string{added[seat.RightTeam].ID})
	require.ErrorIs(t, err, seat.ErrChanged, "it is off the list")
	assert.Zero(t, w.count(t, `SELECT count(*) FROM bot_seat_requests WHERE ended_at IS NULL`))

	// The next one is given what was confirmed and may be given now: not
	// the page, whose list the bot is not on, nor what was taken off the
	// list since.
	byKind := map[string]string{}
	for _, r := range list {
		byKind[string(r.Kind)+r.Resource] = r.ID
	}
	confirmed := []string{byKind["project"+has.project.String()], byKind["team"+has.team.String()], byKind["page"+has.open], byKind["app_connectionslack"]}
	asked := w.askWith(t, made.GRN, confirmed)
	require.NoError(t, w.seats.RemoveRight(ctx, w.org, made.GRN, byKind["app_connectionslack"]))
	waiting, by, err := w.seats.Confirmed(ctx, w.org, w.owner, asked.Request.ID)
	require.NoError(t, err)
	assert.Equal(t, w.admin, by)
	assert.Len(t, waiting, 3)
	_, _, err = w.seats.Confirmed(ctx, w.org, w.sender, asked.Request.ID)
	require.ErrorIs(t, err, seat.ErrRequestNotFound)
	next := w.fillWith(t, asked, []string{byKind["project"+has.project.String()], byKind["page"+has.open]})
	assert.Equal(t, 1, w.holds(t, next))
	assert.Equal(t, 1, w.count(t, `SELECT count(*) FROM project_members WHERE member_grn = $1`, next.String()))
	assert.Equal(t, []string{"page " + has.open + " view", "team " + has.team.String() + " "}, kindsOf(w.kept(t, made.GRN).LeftOut))

	// The list is what the last bot had and what was added.
	require.NoError(t, w.seats.Remove(ctx, w.org, made.GRN, w.owner, next))
	assert.ElementsMatch(t, []string{
		"page " + has.open + " view", "page " + has.shut + " edit", "project " + has.project.String() + " ", "role " + w.org.String() + " member",
	}, kindsOf(w.rights(t, made.GRN)))
	assert.Empty(t, w.kept(t, made.GRN).LeftOut, "nobody is in the seat")

	execSQL(t, w.pool, `DELETE FROM projects WHERE grn = $1`, has.project.String())
	_, err = w.seats.Ask(ctx, w.org, made.GRN, w.admin, w.owner, 1, []string{byKind["project"+has.project.String()]})
	require.ErrorIs(t, err, seat.ErrChanged, "it is no more")
}

func (w seatWorld) kept(t testing.TB, s grn.GRN) seat.Kept {
	t.Helper()
	kept, err := w.seats.Kept(t.Context(), w.org, []grn.GRN{s})
	require.NoError(t, err)
	require.Contains(t, kept, s)
	return kept[s]
}

// TestBotSeatRights_TheNextBotAsksWhereTheLastOneDid holds ADR-0477
// decision 4: a seat's list keeps the value of each connection.
func TestBotSeatRights_TheNextBotAsksWhereTheLastOneDid(t *testing.T) {
	ctx := t.Context()
	w := newSeatWorld(t, "seatvalue")
	w.things(t)
	made := w.make(t)
	slack, err := w.seats.AddRight(ctx, w.org, made.GRN, seat.Right{Kind: seat.RightAppConnection, Resource: "slack"})
	require.NoError(t, err)
	ids := []string{slack.ID}
	value := func(bot grn.GRN) (out string) {
		require.NoError(t, w.pool.QueryRow(ctx, `SELECT value FROM connection_bots WHERE bot_grn = $1`, bot.String()).Scan(&out))
		return out
	}

	first := w.fillWith(t, w.askWith(t, made.GRN, ids), ids)
	assert.Equal(t, "allow", value(first), "one nobody set goes at once")
	execSQL(t, w.pool, `UPDATE connection_bots SET value = 'ask' WHERE bot_grn = $1`, first.String())
	require.NoError(t, w.seats.Remove(ctx, w.org, made.GRN, w.admin, first))
	require.NoError(t, w.seats.ReadLeft(ctx, w.org, made.GRN, first, nil))

	next := w.fillWith(t, w.askWith(t, made.GRN, ids), ids)
	assert.Equal(t, "ask", value(next))
}

// TestBotSeatRights_AMemberWhoLeavesLeavesTheList holds that the list is
// written where a member's leaving ends the registration.
func TestBotSeatRights_AMemberWhoLeavesLeavesTheList(t *testing.T) {
	ctx := t.Context()
	w := newSeatWorld(t, "seatleaver")
	has := w.things(t)
	made := w.make(t)
	bot := w.fill(t, w.ask(t, made, w.owner), w.owner).Bot
	require.NoError(t, w.orgs.AddGroupMember(ctx, has.team, bot))
	require.NoError(t, w.orgs.RemoveMember(ctx, w.org, w.owner, org.RoleMember))
	assert.Equal(t, []string{"team " + has.team.String() + " "}, kindsOf(w.rights(t, made.GRN)))
	assert.Zero(t, w.holds(t, bot))
}

// TestBotSeatRights_WhatNoListHolds refuses an entry for what is not
// the organization's, or no right.
func TestBotSeatRights_WhatNoListHolds(t *testing.T) {
	ctx := t.Context()
	w := newSeatWorld(t, "seatbad")
	has := w.things(t)
	made := w.make(t)
	for name, tc := range map[string]struct {
		right seat.Right
		want  error
	}{
		"a team that is not there":    {seat.Right{Kind: seat.RightTeam, Resource: grn.New(w.org.Identifier, org.ServiceTypeGroup, "none").String()}, seat.ErrRightUnknown},
		"a page that is not there":    {seat.Right{Kind: seat.RightPage, Resource: "00000000-0000-0000-0000-000000000000", Role: "view"}, seat.ErrRightUnknown},
		"a connection that is not":    {seat.Right{Kind: seat.RightAppConnection, Resource: "none"}, seat.ErrRightUnknown},
		"another organization's team": {seat.Right{Kind: seat.RightTeam, Resource: "grn:other/iam/group/ops"}, nil},
		"a team with a role":          {seat.Right{Kind: seat.RightTeam, Resource: has.team.String(), Role: "admin"}, nil},
		"a bot that manages a page":   {seat.Right{Kind: seat.RightPage, Resource: has.open, Role: "manage"}, nil},
		"a role nobody has":           {seat.Right{Kind: seat.RightRole, Resource: w.org.String(), Role: "king"}, nil},
		"a role on another":           {seat.Right{Kind: seat.RightRole, Resource: "grn:root/iam/org/other", Role: "member"}, nil},
		"a policy":                    {seat.Right{Kind: seat.RightPolicy, Resource: "by hand"}, nil},
		"nothing":                     {seat.Right{Kind: seat.RightAppConnection}, nil},
	} {
		_, err := w.seats.AddRight(ctx, w.org, made.GRN, tc.right)
		require.Error(t, err, name)
		if tc.want != nil {
			require.ErrorIs(t, err, tc.want, name)
		}
	}
	assert.Empty(t, w.rights(t, made.GRN))
}

// TestBotSeatMail_WaitsForTheNextBot holds ADR-0393 decision 8: what is
// written to an empty seat is its next bot's, and its writer's alone
// until then.
func TestBotSeatMail_WaitsForTheNextBot(t *testing.T) {
	ctx := t.Context()
	w := newSeatWorld(t, "seatmail")
	made := w.make(t)
	other, err := w.seats.Create(ctx, w.org, w.admin, seat.Draft{Terms: seat.Terms{Name: "Other", Instructions: "x"}})
	require.NoError(t, err)
	writer := w.fill(t, w.ask(t, other, w.owner), w.owner).Bot

	first, err := w.seats.Leave(ctx, w.org, made.GRN, w.sender, "read this")
	require.NoError(t, err)
	second, err := w.seats.Leave(ctx, w.org, made.GRN, writer, "and this")
	require.NoError(t, err)
	third, err := w.seats.Leave(ctx, w.org, made.GRN, w.sender, "not this")
	require.NoError(t, err)

	left, err := w.seats.Left(ctx, w.org, w.sender, listfilter.Filter{})
	require.NoError(t, err)
	assert.Equal(t, []seat.Mail{first, third}, left)
	page, err := w.seats.Left(ctx, w.org, w.sender, listfilter.Filter{Limit: 5, After: listfilter.At(first.CreatedAt, first.ID)})
	require.NoError(t, err)
	assert.Equal(t, []seat.Mail{third}, page)
	kept := w.kept(t, made.GRN)
	assert.Equal(t, 3, kept.Waiting.Messages)
	assert.Equal(t, first.CreatedAt, kept.Waiting.Since)
	require.Len(t, kept.Waiting.From, 2)
	assert.Equal(t, []grn.GRN{w.sender, writer}, []grn.GRN{kept.Waiting.From[0].GRN, kept.Waiting.From[1].GRN})

	require.ErrorIs(t, w.seats.TakeMailBack(ctx, w.org, made.GRN, w.admin, third.ID), seat.ErrMailNotFound)
	require.NoError(t, w.seats.TakeMailBack(ctx, w.org, made.GRN, w.sender, third.ID))
	require.ErrorIs(t, w.seats.TakeMailBack(ctx, w.org, made.GRN, w.sender, third.ID), seat.ErrMailNotFound)

	bot := w.fill(t, w.ask(t, made, w.owner), w.owner).Bot
	got, err := w.store.Waiting(ctx, bot, listfilter.Filter{})
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, []string{first.ID, "read this", second.ID, "and this"}, []string{got[0].ID, got[0].Body, got[1].ID, got[1].Body})
	assert.Equal(t, first.CreatedAt, got[0].CreatedAt)
	require.ErrorIs(t, w.seats.TakeMailBack(ctx, w.org, made.GRN, w.sender, first.ID), seat.ErrMailGiven)
	_, err = w.seats.Leave(ctx, w.org, made.GRN, w.sender, "late")
	require.ErrorIs(t, err, seat.ErrOccupied)

	require.NoError(t, w.seats.Remove(ctx, w.org, made.GRN, w.admin, bot))
	assert.Zero(t, w.kept(t, made.GRN).Waiting.Messages, "what a bot was given does not wait again")
}

// TestBotSeatRights_ARoleToldOfABotThatLeftIsTakenAgain has the bot go
// while the policy service is told.
func TestBotSeatRights_ARoleToldOfABotThatLeftIsTakenAgain(t *testing.T) {
	ctx := t.Context()
	w := newSeatWorld(t, "seatrole")
	made := w.make(t)
	_, err := w.seats.AddRight(ctx, w.org, made.GRN, seat.Right{Kind: seat.RightRole, Resource: w.org.String(), Role: string(org.RoleMember)})
	require.NoError(t, err)
	ids := rightIDs(w.rights(t, made.GRN))
	bot := w.fillWith(t, w.askWith(t, made.GRN, ids), ids)
	due, err := w.seats.RolesDue(ctx, bot)
	require.NoError(t, err)
	require.Len(t, due, 1)
	require.NoError(t, w.seats.Remove(ctx, w.org, made.GRN, w.admin, bot))
	taken := false
	require.NoError(t, w.seats.RoleTold(ctx, due[0], true, func(context.Context) error { taken = true; return nil }))
	assert.True(t, taken)
}

// TestBotSeatMail_IsGivenByTheOperationsOfBefore holds that whatever
// fills a seat gives its bot what waited, once.
func TestBotSeatMail_IsGivenByTheOperationsOfBefore(t *testing.T) {
	ctx := t.Context()
	w := newSeatWorld(t, "seatoldmail")
	b, err := w.store.Request(ctx, w.org, w.owner, offer)
	require.NoError(t, err)
	address, err := grn.Parse(b.Seat)
	require.NoError(t, err)
	first, err := w.seats.Leave(ctx, w.org, address, w.sender, "for who comes first")
	require.NoError(t, err)
	_, err = w.store.Approve(ctx, b.GRN, 1)
	require.NoError(t, err)
	bodies := func(bot grn.GRN) []string {
		t.Helper()
		got, err := w.store.Waiting(ctx, bot, listfilter.Filter{})
		require.NoError(t, err)
		out := []string{}
		for _, m := range got {
			out = append(out, m.Body)
		}
		return out
	}
	assert.Equal(t, []string{"for who comes first"}, bodies(b.GRN))
	assert.Zero(t, w.kept(t, address).Waiting.Messages)
	require.ErrorIs(t, w.seats.TakeMailBack(ctx, w.org, address, w.sender, first.ID), seat.ErrMailGiven)

	require.NoError(t, w.store.End(ctx, b.GRN))
	_, err = w.seats.Leave(ctx, w.org, address, w.sender, "for who comes next")
	require.NoError(t, err)
	open, err := w.seats.Get(ctx, w.org, address)
	require.NoError(t, err)
	next := w.fill(t, w.ask(t, open, w.sender), w.sender).Bot
	assert.Equal(t, []string{"for who comes next"}, bodies(next))

	refused, err := w.store.Request(ctx, w.org, w.owner, offer)
	require.NoError(t, err)
	address, err = grn.Parse(refused.Seat)
	require.NoError(t, err)
	_, err = w.seats.Leave(ctx, w.org, address, w.sender, "for nobody")
	require.NoError(t, err)
	require.NoError(t, w.store.End(ctx, refused.GRN))
	told, err := w.store.Replies(ctx, w.sender, listfilter.Filter{})
	require.NoError(t, err)
	require.Len(t, told, 1, "a seat that goes with its application answers what waited")
	assert.Contains(t, told[0].Body, "not delivered")
	assert.NotContains(t, told[0].Body, "It began", "the database, which deletes it, opens nothing")
}

// TestBotSeatMail_OfADeletedSeatIsAnswered holds decision 9: who wrote
// what waited is told that it came to nobody, and for a bot its owner
// while they are in the organization. No bot has mail from a seat, which
// a desktop of before the seats cannot read.
func TestBotSeatMail_OfADeletedSeatIsAnswered(t *testing.T) {
	ctx := t.Context()
	w := newSeatWorld(t, "seatgone")
	made := w.make(t)
	other, err := w.seats.Create(ctx, w.org, w.admin, seat.Draft{Terms: seat.Terms{Name: "Other", Instructions: "x"}})
	require.NoError(t, err)
	writer := w.fill(t, w.ask(t, other, w.owner), w.owner).Bot
	_, err = w.seats.Leave(ctx, w.org, made.GRN, w.sender, "read this")
	require.NoError(t, err)
	_, err = w.seats.Leave(ctx, w.org, made.GRN, writer, "and this")
	require.NoError(t, err)
	_, err = w.seats.Leave(ctx, w.org, made.GRN, grn.New("seatgone", "bot", "own"), "the organization's own bot")
	require.NoError(t, err)
	require.NoError(t, w.seats.Delete(ctx, w.org, made.GRN, w.admin, 1, grn.GRN{}))
	again := w.make(t)
	_, err = w.seats.Leave(ctx, w.org, again.GRN, writer, "its owner is away")
	require.NoError(t, err)
	_, err = w.orgs.SuspendMember(ctx, w.org, w.owner, org.RoleMember)
	require.NoError(t, err)
	require.NoError(t, w.seats.Delete(ctx, w.org, again.GRN, w.admin, 1, grn.GRN{}))
	_, err = w.orgs.ResumeMember(ctx, w.org, w.owner, org.RoleMember)
	require.NoError(t, err)

	told, err := w.store.Replies(ctx, w.sender, listfilter.Filter{})
	require.NoError(t, err)
	require.Len(t, told, 1)
	assert.Equal(t, made.GRN, told[0].Bot)
	assert.Contains(t, told[0].Body, "not delivered")
	assert.Contains(t, told[0].Body, "read this")
	told, err = w.store.Replies(ctx, w.owner, listfilter.Filter{})
	require.NoError(t, err)
	require.Len(t, told, 1, "not while they were suspended")
	assert.Equal(t, made.GRN, told[0].Bot)
	for _, says := range []string{`Your bot "Other"`, "not delivered", "and this"} {
		assert.Contains(t, told[0].Body, says)
	}
	assert.Equal(t, 2, w.count(t, `SELECT count(*) FROM registered_bot_mail WHERE direction = 'out'`), "a bot of the organization has nobody to tell")
	got, err := w.store.Waiting(ctx, writer, listfilter.Filter{})
	require.NoError(t, err)
	assert.Empty(t, got)
	assert.Zero(t, w.count(t, `SELECT count(*) FROM registered_bot_mail WHERE direction = 'in' AND grn_type(from_bot_grn) = 'seat'`))

	require.NoError(t, deleteOrg(ctx, w.orgs, w.org))
	assert.Zero(t, w.count(t, `SELECT count(*) FROM registered_bot_mail`), "it goes with the organization")
}

// TestBotSeatRights_TheNextBotHasNoServiceTwoWays holds that a right of
// a service the bot has by another connection is left out.
func TestBotSeatRights_TheNextBotHasNoServiceTwoWays(t *testing.T) {
	ctx := t.Context()
	w := newSeatWorld(t, "seattwoways")
	w.seats.WithSameService(func(provider string) []string {
		return map[string][]string{"slack": {"slack-app"}, "slack-app": {"slack"}}[provider]
	})
	w.things(t)
	execSQL(t, w.pool, `INSERT INTO connections (org_grn, name, provider, connected_by, status, sealed_access_token)
		VALUES ($1, 'slack2', 'slack-app', $2, 'connected', '\x00')`, w.org.String(), w.admin.String())
	made := w.make(t)
	for _, name := range []string{"slack", "slack2"} {
		_, err := w.seats.AddRight(ctx, w.org, made.GRN, seat.Right{Kind: seat.RightAppConnection, Resource: name})
		require.NoError(t, err)
	}
	ids := rightIDs(w.rights(t, made.GRN))

	bot := w.fillWith(t, w.askWith(t, made.GRN, ids), ids)

	assert.Equal(t, 1, w.count(t, `SELECT count(*) FROM connection_bots WHERE bot_grn = $1`, bot.String()))
}
