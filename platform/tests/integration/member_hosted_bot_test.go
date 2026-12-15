package integration_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/platform/internal/agent"
	agentpg "github.com/garamsh/garam/platform/internal/agent/postgres"
	botrequestpg "github.com/garamsh/garam/platform/internal/botrequest/postgres"
	"github.com/garamsh/garam/platform/internal/listfilter"
	"github.com/garamsh/garam/platform/internal/org"
	"github.com/garamsh/garam/platform/internal/user"
)

// noRole denies every question, so a step that passes under it asked
// no role of the member.
type noRole struct{}

func (noRole) Authorize(context.Context, grn.GRN, grn.GRN, grn.GRN, string) error {
	return errorx.New(errorx.KindPermissionDenied, "no role")
}

// memberHost is what a member's PC prepares before asking: a bootstrap
// secret and a request identifier of its own.
type memberHost struct {
	secret    string
	requestID agent.RequestID
}

func newMemberHost(t *testing.T) memberHost {
	t.Helper()
	raw := make([]byte, 32)
	_, err := rand.Read(raw)
	require.NoError(t, err)
	return memberHost{secret: base64.RawURLEncoding.EncodeToString(raw), requestID: agent.RequestID("pc-" + base64.RawURLEncoding.EncodeToString(raw[:6]))}
}

func (h memberHost) input(actor grn.GRN, request string) agent.HostInput {
	return agent.HostInput{
		Actor: actor, BotRequest: request, RequestID: h.requestID, HostName: "Ada's laptop",
		ExpiresAt: time.Now().Add(time.Hour), SecretSHA256: sha256.Sum256([]byte(h.secret)),
	}
}

func (h memberHost) spending() agent.EnrollmentInput {
	return agent.EnrollmentInput{Secret: h.secret, RequestID: h.requestID, Body: []byte(`{"requestId":"` + string(h.requestID) + `"}`)}
}

