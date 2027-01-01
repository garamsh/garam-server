package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/presence"
	presencepg "github.com/garamsh/garam-server/platform/internal/presence/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// TestBotStore_RoundTrip drives a bot through the shape ADR-0012
// decided: garam mints its GRN, an operator is assigned to it, a
// reassignment raises the epoch, and the operator that was replaced
// writes nothing afterwards.
func TestBotStore_RoundTrip(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s := botpg.NewExecutionStore(p)
	orgGRN := grnOf("org", "acme")
	require.NoError(t, orgpg.New(p).WithKeys(keySpace(t, p)).CreateOrg(ctx, org.NewOrganization(orgGRN, "acme")))

	g, err := bot.NewGRN(orgGRN)
	require.NoError(t, err)
	a, err := bot.New(g, orgGRN)
	require.NoError(t, err)
	require.NoError(t, s.Create(ctx, a))

	got, err := s.Get(ctx, g)
	require.NoError(t, err)
	assert.Equal(t, orgGRN, got.Organization)
	assert.Equal(t, bot.ProvisioningStatePending, got.ProvisioningState)
	assert.Equal(t, bot.RuntimeStateUnknown, got.RuntimeState)
	// The stamps read back are the ones New set, to the microsecond
	// Postgres keeps them at.
	assert.WithinDuration(t, a.CreatedAt, got.CreatedAt, time.Microsecond)
	assert.WithinDuration(t, a.UpdatedAt, got.UpdatedAt, time.Microsecond)

	_, err = s.Get(ctx, grnOf("bot", "missing"))
	assert.ErrorIs(t, err, bot.ErrBotNotFound)

	// Assignment is a relation, so an unassigned bot is a stored
	// bot with no operator.
	_, err = s.GetAssignment(ctx, g)
	assert.ErrorIs(t, err, bot.ErrAssignmentNotFound)

	// A bot with no assignment has no current epoch, so every report
	// the operator makes about it is stale; the bot's own is a write
	// the execution fence refuses first, since nothing activated it.
	_, err = s.ReportProvisioningState(ctx, g, 1, bot.ProvisioningStateReady)
	assert.ErrorIs(t, err, bot.ErrStaleEpoch)
	_, err = s.ReportRuntimeState(ctx, g, 1, bot.RuntimeStateConnected, tokenless(g))
	assert.ErrorIs(t, err, bot.ErrExecutionTokenRequired)

	first := grnOf(bot.ServiceTypeOperator, "one")
	assigned, err := s.Assign(ctx, g, first)
	require.NoError(t, err)
	assert.Equal(t, first, assigned.Assignee)
	assert.Equal(t, 1, assigned.Epoch)
	assert.True(t, assigned.CreatedAt.After(a.CreatedAt), "the assignment is stamped when it is written, after the bot it binds")

	// The operator reports the pod; the bot reports itself. Neither
	// report moves the other's state.
	provisioned, err := s.ReportProvisioningState(ctx, g, assigned.Epoch, bot.ProvisioningStateReady)
	require.NoError(t, err)
	assert.Equal(t, bot.ProvisioningStateReady, provisioned.ProvisioningState)
	assert.Equal(t, bot.RuntimeStateUnknown, provisioned.RuntimeState)
	// A report moves the update stamp and leaves the create stamp, so
	// each is read from its own column.
	assert.WithinDuration(t, a.CreatedAt, provisioned.CreatedAt, time.Microsecond)
	assert.True(t, provisioned.UpdatedAt.After(a.UpdatedAt), "a report moves the update stamp")

	firstFence, firstActivation := activatedFence(t, p, g, first, "r1", 1, nil)
	running, err := s.ReportRuntimeState(ctx, g, assigned.Epoch, bot.RuntimeStateConnected, firstFence)
	require.NoError(t, err)
	assert.Equal(t, bot.RuntimeStateConnected, running.RuntimeState)
	assert.Equal(t, bot.ProvisioningStateReady, running.ProvisioningState)

	second := grnOf(bot.ServiceTypeOperator, "two")
	reassigned, err := s.Assign(ctx, g, second)
	require.NoError(t, err)
	assert.Equal(t, second, reassigned.Assignee)
	assert.Equal(t, 2, reassigned.Epoch, "a reassignment raises the epoch")
	// A reassignment writes onto the row the first one left, so the
	// create stamp is still the first one's.
	assert.Equal(t, assigned.CreatedAt, reassigned.CreatedAt)
	assert.True(t, reassigned.UpdatedAt.After(assigned.UpdatedAt), "and moves the update stamp")

	stored, err := s.GetAssignment(ctx, g)
	require.NoError(t, err)
	assert.Equal(t, second, stored.Assignee)
	assert.Equal(t, 2, stored.Epoch)

	// A pod left running by the replaced operator still holds epoch 1.
	// The new assignee activates the bot, so the epoch alone is what
	// refuses it.
	secondFence, _ := activatedFence(t, p, g, second, "r2", 2, &firstActivation)
	_, err = s.ReportProvisioningState(ctx, g, assigned.Epoch, bot.ProvisioningStateFailed)
	assert.ErrorIs(t, err, bot.ErrStaleEpoch)
	_, err = s.ReportRuntimeState(ctx, g, assigned.Epoch, bot.RuntimeStateDisconnected, secondFence)
	assert.ErrorIs(t, err, bot.ErrStaleEpoch)

	// An epoch too wide for the column shares its low 32 bits with the
	// live one and is stale all the same.
	_, err = s.ReportRuntimeState(ctx, g, stored.Epoch+1<<32, bot.RuntimeStateDisconnected, secondFence)
	assert.ErrorIs(t, err, bot.ErrStaleEpoch)

	after, err := s.Get(ctx, g)
	require.NoError(t, err)
	assert.Equal(t, bot.ProvisioningStateReady, after.ProvisioningState, "the fenced write left the row alone")
	assert.Equal(t, bot.RuntimeStateConnected, after.RuntimeState)

	// The current epoch still writes.
	current, err := s.ReportRuntimeState(ctx, g, stored.Epoch, bot.RuntimeStateDisconnected, secondFence)
	require.NoError(t, err)
	assert.Equal(t, bot.RuntimeStateDisconnected, current.RuntimeState)

	_, err = s.ReportRuntimeState(ctx, grnOf("bot", "missing"), 1, bot.RuntimeStateConnected, tokenless(grnOf("bot", "missing")))
	assert.ErrorIs(t, err, bot.ErrBotNotFound)

	// A bot belongs to its org and disappears with it, assignment
	// included.
	require.NoError(t, deleteOrg(ctx, orgpg.New(p).WithKeys(keySpace(t, p)), orgGRN))
	_, err = s.Get(ctx, g)
	assert.ErrorIs(t, err, bot.ErrBotNotFound)
	var assignments int
	require.NoError(t, p.QueryRow(ctx, `SELECT count(*) FROM bot_assignments`).Scan(&assignments))
	assert.Zero(t, assignments)
}

