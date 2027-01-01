package integration_test

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/mail"
	mailpg "github.com/garamsh/garam-server/platform/internal/mail/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/orgfence"
	orgfencepg "github.com/garamsh/garam-server/platform/internal/orgfence/postgres"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	policyfeedpg "github.com/garamsh/garam-server/platform/internal/policyfeed/postgres"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/sealedtext"
	"github.com/garamsh/garam-server/platform/internal/teammail"
	teammailpg "github.com/garamsh/garam-server/platform/internal/teammail/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// counted reads one of the numbers the fence counts.
func (w *fencedOrg) counted(t *testing.T, name string) float64 {
	t.Helper()
	families, err := w.metrics.Gather()
	require.NoError(t, err)
	for _, f := range families {
		if f.GetName() == name {
			return f.GetMetric()[0].GetCounter().GetValue()
		}
	}
	t.Fatalf("%s is not counted", name)
	return 0
}

// aged makes every settled mark older than any request compares with.
func (w *fencedOrg) aged(t *testing.T) {
	t.Helper()
	execSQL(t, w.pool, `UPDATE org_marks SET settled_at = settled_at - interval '2 minutes' WHERE settled_at IS NOT NULL`)
}

// While the policy service takes its time, whoever is put in a team is
// put there at once, though the pass forgot their earlier mark.
func TestOrgFence_NobodyWaitsForAPassThatIsSlow(t *testing.T) {
	ctx := context.Background()
	w := newFencedOrg(t)
	require.NoError(t, w.store.AddGroupMember(ctx, w.team, w.apart))
	require.NoError(t, w.store.RemoveGroupMember(ctx, w.team, w.apart))
	w.carry(t)
	w.aged(t)
	_, err := w.store.SetMemberRole(ctx, w.org, w.member, org.RoleAdmin, "")
	require.NoError(t, err)

	reached := false
	_, err = policyfeedpg.NewStore(w.pool).Deliver(ctx, policyfeed.BatchLimit, changing{carries{}, func() {
		reached = true
		at, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		assert.NoError(t, w.store.AddGroupMember(at, w.team, w.apart), "it waited for the policy service")
	}})
	require.NoError(t, err)
	require.True(t, reached)
}

// A pass does not wait for a request that holds an old mark either, and
// takes it the next time.
func TestOrgFence_APassLeavesAMarkSomebodyHolds(t *testing.T) {
	ctx := context.Background()
	w := newFencedOrg(t)
	require.NoError(t, w.store.AddGroupMember(ctx, w.team, w.apart))
	w.carry(t)
	w.aged(t)
	tx, err := w.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `SELECT 1 FROM org_marks FOR UPDATE`)
	require.NoError(t, err)

	at, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_, err = policyfeedpg.NewStore(w.pool).Deliver(at, policyfeed.BatchLimit, carries{})
	require.NoError(t, err)
	assert.NotEmpty(t, w.orgMarks(t))
	require.NoError(t, tx.Rollback(ctx))
	w.carry(t)
	assert.Empty(t, w.orgMarks(t))
}

// A server of before takes a mark out of policy_outbox, or sets it
// aside, and leaves its row in org_marks. A pass settles that, and not
// one that is still on its way.
func TestOrgFence_AMarkAnEarlierServerCarriedIsForgotten(t *testing.T) {
	ctx := context.Background()
	w := newFencedOrg(t)
	for _, g := range []grn.GRN{w.member, w.apart, w.admin} {
		_, err := w.store.SetMemberRole(ctx, w.org, g, org.RoleOwner, "")
		require.NoError(t, err)
	}
	link := func(g grn.GRN) string { return "Iam::RoleLink " + w.org.String() + " " + g.String() }
	execSQL(t, w.pool, `DELETE FROM policy_outbox WHERE entity_id = $1`, w.org.String()+" "+w.member.String())
	execSQL(t, w.pool, `UPDATE policy_outbox SET set_aside_at = now(), set_aside_code = 'x', set_aside_reason = 'x' WHERE entity_id = $1`,
		w.org.String()+" "+w.apart.String())
	var during map[string]bool
	_, err := policyfeedpg.NewStore(w.pool).Deliver(ctx, policyfeed.BatchLimit, changing{carries{}, func() { during = w.orgMarks(t) }})
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{link(w.member): true, link(w.apart): true, link(w.admin): false}, during)
	w.aged(t)
	_, err = policyfeedpg.NewStore(w.pool).Deliver(ctx, policyfeed.BatchLimit, carries{})
	require.NoError(t, err)
	assert.Empty(t, w.orgMarks(t))
}

