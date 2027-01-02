//go:build policyservice

package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	agentemailpg "github.com/garamsh/garam-server/platform/internal/agentemail/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/grn"
)

// The policy service decides nothing on a bot that is gone, so its email
// is asked on the organization, by garam's rows and by no refusal.
func TestAgentEmailRead_ABotThatIsGoneIsNotAskedAbout(t *testing.T) {
	w := newGiversWorld(t, "acme")
	mailboxes := agentemailpg.NewMailboxes(w.pool, keySpace(t, w.pool))
	may := func(resource grn.GRN) bool {
		d, err := w.rp.asked.Evaluate(context.Background(), policydecision.Question{
			Subject: w.owner, Action: org.ActionEmailRead, Resource: resource,
		})
		require.NoError(t, err)
		return d.Allowed
	}
	known := func() bool {
		ok, err := mailboxes.PolicyKnows(t.Context(), w.bot)
		require.NoError(t, err)
		return ok
	}
	require.True(t, may(w.bot), "control")
	self, err := w.rp.asked.Evaluate(context.Background(), policydecision.Question{
		Subject: w.bot, Action: org.ActionEmailRead, Resource: w.bot,
	})
	require.NoError(t, err)
	require.True(t, self.Allowed, "a bot no rule forbids reads as itself")
	require.True(t, known())

	execSQL(t, w.pool, `UPDATE bot_declarations SET tombstoned = true, object = NULL WHERE id = $1`, w.bot.Identifier)
	w.rp.deliver(t)

	assert.False(t, known())
	require.Eventually(t, func() bool { return !may(w.bot) }, 30*time.Second, 100*time.Millisecond)
	assert.True(t, may(w.org))
}