// TestBotStore_ListsTheOrgsOwnBots covers what the browser read
// path is served from: an organization's bots and the assignments
// holding them, each ordered and each scoped to that organization.
// Every state moves before the read, so a list that answered from the
// wrong column or the wrong row is visible.
func TestBotStore_ListsTheOrgsOwnBots(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s := botpg.NewExecutionStore(p)
	orgs := orgpg.New(p).WithKeys(keySpace(t, p))
	acme, globex := orgRootGRN("acme"), orgRootGRN("globex")
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(acme, "acme")))
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(globex, "globex")))

	held := seedBot(t, s, acme)
	loose := seedBot(t, s, acme)
	elsewhere := seedBot(t, s, globex)

	operator := scopedGRN(acme.Identifier, bot.ServiceTypeOperator, "field-one")
	assigned, err := s.Assign(ctx, held, operator)
	require.NoError(t, err)
	_, err = s.ReportProvisioningState(ctx, held, assigned.Epoch, bot.ProvisioningStateReady)
	require.NoError(t, err)
	heldFence, _ := activatedFence(t, p, held, operator, "r1", 1, nil)
	_, err = s.ReportRuntimeState(ctx, held, assigned.Epoch, bot.RuntimeStateConnected, heldFence)
	require.NoError(t, err)
	_, err = s.Assign(ctx, elsewhere, scopedGRN(globex.Identifier, bot.ServiceTypeOperator, "field-two"))
	require.NoError(t, err)

	listed, err := s.ListByOrg(ctx, acme, listfilter.Filter{})
	require.NoError(t, err)
	require.Len(t, listed, 2, "the org's own bots and no other org's")
	assert.ElementsMatch(t, []grn.GRN{held, loose}, []grn.GRN{listed[0].GRN, listed[1].GRN})
	assert.Less(t, listed[0].GRN.String(), listed[1].GRN.String(), "ordered by GRN")

	page, err := s.ListByOrg(ctx, acme, listfilter.Filter{Limit: 1})
	require.NoError(t, err)
	assert.Equal(t, []grn.GRN{listed[0].GRN}, []grn.GRN{page[0].GRN}, "the limit takes the first page and stops")
	require.Len(t, page, 1)

	walked := pagesOf(t, 1, func(f listfilter.Filter) ([]*bot.Bot, error) { return s.ListByOrg(ctx, acme, f) },
		func(a *bot.Bot) listfilter.Cursor { return listfilter.Cursor{ID: a.GRN.String()} })
	require.Len(t, walked, 2, "a page at a time, each bot once and none skipped")
	assert.Equal(t, []grn.GRN{listed[0].GRN, listed[1].GRN}, []grn.GRN{walked[0].GRN, walked[1].GRN})

	byGRN := map[grn.GRN]*bot.Bot{}
	for _, a := range listed {
		byGRN[a.GRN] = a
	}
	// Each reported state comes back in its own field, and the bot
	// nobody reported on keeps the initial pair.
	assert.Equal(t, bot.ProvisioningStateReady, byGRN[held].ProvisioningState)
	assert.Equal(t, bot.RuntimeStateConnected, byGRN[held].RuntimeState)
	assert.Equal(t, bot.ProvisioningStatePending, byGRN[loose].ProvisioningState)
	assert.Equal(t, bot.RuntimeStateUnknown, byGRN[loose].RuntimeState)

	// An unassigned bot contributes no assignment, so the list is not
	// one per bot.
	assignments, err := s.ListAssignmentsByOrg(ctx, acme)
	require.NoError(t, err)
	require.Len(t, assignments, 1)
	assert.Equal(t, held, assignments[0].Bot)
	assert.Equal(t, operator, assignments[0].Assignee)
	assert.Equal(t, 1, assignments[0].Epoch)

	// The other org holds its own bot and its own assignment, so the
	// scoping refuses a pairing rather than every pairing.
	listed, err = s.ListByOrg(ctx, globex, listfilter.Filter{})
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, elsewhere, listed[0].GRN)
	assignments, err = s.ListAssignmentsByOrg(ctx, globex)
	require.NoError(t, err)
	require.Len(t, assignments, 1)
	assert.Equal(t, elsewhere, assignments[0].Bot)

	// An org that holds none reads as empty rather than as everyone's.
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(orgRootGRN("initech"), "initech")))
	listed, err = s.ListByOrg(ctx, orgRootGRN("initech"), listfilter.Filter{})
	require.NoError(t, err)
	assert.Empty(t, listed)
	assignments, err = s.ListAssignmentsByOrg(ctx, orgRootGRN("initech"))
	require.NoError(t, err)
	assert.Empty(t, assignments)
}

