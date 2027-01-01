package integration_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
)

// TestPolicyOutbox_ADeclaredBotIsFedAsAMemberOfItsOrganization holds
// ADR-0189 decision 1 against the feed: a Bot declaration marks its
// bot, whose state is a member of the instance's organization; a
// tombstone marks it again with no state; and a start marks every live
// bot alone.
func TestPolicyOutbox_ADeclaredBotIsFedAsAMemberOfItsOrganization(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	g := declarationRecords(t, p, 1)[0]
	startFeed(t, p)
	s := botpg.New(p, keySpace(t, p))
	const acme, live, gone = "grn:root/iam/org/acme", "grn:acme/iam/bot/live", "grn:acme/iam/bot/gone"
	for _, id := range []string{"live", "gone"} {
		_, _, err := s.Declare(ctx, g, id, object(t, id))
		require.NoError(t, err)
	}
	assert.Contains(t, outboxMarks(t, p), "Iam::Bot "+live)
	assert.Equal(t, &entityState{
		org: ptrTo(acme), parents: []string{"Iam::Org " + acme, "Iam::OrgMembers " + acme},
	}, readEntityState(t, p, "Iam::Bot", live))
	assert.Nil(t, readEntityState(t, p, "Iam::Bot", "grn:rival/iam/bot/live"), "another organization holds no such bot")

	before := outboxMarks(t, p)["Iam::Bot "+gone]
	_, err := s.Tombstone(ctx, g, "gone")
	require.NoError(t, err)
	assert.Greater(t, outboxMarks(t, p)["Iam::Bot "+gone], before)
	assert.Nil(t, readEntityState(t, p, "Iam::Bot", gone))

	_, err = p.Exec(ctx, `DELETE FROM policy_outbox`)
	require.NoError(t, err)
	startFeed(t, p)
	marks := outboxMarks(t, p)
	assert.Contains(t, marks, "Iam::Bot "+live)
	assert.NotContains(t, marks, "Iam::Bot "+gone)
}
