package integration_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

const (
	raceTeam  = "grn:acme/iam/group/race"
	raceOther = outboxUser2
)

// restrict shares a page only to those listed, with the principals
// given to manage it.
func (f *accessFeed) restrict(id string, managers ...string) {
	f.t.Helper()
	shares := make([]document.ShareDraft, len(managers))
	for i, m := range managers {
		shares[i] = document.ShareDraft{Recipient: m, Role: document.RoleManage}
	}
	listed := true
	_, err := f.store.SetShares(context.Background(), f.org, managers[0], id, shares, &listed)
	require.NoError(f.t, err)
}

// waiting waits until a backend of the case's database waits on a lock.
func (f *accessFeed) waiting() {
	f.t.Helper()
	require.Eventually(f.t, func() bool {
		return countRows(f.t, f.pool, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`) > 0
	}, 10*time.Second, 5*time.Millisecond, "the second write waits for the first")
}

// TestCoworkAccess_ATeamAndAMemberLeavingTogetherLeaveAManager holds
// cowork.no_manager where a restricted page's two managers, a team and a
// person, are deleted at once: whichever is second sees the first gone,
// so the page always keeps a person who manages it, by name or through
// the team.
func TestCoworkAccess_ATeamAndAMemberLeavingTogetherLeaveAManager(t *testing.T) {
	ctx := context.Background()
	f := newAccessFeed(t)
	p := f.pool
	orgs := orgpg.New(p).WithKeys(keySpace(f.t, p))
	execSQL(t, p, `UPDATE org_members SET role = 'owner' WHERE user_grn = $1`, outboxUser)
	execSQL(t, p, `INSERT INTO users (grn, nickname, created_at, updated_at) VALUES ($1, 'kim', now(), now())`, raceOther)
	team, err := grn.Parse(raceTeam)
	require.NoError(t, err)
	page := f.page("Plans", "")
	seed := func() {
		execSQL(t, p, `INSERT INTO org_members (org_grn, user_grn, role, created_at) VALUES ($1, $2, 'member', now())`, outboxOrg, raceOther)
		execSQL(t, p, `INSERT INTO groups (grn, org_grn, name, created_at, updated_at) VALUES ($1, $2, 'race', now(), now()) ON CONFLICT DO NOTHING`, raceTeam, outboxOrg)
		execSQL(t, p, `INSERT INTO group_members (group_grn, member_grn) VALUES ($1, $2) ON CONFLICT DO NOTHING`, raceTeam, outboxUser)
		f.restrict(page.ID, raceOther, raceTeam)
	}
	managed := func() int {
		return countRows(t, p, `SELECT count(*) FROM cowork_shares s
			WHERE s.node_id = '`+page.ID+`' AND s.role = 'manage'
			  AND (EXISTS (SELECT 1 FROM org_members m WHERE m.user_grn = s.recipient_grn)
			       OR EXISTS (SELECT 1 FROM group_members g JOIN org_members m ON m.user_grn = g.member_grn
			                  WHERE g.group_grn = s.recipient_grn))`)
	}

	// The member's removal is held open, so the team's deletion is
	// decided only once the member is gone.
	seed()
	leaving, err := p.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = leaving.Rollback(ctx) }()
	_, err = leaving.Exec(ctx, `DELETE FROM org_members WHERE user_grn = $1`, raceOther)
	require.NoError(t, err)
	deleted := make(chan error, 1)
	go func() { deleted <- orgs.DeleteGroup(ctx, team) }()
	f.waiting()
	require.NoError(t, leaving.Commit(ctx))
	require.ErrorIs(t, <-deleted, org.ErrGroupManagesPage, "the team is by then the only manager")
	assert.Equal(t, 1, managed())

	// Neither held: whichever order the two take, a manager is left.
	for range 20 {
		seed()
		var wg sync.WaitGroup
		wg.Go(func() { _, _ = p.Exec(ctx, `DELETE FROM org_members WHERE user_grn = $1`, raceOther) })
		wg.Go(func() { _ = orgs.DeleteGroup(ctx, team) })
		wg.Wait()
		require.Zero(t, countRows(t, p, `SELECT count(*) FROM org_members WHERE user_grn = '`+raceOther+`'`), "the member left")
		require.Positive(t, managed(), "a restricted page is left with nobody to manage it")
	}
}

// TestCoworkAccess_ADeleteTakesOnlyTheSubtreeItWasAskedAbout holds that
// a page restricted after the caller was asked about the pages under the
// one they delete refuses the delete, in the trash and for good, also
// where the restriction commits while the delete waits for it.
func TestCoworkAccess_ADeleteTakesOnlyTheSubtreeItWasAskedAbout(t *testing.T) {
	ctx := context.Background()
	f := newAccessFeed(t)
	top := f.page("Plans", "")
	mid := f.page("Quarter", top.ID)
	low := f.page("Budget", mid.ID)
	later := f.page("Hiring", mid.ID)

	checked, err := f.store.ListedUnder(ctx, f.org, top.ID)
	require.NoError(t, err)
	require.Empty(t, checked)
	f.restrict(low.ID, f.owner)
	_, err = f.store.TrashNode(ctx, f.org, f.owner, top.ID, checked)
	require.ErrorIs(t, err, document.ErrSubtreeChanged)
	kept, err := f.store.Node(ctx, f.org, low.ID)
	require.NoError(t, err)
	assert.Nil(t, kept.TrashedAt, "nothing is trashed")

	// The restriction of a page two levels down is open when the delete
	// starts, and commits while the delete waits.
	checked, err = f.store.ListedUnder(ctx, f.org, top.ID)
	require.NoError(t, err)
	require.Equal(t, []string{low.ID}, checked)
	during := func(remove func() error) error {
		restricting, err := f.pool.Begin(ctx)
		require.NoError(t, err)
		defer func() { _ = restricting.Rollback(ctx) }()
		_, err = restricting.Exec(ctx, `UPDATE cowork_nodes SET listed_only = true WHERE id = $1`, later.ID)
		require.NoError(t, err)
		removed := make(chan error, 1)
		go func() { removed <- remove() }()
		f.waiting()
		require.NoError(t, restricting.Commit(ctx))
		return <-removed
	}
	require.ErrorIs(t, during(func() error {
		_, err := f.store.TrashNode(ctx, f.org, f.owner, top.ID, checked)
		return err
	}), document.ErrSubtreeChanged)

	execSQL(t, f.pool, `UPDATE cowork_nodes SET listed_only = false WHERE id = $1`, later.ID)
	_, err = f.store.TrashNode(ctx, f.org, f.owner, top.ID, checked)
	require.NoError(t, err, "control: the set asked about is the set deleted")
	require.ErrorIs(t, during(func() error {
		return f.store.PurgeNode(ctx, f.org, f.owner, top.ID, true, checked)
	}), document.ErrSubtreeChanged)
	_, err = f.store.Node(ctx, f.org, low.ID)
	require.NoError(t, err, "nothing is purged")
	checked, err = f.store.ListedUnder(ctx, f.org, top.ID)
	require.NoError(t, err)
	require.NoError(t, f.store.PurgeNode(ctx, f.org, f.owner, top.ID, true, checked))
	_, err = f.store.Node(ctx, f.org, low.ID)
	assert.ErrorIs(t, err, document.ErrUnknownNode)
}

const (
	raceProject = "grn:acme/iam/project/race"
	raceBot     = "grn:acme/iam/bot/reg-race"
)

// raceMember puts raceOther and the bot they own in the organization, a
// team and a project of it, where they are not.
func (f *accessFeed) raceMember() {
	f.t.Helper()
	execSQL(f.t, f.pool, `INSERT INTO users (grn, nickname, created_at, updated_at) VALUES ($1, 'kim', now(), now()) ON CONFLICT DO NOTHING`, raceOther)
	execSQL(f.t, f.pool, `INSERT INTO org_members (org_grn, user_grn, role, created_at) VALUES ($1, $2, 'member', now())
		ON CONFLICT (org_grn, user_grn) DO UPDATE SET suspended_at = NULL`, outboxOrg, raceOther)
	// The bot a round before ended or deleted comes back under its
	// identifier, which no write of garam's gives a second bot.
	execSQL(f.t, f.pool, `DELETE FROM registered_bots WHERE grn = $1 AND state = 'ended'`, raceBot)
	execSQL(f.t, f.pool, `DELETE FROM bot_seats WHERE grn = replace($1, '/iam/bot/reg-', '/iam/seat/') AND bot_grn IS NULL`, raceBot)
	execSQL(f.t, f.pool, `DELETE FROM bot_memory_owners o WHERE bot_grn = $1 AND NOT EXISTS (SELECT 1 FROM registered_bots b WHERE b.grn = o.bot_grn)`, raceBot)
	execSQL(f.t, f.pool, `DELETE FROM bot_identifiers i WHERE grn = $1 AND NOT EXISTS (SELECT 1 FROM registered_bots b WHERE b.grn = i.grn)`, raceBot)
	execSQL(f.t, f.pool, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version)
		VALUES ($1, $2, $3, 'race', 'active', 'on_this_pc', 'Makes.', 1) ON CONFLICT DO NOTHING`, raceBot, outboxOrg, raceOther)
	execSQL(f.t, f.pool, `INSERT INTO groups (grn, org_grn, name, created_at, updated_at) VALUES ($1, $2, 'race', now(), now()) ON CONFLICT DO NOTHING`, raceTeam, outboxOrg)
	execSQL(f.t, f.pool, `INSERT INTO projects (grn, org_grn, name, created_at, updated_at) VALUES ($1, $2, 'race', now(), now()) ON CONFLICT DO NOTHING`, raceProject, outboxOrg)
	for _, member := range []string{raceOther, raceBot} {
		execSQL(f.t, f.pool, `INSERT INTO group_members (group_grn, member_grn) VALUES ($1, $2) ON CONFLICT DO NOTHING`, raceTeam, member)
		execSQL(f.t, f.pool, `INSERT INTO project_members (project_grn, member_grn) VALUES ($1, $2) ON CONFLICT DO NOTHING`, raceProject, member)
	}
}

// memberChanges is every way a member, a team or a project changes that
// marks people and their bots for the policy feed, as a page's list does.
func (f *accessFeed) memberChanges() map[string]func(ctx context.Context) error {
	f.t.Helper()
	named := func(raw string) grn.GRN {
		g, err := grn.Parse(raw)
		require.NoError(f.t, err)
		return g
	}
	who, team, project := named(raceOther), named(raceTeam), named(raceProject)
	orgs := orgpg.New(f.pool).WithKeys(keySpace(f.t, f.pool))
	return map[string]func(ctx context.Context) error{
		"out of the organization": func(ctx context.Context) error { return orgs.RemoveMember(ctx, f.org, who, "") },
		"suspended": func(ctx context.Context) error {
			_, err := orgs.SuspendMember(ctx, f.org, who, "")
			return err
		},
		"deleted":             func(ctx context.Context) error { return userpg.New(f.pool).Delete(ctx, who) },
		"out of a team":       func(ctx context.Context) error { return orgs.RemoveGroupMember(ctx, team, who) },
		"into a team":         func(ctx context.Context) error { return orgs.AddGroupMember(ctx, team, who) },
		"out of a project":    func(ctx context.Context) error { return orgs.RemoveProjectMember(ctx, project, who) },
		"into a project":      func(ctx context.Context) error { return orgs.AddProjectMember(ctx, project, who) },
		"the team deleted":    func(ctx context.Context) error { return orgs.DeleteGroup(ctx, team) },
		"the project deleted": func(ctx context.Context) error { return orgs.DeleteProject(ctx, project) },
		"the whole deleted":   func(ctx context.Context) error { return deleteOrg(ctx, orgs, f.org) },
	}
}

// TestCoworkAccess_AMemberChangeTakesThePagesLockBeforeARow holds the
// order that keeps a change of a member and a page's list out of a
// deadlock: while a list holds the lock on the pages, the change waits
// with no row of the policy feed taken, so the list marks whom it names.
func TestCoworkAccess_AMemberChangeTakesThePagesLockBeforeARow(t *testing.T) {
	for name := range (&accessFeed{t: t}).memberChanges() {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			f := newAccessFeed(t)
			execSQL(t, f.pool, `UPDATE org_members SET role = 'owner' WHERE user_grn = $1`, f.owner)
			f.raceMember()
			switch name {
			case "into a team":
				execSQL(t, f.pool, `DELETE FROM group_members WHERE member_grn = $1`, raceOther)
			case "into a project":
				execSQL(t, f.pool, `DELETE FROM project_members WHERE member_grn = $1`, raceOther)
			}
			held, err := f.pool.Begin(ctx)
			require.NoError(t, err)
			defer func() { _ = held.Rollback(ctx) }()
			_, err = held.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, f.org.String())
			require.NoError(t, err)
			done := make(chan error, 1)
			go func() { done <- f.memberChanges()[name](ctx) }()
			f.waiting()
			_, err = held.Exec(ctx, `SELECT policy_outbox_mark(t, i) FROM (VALUES ('Iam::Bot', $1::text), ('Iam::User', $2),
				('Iam::Team', $3), ('Iam::Org', $4)) v (t, i)`, raceBot, raceOther, raceTeam, outboxOrg)
			require.NoError(t, err, "the list marks whom it names")
			require.NoError(t, held.Commit(ctx))
			require.NoError(t, <-done)
		})
	}
}