// TestBot_GRNNamesABotOfItsOrg covers the schema's copy of the
// ownership rule the bot domain enforces: a row whose GRN names
// another organization, or names something that is not a bot, is
// refused even by a statement that never passes through the domain. A
// row the database accepted and the domain refused to read would be
// neither writable nor readable.
func TestBot_GRNNamesABotOfItsOrg(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s := botpg.NewExecutionStore(p)
	orgGRN := grnOf("org", "acme")
	require.NoError(t, orgpg.New(p).WithKeys(keySpace(t, p)).CreateOrg(ctx, org.NewOrganization(orgGRN, "acme")))

	g, err := bot.NewGRN(orgGRN)
	require.NoError(t, err)
	a, err := bot.New(g, orgGRN)
	require.NoError(t, err)
	require.NoError(t, s.Create(ctx, a))

	// bot.New refuses both pairings, so only a direct statement reaches
	// the constraint. Both cases name the same rule — the GRN names a
	// bot, and it names one of this row's org — and naming it is what
	// says that rule refused the row rather than a column check or the
	// org foreign key.
	rejected := []struct {
		name string
		grn  grn.GRN
	}{
		{"another org's bot", scopedGRN("globex", bot.ServiceType, "deadbeef")},
		{"an identity that is not a bot", grnOf("user", "ada")},
	}
	for _, tt := range rejected {
		t.Run(tt.name, func(t *testing.T) {
			_, err := p.Exec(ctx, `INSERT INTO bots (grn, org_grn, provisioning_state, runtime_state, created_at, updated_at)
				VALUES ($1, $2, 'pending', 'unknown', now(), now())`, tt.grn.String(), orgGRN.String())
			var refused *pgconn.PgError
			require.ErrorAs(t, err, &refused, "the row was not refused by Postgres")
			assert.Equal(t, "bots_grn_ownership", refused.ConstraintName)
		})
	}
}

