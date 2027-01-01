//go:build policyservice

package integration_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/givenwork"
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
