//go:build policyservice

package integration_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/grn"
)

// TestPolicyRelay_ABotsGrantIsWhatDecidesItsCodehubActions declares two
// bots, grants one through the organization's policies API, and asks
// the service what each may do on the organization: the member role
// link allows repo.read, a permit naming the bot allows repo.write, the
// bot without either is refused both, and the granted bot is refused
// once its declaration is tombstoned.
func TestPolicyRelay_ABotsGrantIsWhatDecidesItsCodehubActions(t *testing.T) {
	ctx := context.Background()
	s := newRelayStack(t, realRelay)
	apps := apppg.New(s.rp.pool)
	connector, err := app.AppGRN(grn.RootOwner, connectorSlug)
	require.NoError(t, err)
	seeded, err := apps.GetApp(ctx, connector)
	require.NoError(t, err)
	installation, err := app.NewInstallation(s.acme, seeded, s.ownerGRN, app.Scope{})
	require.NoError(t, err)
	installation, err = apps.CreateInstallation(ctx, installation)
	require.NoError(t, err)
	instance := instancesOf(t, s.rp.pool, installation, 1)[0]
	declarations := botpg.New(s.rp.pool, keySpace(t, s.rp.pool))
	for _, id := range []string{"granted", "other"} {
		_, _, err := declarations.Declare(ctx, instance, id, object(t, id))
		require.NoError(t, err)
	}
	s.rp.deliver(t)
	granted, other := bot.BotGRN("acme", "granted"), bot.BotGRN("acme", "other")

	allowed := func(who grn.GRN, action string) bool {
		d, err := s.rp.asked.Evaluate(ctx, policydecision.Question{
			Subject: who, Action: action, Resource: s.acme, Current: true,
		})
		require.NoError(t, err)
		return d.Allowed
	}
	grant := func(body string) {
		status, got := s.create(t, s.owner, body)
		require.Equal(t, http.StatusCreated, status, got)
		status, got = s.send(t, http.MethodPost, "/"+policyID(t, got)+"/activate", s.owner, "")
		require.Equal(t, http.StatusNoContent, status, got)
	}
	assert.False(t, allowed(granted, "codehub:repo.read"), "a declared bot holds nothing")

	grant(linkBody(granted.String(), s.acme.String(), "organization"))
	assert.True(t, allowed(granted, "codehub:repo.read"), "the member role carries repo.read")
	assert.False(t, allowed(granted, "codehub:repo.write"), "and not repo.write")
	assert.False(t, allowed(other, "codehub:repo.read"), "a bot without a grant is refused")

	grant(textBody("permit", `permit (principal == Iam::Bot::"`+granted.String()+
		`", action == Codehub::Action::"repo.write", resource == Iam::Org::"`+s.acme.String()+`");`))
	assert.True(t, allowed(granted, "codehub:repo.write"), "a permit naming the bot grants it")
	assert.False(t, allowed(other, "codehub:repo.write"))

	_, err = declarations.Tombstone(ctx, instance, "granted")
	require.NoError(t, err)
	s.rp.deliver(t)
	assert.False(t, allowed(granted, "codehub:repo.read"), "a tombstoned bot is no member")
}