// TestBotAssignment_StaysInsideItsOrg covers the schema's rules for an
// assignment (ADR-0015): the GRN it carries names an operator, and that
// operator belongs to the bot's org. An operator is addressed as a
// bot is (ADR-0012), so a root-owned one has no place here and is not
// admitted the way a policy attachment admits a root-owned subject.
func TestBotAssignment_StaysInsideItsOrg(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s := botpg.NewExecutionStore(p)
	orgGRN := grnOf("org", "acme")
	require.NoError(t, orgpg.New(p).WithKeys(keySpace(t, p)).CreateOrg(ctx, org.NewOrganization(orgGRN, "acme")))

	g, err := bot.NewGRN(orgGRN)
	require.NoError(t, err)
	a, err := bot.New(g, orgGRN)
	require.NoError(t, err)
	require.NoError(t, s.Create(ctx, a))

	rejected := []struct {
		name     string
		operator grn.GRN
	}{
		{"another org's operator", scopedGRN("globex", bot.ServiceTypeOperator, "one")},
		{"a root-owned operator", grn.New(grn.RootOwner, bot.ServiceTypeOperator, "one")},
		{"an identity that is not an operator", grnOf("user", "ada")},
	}
	for _, tt := range rejected {
		t.Run(tt.name, func(t *testing.T) {
			_, err := s.Assign(ctx, g, tt.operator)
			assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument))
			_, err = s.GetAssignment(ctx, g)
			assert.ErrorIs(t, err, bot.ErrAssignmentNotFound, "the rejected assignment was not stored")
		})
	}

	// The operator of the bot's own org is assigned, so the rules
	// reject a pairing rather than every pairing.
	operator := grnOf(bot.ServiceTypeOperator, "one")
	assigned, err := s.Assign(ctx, g, operator)
	require.NoError(t, err)
	assert.Equal(t, operator, assigned.Assignee)

	// A reassignment writes onto the row the bot already has, and it
	// leaves the org the same way an assignment does.
	_, err = s.Assign(ctx, g, scopedGRN("globex", bot.ServiceTypeOperator, "two"))
	assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument))
	stored, err := s.GetAssignment(ctx, g)
	require.NoError(t, err)
	assert.Equal(t, operator, stored.Assignee, "the rejected reassignment left the row alone")
	assert.Equal(t, 1, stored.Epoch)
}