// overtakenKeys has something happen each time a function is run again,
// before its new transaction reads anything.
type overtakenKeys struct {
	sealedtext.KeySpace
	ran  int
	then func()
}

func (k *overtakenKeys) WithSpaceKeys(ctx context.Context, what string, fn func(t pgx.Tx, keys seal.Keys) error) error {
	return k.KeySpace.WithSpaceKeys(ctx, what, func(t pgx.Tx, keys seal.Keys) error {
		k.ran++
		if k.ran > 1 && k.then != nil {
			k.then()
		}
		return fn(t, keys)
	})
}

// Deleting a team answers its mail, and may have to fetch a key for
// that. Who lost the right meanwhile deletes nothing.
func TestOrgFence_ATeamIsNotDeletedByWhoLostTheRightWhileAKeyWasFetched(t *testing.T) {
	ctx := context.Background()
	const route = "DELETE /v1/orgs/{org}/groups/{group}"
	for name, demoted := range map[string]bool{"an administrator": false, "one no more": true} {
		t.Run(name, func(t *testing.T) {
			w := newFencedOrg(t)
			_, err := teammailpg.New(w.pool, keySpace(t, w.pool)).Send(ctx, w.org,
				teammail.Draft{Team: w.team.String(), Writer: teammail.Party{GRN: w.member.String(), Owner: w.member.String()}, Body: "hello"},
				func(teammail.Chart) (teammail.Receiver, error) {
					return teammail.Receiver{Received: teammail.ByAdmins}, nil
				})
			require.NoError(t, err)
			keys := &overtakenKeys{KeySpace: keySpace(t, w.pool)}
			if demoted {
				keys.then = func() {
					keys.then = nil
					_, err := orgpg.New(w.pool).SetMemberRole(ctx, w.org, w.admin, org.RoleMember, "")
					require.NoError(t, err)
					w.carry(t)
				}
			}
			w.store.WithKeys(keys)
			status, body := w.send(t, route, w.adminOnes)
			require.Greater(t, keys.ran, 1, "no key was fetched")
			if !demoted {
				assert.Equal(t, http.StatusNoContent, status, body)
				return
			}
			assert.Equal(t, http.StatusForbidden, status, body)
			assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM groups`))
		})
	}
}

// The writes of a request after its first are held to who asks.
func TestOrgFence_AFurtherWriteIsHeldToWhoAsks(t *testing.T) {
	ctx := context.Background()
	for name, tt := range map[string]struct {
		between func(w *fencedOrg) error
		back    bool
		busy    bool
	}{
		"nothing": {between: func(*fencedOrg) error { return nil }},
		"who asks": {between: func(w *fencedOrg) error {
			_, err := w.store.SuspendMember(ctx, w.org, w.admin, "")
			return err
		}, busy: true},
		"who asks, and it takes back": {between: func(w *fencedOrg) error {
			_, err := w.store.SuspendMember(ctx, w.org, w.admin, "")
			return err
		}, back: true},
		"a bot's owner": {between: func(w *fencedOrg) error { return w.store.RemoveMember(ctx, w.org, w.member, "") }, busy: true},
		"somebody else": {between: func(w *fencedOrg) error { return w.store.AddGroupMember(ctx, w.team, w.apart) }},
		"a rule": {between: func(w *fencedOrg) error {
			_, done, err := w.writes.Begin(ctx, w.org)
			if err == nil {
				done()
			}
			return err
		}},
		"longer than a mark is kept": {between: func(w *fencedOrg) error { return nil }, busy: true},
	} {
		t.Run(name, func(t *testing.T) {
			w := newFencedOrg(t)
			fence := orgfence.New(w.writes, 300*time.Millisecond)
			ran := 0
			write := func(ctx context.Context) error {
				tx, err := w.pool.Begin(ctx)
				require.NoError(t, err)
				defer func() { _ = tx.Rollback(ctx) }()
				if err := orgfencepg.Hold(ctx, tx, w.org); err != nil {
					return err
				}
				return tx.Commit(ctx)
			}
			require.NoError(t, fence.Run(ctx, w.org, false, func(ctx context.Context, c *orgfence.Change) {
				ran++
				require.NoError(t, fence.Ask(ctx, []grn.GRN{w.admin, w.member}))
				require.NoError(t, write(ctx))
				require.NoError(t, tt.between(w))
				if name == "longer than a mark is kept" {
					c.Noted.At = c.Noted.At.Add(-51 * time.Second)
				}
				if tt.back {
					ctx = orgfence.TakingBack(ctx)
				}
				err := write(ctx)
				if tt.busy {
					require.ErrorIs(t, err, orgfence.ErrBusy)
				} else {
					require.NoError(t, err)
				}
			}))
			assert.Equal(t, 1, ran, "what was written was written again")
		})
	}
}

// outbound is a mail service that takes every mail or none.
type outbound struct {
	fail bool
	sent int
	then func()
}

func (o *outbound) Send(context.Context, mail.Message) error {
	o.sent++
	if o.then != nil {
		o.then()
	}
	if o.fail {
		return errorx.New(errorx.KindUnavailable, "no mail today")
	}
	return nil
}

// A request that is run again mails once and is counted once. One whose
// mail fails takes its invitation back, whoever asks by then.
func TestOrgFence_AnInvitationIsMailedAndCountedOnce(t *testing.T) {
	ctx := context.Background()
	w := newFencedOrg(t)
	sends := &outbound{}
	store := mailpg.New(w.pool)
	w.srv.WithMail(api.InvitationMail{Sender: sends, Suppressions: store, Sends: store, Console: &url.URL{Scheme: "https", Host: "garam.sh"}})
	const mailed = `{"role":"member","email":"new@example.com"}`
	invite := func() (int, string) {
		return browse(t, http.MethodPost, w.url+"/v1/orgs/acme/invitations", w.adminOnes, mailed)
	}
	w.decisions.then = func(asked int) {
		if asked <= 2 {
			w.writePolicy(t)
		}
	}
	status, body := invite()
	require.Equal(t, http.StatusCreated, status, body)
	require.InEpsilon(t, 2.0, w.counted(t, orgfence.RerunsMetric), 0.01)
	assert.Equal(t, 1, sends.sent)
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM invitation_mail_sends`))

	w.decisions.then = nil
	before := countRows(t, w.pool, `SELECT count(*) FROM invitations`)
	sends.fail, sends.then = true, func() {
		_, err := w.store.SuspendMember(ctx, w.org, w.admin, "")
		require.NoError(t, err)
	}
	status, body = invite()
	assert.GreaterOrEqual(t, status, 400, body)
	assert.Equal(t, before, countRows(t, w.pool, `SELECT count(*) FROM invitations`), "an invitation nobody was sent stands")
}

// Whoever is not in the organization is refused at once, whatever is
// being changed there. A member who may not touch a team is not told
// that it is being changed.
func TestOrgFence_WhatIsBeingChangedIsNotToldByWaiting(t *testing.T) {
	w := newFencedOrg(t)
	newcomer, apart := w.session(t, w.newcomer), w.session(t, w.apart)
	execSQL(t, w.pool, `INSERT INTO org_policy_writes (org_grn, lapses_at) VALUES ($1, now() + interval '1 minute')`, w.org.String())
	execSQL(t, w.pool, `UPDATE groups SET roles = '{member}' WHERE grn = $1`, w.team.String())
	for _, route := range []string{"PATCH /v1/orgs/{org}", "PATCH /v1/orgs/{org}/groups/{group}", "DELETE /v1/orgs/{org}/projects/{project}"} {
		status, body := w.send(t, route, newcomer)
		assert.Equal(t, http.StatusForbidden, status, "%s: %s", route, body)
	}
	assert.Zero(t, w.decisions.asked)
	assert.Zero(t, w.counted(t, orgfence.BusyMetric))

	execSQL(t, w.pool, `DELETE FROM org_policy_writes`)
	const route = "PATCH /v1/orgs/{org}/groups/{group}"
	status, body := w.send(t, route, apart)
	assert.Equal(t, http.StatusForbidden, status, body)
	status, body = w.send(t, route, w.ownerCookie)
	assert.Equal(t, http.StatusConflict, status, body)
	assert.InEpsilon(t, 1.0, w.counted(t, orgfence.BusyMetric), 0.01)
}

// What was allowed before the policy service knew of the team is asked
// again once it does.
func TestOrgFence_AnAnswerAboutATeamTheServiceHadNotHeardOfIsAskedAgain(t *testing.T) {
	const route = "PATCH /v1/orgs/{org}/groups/{group}"
	w := newFencedOrg(t)
	status, body := w.send(t, route, w.adminOnes)
	require.Equal(t, http.StatusOK, status, body)
	once := w.decisions.asked

	execSQL(t, w.pool, `UPDATE groups SET roles = '{member}' WHERE grn = $1`, w.team.String())
	w.decisions.asked = 0
	w.decisions.then = func(asked int) {
		if asked == 1 {
			w.carry(t)
			w.decisions.forbid(w.admin, org.ActionGroupUpdate)
		}
	}
	status, body = w.send(t, route, w.adminOnes)
	assert.Equal(t, http.StatusForbidden, status, body)
	assert.Greater(t, w.decisions.asked, once)
}

// The first and the last write of deleting an organization are held to
// the question before them.
func TestOrgFence_AnOrganizationIsNotDeletedByWhoIsItsOwnerNoMore(t *testing.T) {
	ctx := context.Background()
	deleting := func(t *testing.T, then func(w *fencedOrg, asked int)) (*fencedOrg, int, string) {
		w := newFencedOrg(t)
		_, err := w.store.SetMemberRole(ctx, w.org, w.admin, org.RoleOwner, "")
		require.NoError(t, err)
		w.carry(t)
		reach, err := w.store.DeletionReach(ctx, w.org)
		require.NoError(t, err)
		w.decisions.then = func(asked int) { then(w, asked) }
		status, body := browse(t, http.MethodDelete,
			w.url+"/v1/orgs/acme?confirmation="+url.QueryEscape(org.Confirm(reach, nil).String()), w.ownerCookie, "")
		return w, status, body
	}
	var began, all int
	control, status, body := deleting(t, func(w *fencedOrg, asked int) {
		all = asked
		if countRows(t, w.pool, `SELECT count(*) FROM org_deletions`) == 0 {
			began = asked
		}
	})
	require.Equal(t, http.StatusNoContent, status, body)
	require.Zero(t, countRows(t, control.pool, `SELECT count(*) FROM orgs`))
	require.Less(t, began, all)

	for name, at := range map[string]int{"the first write": began, "the last write": all} {
		t.Run(name, func(t *testing.T) {
			w, status, body := deleting(t, func(w *fencedOrg, asked int) {
				if asked == at {
					_, err := w.store.SetMemberRole(ctx, w.org, w.owner, org.RoleMember, "")
					require.NoError(t, err)
					w.carry(t)
				}
			})
			assert.Equal(t, http.StatusForbidden, status, body)
			assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM orgs`))
			if at == began {
				assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM org_deletions`))
			}
		})
	}
}