// TestCoworkAccess_AMemberChangeAndAShareDoNotWaitForEachOther runs the
// two at once through their stores, many times over, as they meet by
// chance: neither is refused for a deadlock.
func TestCoworkAccess_AMemberChangeAndAShareDoNotWaitForEachOther(t *testing.T) {
	const rounds = 40
	for name := range (&accessFeed{t: t}).memberChanges() {
		if name == "into a team" || name == "into a project" || name == "the whole deleted" {
			continue
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			f := newAccessFeed(t)
			change := f.memberChanges()[name]
			execSQL(t, f.pool, `UPDATE org_members SET role = 'owner' WHERE user_grn = $1`, f.owner)
			page := f.page("Plans", "")
			shares := []document.ShareDraft{
				{Recipient: f.owner, Role: document.RoleManage}, {Recipient: raceBot, Role: document.RoleView},
				{Recipient: raceTeam, Role: document.RoleView}, {Recipient: raceOther, Role: document.RoleView},
			}
			for range rounds {
				f.raceMember()
				var changed, shared error
				var both sync.WaitGroup
				both.Go(func() { changed = change(ctx) })
				both.Go(func() { _, shared = f.store.SetShares(ctx, f.org, f.owner, page.ID, shares, nil) })
				both.Wait()
				require.NoError(t, changed)
				if shared != nil {
					require.ErrorIs(t, shared, document.ErrRecipient, "who is gone by then is nobody to share with")
				}
				_, err := f.store.SetShares(ctx, f.org, f.owner, page.ID, shares[:1], nil)
				require.NoError(t, err)
			}
		})
	}
}