// TestBotStore_ReportsPresenceUnderTheFenceAndTheFloor covers the
// bot's own presence write: it lands in the bot's organization at
// the current epoch, a stale epoch writes nothing, and a repeat under
// the write floor changes nothing.
func TestBotStore_ReportsPresenceUnderTheFenceAndTheFloor(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s := botpg.NewExecutionStore(p)
	acme := orgRootGRN("acme")
	require.NoError(t, orgpg.New(p).WithKeys(keySpace(t, p)).CreateOrg(ctx, org.NewOrganization(acme, "acme")))
	held := seedBot(t, s, acme)
	operator := scopedGRN(acme.Identifier, bot.ServiceTypeOperator, "field-one")
	assigned, err := s.Assign(ctx, held, operator)
	require.NoError(t, err)
	fence, _ := activatedFence(t, p, held, operator, "r1", 1, nil)

	read := func() (string, time.Time) {
		var status string
		var heard time.Time
		require.NoError(t, p.QueryRow(ctx,
			`SELECT s.status, r.heard_at FROM presence_states s JOIN presence_runners r USING (runner)
			 WHERE s.org_grn = $1 AND s.participant_grn = $2`,
			acme.String(), held.String()).Scan(&status, &heard))
		return status, heard
	}

	require.NoError(t, s.ReportPresence(ctx, held, assigned.Epoch, presence.Doing{Status: presence.Online}, fence))
	status, heard := read()
	assert.Equal(t, "online", status)

	require.NoError(t, s.ReportPresence(ctx, held, assigned.Epoch, presence.Doing{Status: presence.Online}, fence))
	status, again := read()
	assert.Equal(t, "online", status)
	assert.True(t, again.Equal(heard), "a repeat under the floor moved the stamp")

	require.NoError(t, s.ReportPresence(ctx, held, assigned.Epoch, presence.Doing{Status: presence.AtWork}, fence))
	status, _ = read()
	assert.Equal(t, "working", status, "a change is kept however soon it comes")

	assert.ErrorIs(t, s.ReportPresence(ctx, held, assigned.Epoch+1, presence.Doing{Status: presence.Away}, fence), bot.ErrStaleEpoch)
	assert.ErrorIs(t, s.ReportPresence(ctx, grnOf("bot", "missing"), 1, presence.Doing{Status: presence.Away}, tokenless(grnOf("bot", "missing"))), bot.ErrBotNotFound)

	// A bot whose work is taken over is at work no longer.
	atWork := func() {
		_, err := p.Exec(ctx, `UPDATE presence_states SET status = 'working' WHERE participant_grn = $1`, held.String())
		require.NoError(t, err)
	}
	atWork()
	// No report says that the work ended, so the database announces it.
	feed := presencepg.NewFeed(p)
	changed, stop := feed.Follow(acme)
	defer stop()
	listening, end := context.WithCancel(ctx)
	stopped := make(chan error, 1)
	go func() { stopped <- feed.Receive(listening) }()
	defer func() { end(); <-stopped }()
	told := func(what string) {
		select {
		case <-changed:
		case <-time.After(5 * time.Second):
			require.FailNow(t, "not told of "+what)
		}
	}
	told("the feed listening")
	_, err = p.Exec(ctx, `UPDATE bot_executions SET lineage = gen_random_uuid() WHERE bot_grn = $1`, held.String())
	require.NoError(t, err)
	told("a replaced bot")
	status, _ = read()
	assert.Equal(t, "online", status, "a new lineage")
	atWork()
	_, err = s.Assign(ctx, held, operator)
	require.NoError(t, err)
	status, _ = read()
	assert.Equal(t, "online", status, "a new epoch")
}

// TestBotStore_RefusesAPresenceReportWhoseTokenIsNotTheCurrentOne
// holds that the report is admitted by the activation's token and by
// nothing else: no token, a token garam never issued and a token an
// activation has replaced each write nothing.
func TestBotStore_RefusesAPresenceReportWhoseTokenIsNotTheCurrentOne(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s := botpg.NewExecutionStore(p)
	acme := orgRootGRN("acme")
	require.NoError(t, orgpg.New(p).WithKeys(keySpace(t, p)).CreateOrg(ctx, org.NewOrganization(acme, "acme")))
	held := seedBot(t, s, acme)
	operator := scopedGRN(acme.Identifier, bot.ServiceTypeOperator, "field-one")
	assigned, err := s.Assign(ctx, held, operator)
	require.NoError(t, err)
	fence, first := activatedFence(t, p, held, operator, "r1", 1, nil)

	stranger, err := bot.NewToken()
	require.NoError(t, err)
	refused := map[string]struct {
		fence bot.Fencing
		err   error
	}{
		"no token":                   {bot.Fencing{Bot: held, Credential: fence.Credential}, bot.ErrExecutionTokenRequired},
		"a token garam never issued": {fencing(held, &stranger, fence.Credential), bot.ErrExecutionTokenStale},
	}
	replaced, _ := activatedFence(t, p, held, operator, "r2", 2, &first)
	refused["a token a later activation replaced"] = struct {
		fence bot.Fencing
		err   error
	}{fence, bot.ErrExecutionTokenStale}
	for name, tt := range refused {
		t.Run(name, func(t *testing.T) {
			assert.ErrorIs(t, s.ReportPresence(ctx, held, assigned.Epoch, presence.Doing{Status: presence.Online}, tt.fence), tt.err)
		})
	}

	var rows int
	require.NoError(t, p.QueryRow(ctx, `SELECT count(*) FROM presence_states WHERE participant_grn = $1`, held.String()).Scan(&rows))
	assert.Zero(t, rows, "a refused report was recorded")

	require.NoError(t, s.ReportPresence(ctx, held, assigned.Epoch, presence.Doing{Status: presence.Online}, replaced), "control: the current token reports")
}
