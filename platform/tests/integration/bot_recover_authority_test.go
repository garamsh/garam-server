package integration_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam/lib/grn"
)

// TestRecoverAuthority_IsHandedOverOnlyUnderAGrantListingIt holds that
// iam:bot.recover is delegated like iam:bot.configure: a grant must
// name it, the handoff binds where the bot runs, and a move of the
// bot revokes it. The grant listing all four operations and the
// stored authority are what migration 000029 widens 000028's checks
// for.
func TestRecoverAuthority_IsHandedOverOnlyUnderAGrantListingIt(t *testing.T) {
	ctx := context.Background()
	f := newDelegationFixture(t)
	g := f.grant(t)

	_, err := f.mint(operator.OperationBotRecover, f.bot, "rec-1")
	require.ErrorIs(t, err, operator.ErrNotDelegated, "a grant without iam:bot.recover")

	_, _, err = f.write("grant-2", grantRef(g.ID), f.terms(t, []grn.GRN{f.controller},
		operator.OperationBotCreate, operator.OperationBotConfigure,
		operator.OperationBotActivate, operator.OperationBotRecover))
	require.NoError(t, err)
	minted, err := f.mint(operator.OperationBotRecover, f.bot, "rec-2")
	require.NoError(t, err, "control: a grant listing it")

	in, err := f.service.Introspect(ctx, f.hosted, minted.Authority)
	require.NoError(t, err)
	assert.Equal(t, operator.OperationBotRecover, in.Operation)
	require.NotNil(t, in.Assignment)
	assert.Equal(t, operator.Assignment{Assignee: f.controller, Epoch: "1"}, *in.Assignment)

	f.placements.move(f.bot, operator.Assignment{Assignee: f.controller, Epoch: "2"})
	_, err = f.service.Reference(ctx, f.hosted, minted.Ref)
	assert.ErrorIs(t, err, operator.ErrAuthorityRevoked, "a recovery is bound to where the bot ran")
}

func TestRecoverAuthority_TargetsABotOfTheOrganization(t *testing.T) {
	f := newDelegationFixture(t)
	_, _, err := f.write("grant-1", nil, f.terms(t, []grn.GRN{f.controller},
		operator.OperationBotRecover))
	require.NoError(t, err)

	_, err = f.mint(operator.OperationBotRecover, f.controller, "rec-1")
	assert.Error(t, err, "a controller is not a bot")
	_, err = f.mint(operator.OperationBotRecover, scopedGRN("globex", "bot", "0a1b2c3d4e5f6071"), "rec-2")
	assert.Error(t, err, "another organization's bot")
	_, err = f.mint(operator.OperationBotRecover, f.bot, "rec-3")
	assert.NoError(t, err, "control: this organization's bot")
}
