//go:build policyservice

package integration_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/givenwork"
	"github.com/garamsh/garam-server/platform/internal/user"
)

// TestBotRunRows_TheServiceLetsTheOwnerGiveARegisteredBotWork asks the
// policy service what a computer's begin asks of who gave its bot work.
func TestBotRunRows_TheServiceLetsTheOwnerGiveARegisteredBotWork(t *testing.T) {
	w := newDeskWorld(t, "deskpolicy", botrun.Limits{})
	rp := startRealPolicy(t, w.pool)
	rp.deliver(t)

	allowed, err := givenwork.MayGive(rp.asked)(t.Context(), w.owner, w.bot)
	require.NoError(t, err)
	assert.True(t, allowed)
}

// TestBotRunRows_TheServiceLetsAnotherMemberGiveARegisteredBotWork is
// the whole way of work somebody else gave: the policy service is asked
// about them, and the owner's computer begins with their row.
func TestBotRunRows_TheServiceLetsAnotherMemberGiveARegisteredBotWork(t *testing.T) {
	w := newDeskWorld(t, "deskmember", botrun.Limits{})
	rp := startRealPolicy(t, w.pool)
	rp.deliver(t)
	w.serve(rp.asked, botrun.Limits{})
	stranger := grnOf("user", "deskmember-stranger")
	require.NoError(t, w.users.Create(t.Context(), user.New(stranger, "Sid")))
	allowed, err := givenwork.MayGive(rp.asked)(t.Context(), stranger, w.bot)
	require.NoError(t, err)
	require.False(t, allowed, "the control: the service does not let everybody")

	w.give(w.bob)
	run := w.begin(w.rows()...)
	assert.Equal(t, apigen.BotRunKind(botrun.KindGiven), run.Kind)
	assert.Equal(t, []string{w.bob.ID}, askedOfRun(run))
}