// TestMemberHostedBot_AcceptanceIsTheApproval holds ADR-0315 against
// the schema: a member hosts the bot their accepted request created
// with no role asked, takes the unassigned agent at epoch 1, reports
// its isolation, gives it back and hosts it again at the next epoch;
// another member, a refused request and a second host are refused; and
// a member who leaves can spend nothing more, and the sweep ends their
// host while the bot stays.
func TestMemberHostedBot_AcceptanceIsTheApproval(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "hosted")
	admin := grnOf("user", "hosted-admin")
	require.NoError(t, w.users.Create(ctx, user.New(admin, "Admin")))
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(w.org, admin, org.RoleAdmin)))
	requests := botrequestpg.New(w.pool)
	store := agentpg.New(w.pool)
	hosts := agent.NewStandaloneService(store, noRole{}, nil)
	supervisors := agent.NewSupervisorService(store, store, noRole{}, []byte("root"), nil)

	ask, err := requests.Ask(ctx, w.org, admin, w.owner, "Release helper", "You keep the release notes.")
	require.NoError(t, err)
	refused, err := requests.Ask(ctx, w.org, admin, w.owner, "Other", "Soul.")
	require.NoError(t, err)
	_, err = requests.Refuse(ctx, w.owner, refused.ID)
	require.NoError(t, err)

	first := newMemberHost(t)
	_, _, err = hosts.Host(ctx, first.input(w.owner, ask.ID))
	assert.ErrorIs(t, err, agent.ErrNotHostable, "a request still asked has no bot to host")

	done, err := requests.Accept(ctx, w.owner, ask.ID)
	require.NoError(t, err)
	_, _, err = hosts.Host(ctx, first.input(w.sender, ask.ID))
	assert.ErrorIs(t, err, agent.ErrNotHostable, "another member cannot host it")
	_, _, err = hosts.Host(ctx, first.input(w.owner, refused.ID))
	assert.ErrorIs(t, err, agent.ErrNotHostable, "a refused request has no bot")

	approval := first.input(w.owner, ask.ID)
	e, created, err := hosts.Host(ctx, approval)
	require.NoError(t, err)
	assert.True(t, created)
	assert.Equal(t, done.Bot, e.Agent, "the approval binds the bot the acceptance created")
	assert.Equal(t, agent.PlacementDirect, e.Placement)
	again, created, err := hosts.Host(ctx, approval)
	require.NoError(t, err)
	assert.False(t, created, "an identical retry answers the same approval")
	assert.Equal(t, e.ID, again.ID)

	result, created, err := supervisors.Enroll(ctx, first.spending())
	require.NoError(t, err, "spending asks no role of the member")
	assert.True(t, created)
	assert.Equal(t, done.Bot, result.Agent)
	assert.Equal(t, 1, result.Epoch, "an agent no one held is taken at epoch 1")
	assert.True(t, result.Replaced, "the enrollment created no agent")
	assert.NotEmpty(t, result.Credential)

	listed, err := store.ListSupervisors(ctx, w.org, listfilter.Filter{})
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, w.owner, listed[0].HostedBy)
	assert.Equal(t, "Ada", listed[0].HostedByName)
	assert.Equal(t, agent.IsolationUnknown, listed[0].Isolation)
	require.NoError(t, hosts.SetHostIsolation(ctx, w.owner, ask.ID, agent.IsolationOnThisPC))
	listed, err = store.ListSupervisors(ctx, w.org, listfilter.Filter{})
	require.NoError(t, err)
	assert.Equal(t, agent.IsolationOnThisPC, listed[0].Isolation)
	assert.ErrorIs(t, hosts.SetHostIsolation(ctx, w.sender, ask.ID, agent.IsolationIsolated), agent.ErrNotHostable)

	second := newMemberHost(t)
	_, _, err = hosts.Host(ctx, second.input(w.owner, ask.ID))
	require.NoError(t, err)
	_, _, err = supervisors.Enroll(ctx, second.spending())
	assert.ErrorIs(t, err, agent.ErrEnrollmentConflict, "a bot a current host holds is not taken")

	ended, err := hosts.Unhost(ctx, w.owner, ask.ID)
	require.NoError(t, err)
	assert.Equal(t, result.Supervisor, ended)
	_, err = store.CurrentHost(ctx, ask.ID)
	assert.ErrorIs(t, err, agent.ErrSupervisorNotFound)
	_, err = store.Get(ctx, done.Bot)
	require.NoError(t, err, "the bot stays the organization's")
	_, _, err = supervisors.Enroll(ctx, second.spending())
	assert.ErrorIs(t, err, agent.ErrBootstrapRefused, "giving back withdraws the approvals waiting")

	third := newMemberHost(t)
	_, _, err = hosts.Host(ctx, third.input(w.owner, ask.ID))
	require.NoError(t, err)
	retaken, _, err := supervisors.Enroll(ctx, third.spending())
	require.NoError(t, err)
	assert.Equal(t, 2, retaken.Epoch, "a bot given back is taken at the next epoch")

	pending := newMemberHost(t)
	_, _, err = hosts.Host(ctx, pending.input(w.owner, ask.ID))
	require.NoError(t, err)
	require.NoError(t, w.orgs.RemoveMember(ctx, w.org, w.owner, org.RoleMember))
	_, _, err = supervisors.Enroll(ctx, pending.spending())
	assert.ErrorIs(t, err, agent.ErrHostingEnded, "a member who left spends nothing")
	_, _, err = supervisors.Enroll(ctx, third.spending())
	assert.ErrorIs(t, err, agent.ErrHostingEnded, "nor replays an enrollment")

	swept, err := hosts.EndHostsOf(ctx, w.org, w.owner)
	require.NoError(t, err)
	assert.Equal(t, []grn.GRN{retaken.Supervisor}, swept)
	_, err = store.GetSupervisor(ctx, retaken.Supervisor)
	assert.ErrorIs(t, err, agent.ErrSupervisorNotFound, "the member's host is revoked")
	_, err = store.Get(ctx, done.Bot)
	require.NoError(t, err, "and the bot stays, held by no host")
}