// A request that was overtaken is one change in the organization's
// record, under the order the server runs its middlewares in.
func TestOrgFence_ARequestThatWasRunAgainIsRecordedOnce(t *testing.T) {
	w := newFencedOrg(t)
	w.decisions.then = func(asked int) {
		if asked == 1 {
			w.writePolicy(t)
		}
	}
	before := countRows(t, w.pool, `SELECT count(*) FROM org_changes`)
	status, body := w.send(t, "POST /v1/orgs/{org}/groups", w.adminOnes)
	require.Equal(t, http.StatusCreated, status, body)
	require.InEpsilon(t, 1.0, w.counted(t, orgfence.RerunsMetric), 0.01)
	assert.Equal(t, before+1, countRows(t, w.pool, `SELECT count(*) FROM org_changes`))
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM org_changes WHERE actor_grn = $1 AND operation = 'createGroup' AND request_id IS NOT NULL`,
		w.admin.String()))
	assert.Equal(t, 2, countRows(t, w.pool, `SELECT count(*) FROM groups`))
}

// Two of three owners take the role from one another at once. Both are
// allowed before either writes, and one of them writes.
func TestOrgFence_OfTwoRequestsAtOnceTheSecondIsHeldToTheFirst(t *testing.T) {
	ctx := context.Background()
	w := newFencedOrg(t)
	for _, g := range []grn.GRN{w.admin, w.apart} {
		_, err := w.store.SetMemberRole(ctx, w.org, g, org.RoleOwner, "")
		require.NoError(t, err)
	}
	w.carry(t)
	// Each asks as often as the other, so they meet after each question
	// of their first attempt.
	const questions = 3
	var met [questions]sync.WaitGroup
	for i := range met {
		met[i].Add(2)
	}
	w.decisions.then = func(asked int) {
		if at := (asked - 1) / 2; at < questions {
			met[at].Done()
			met[at].Wait()
		}
	}
	statuses := make([]int, 2)
	var all sync.WaitGroup
	for i, of := range []struct {
		cookie *http.Cookie
		target grn.GRN
	}{{w.ownerCookie, w.admin}, {w.adminOnes, w.owner}} {
		all.Go(func() {
			status, _ := browse(t, http.MethodPatch, w.url+"/v1/orgs/acme/members/"+url.PathEscape(of.target.String()), of.cookie, `{"role":"member"}`)
			statuses[i] = status
		})
	}
	all.Wait()
	slices.Sort(statuses)
	assert.Equal(t, http.StatusOK, statuses[0])
	assert.Contains(t, []int{http.StatusForbidden, http.StatusConflict}, statuses[1])
	assert.Equal(t, 2, countRows(t, w.pool, `SELECT count(*) FROM org_members WHERE role = 'owner'`))
}
