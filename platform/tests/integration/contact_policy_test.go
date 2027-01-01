//go:build policyservice

package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/contact"
	contactpg "github.com/garamsh/garam-server/platform/internal/contact/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// TestDelegatedAuthorityPolicy_ABotsContactsAreWhatItsWorkerRoleReads
// asks the service for each entry of a bot that acts for its owner:
// with the role the feed gives a bot, its team, the people and the bots
// of the organization are read, and the same bot acting for somebody
// the organization no longer holds is shown none of them.
func TestDelegatedAuthorityPolicy_ABotsContactsAreWhatItsWorkerRoleReads(t *testing.T) {
	ctx := context.Background()
	w := newMailWorld(t, "contactpolicy")
	rp := startRealPolicy(t, w.pool)
	colleague := grn.New(grn.RootOwner, user.ServiceType, "contactpolicy-dee")
	require.NoError(t, w.users.Create(ctx, user.New(colleague, "Dee")))
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(w.org, colleague, org.RoleMember)))
	team := &org.Group{GRN: grn.New(w.org.Identifier, "group", "contactpolicy-team"), Organization: w.org, Name: "Refunds",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	require.NoError(t, w.orgs.CreateGroup(ctx, team))
	for _, member := range []grn.GRN{colleague, w.registered} {
		require.NoError(t, w.orgs.AddGroupMember(ctx, team.GRN, member))
	}
	rp.deliver(t)

	actingFor := func(owner grn.GRN) contact.Caller {
		return contact.Caller{
			GRN: w.registered.String(), Bot: true, Owner: owner.String(),
			Ask: func(ctx context.Context, questions []contact.Question) ([]bool, error) {
				asked := make([]policydecision.Question, len(questions))
				for i, q := range questions {
					on, err := grn.Parse(q.On)
					require.NoError(t, err)
					asked[i] = policydecision.Question{
						Subject: owner, Actor: w.registered, Action: q.Action, Resource: on, Probe: true, Current: true,
					}
				}
				decided, err := rp.asked.Evaluations(ctx, asked)
				answers := make([]bool, len(decided))
				for i, d := range decided {
					answers[i] = d.Allowed
				}
				return answers, err
			},
		}
	}
	addresses := []string{colleague.String(), w.declared.String(), team.GRN.String()}
	contacts := contact.NewService(contactpg.New(w.pool, keySpace(t, w.pool)))

	looked, err := contacts.Lookup(ctx, w.org, actingFor(w.owner), addresses)
	require.NoError(t, err)
	assert.True(t, looked.Presence)
	for _, address := range addresses {
		assert.Contains(t, looked.At, address)
	}
	for _, address := range addresses[1:] {
		assert.Contains(t, looked.At[address].Accepts, contact.Mail, address)
	}
	near, err := contacts.List(ctx, w.org, actingFor(w.owner))
	require.NoError(t, err)
	own := []string{}
	for _, c := range near.Own {
		own = append(own, c.ID)
	}
	assert.Contains(t, own, colleague.String())

	looked, err = contacts.Lookup(ctx, w.org, actingFor(grnOf("user", "contactpolicy-stranger")), addresses)
	require.NoError(t, err)
	assert.Empty(t, looked.At)
	assert.False(t, looked.Presence)
}
