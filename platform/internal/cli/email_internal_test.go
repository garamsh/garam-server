package cli

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
)

// Internal: the taker is the composition root's, and no exported surface
// reaches it without a queue.
func TestNewTaker_TakesSeveralAtOnceAndBoundsEachLookup(t *testing.T) {
	var left time.Duration
	taker := newTaker(t.Context(), func(ctx context.Context, _ string) ([]string, error) {
		until, bounded := ctx.Deadline()
		require.True(t, bounded)
		left = time.Until(until)
		return nil, nil
	})

	_, err := taker.Lookup("s._domainkey.elsewhere.test")
	require.NoError(t, err)

	assert.Equal(t, 4, taker.Takers)
	assert.LessOrEqual(t, left, 3*time.Second)
}

func TestOutgoingEmailSettings_AreSetWholeAndNameWhatTheDeploymentMaySend(t *testing.T) {
	for _, e := range outgoingEmailEnv {
		t.Setenv(string(e), "")
	}
	t.Setenv(string(envEmailOutSMTPHost), "")
	off, err := outgoingEmailSettings()
	require.NoError(t, err)
	assert.Nil(t, off.outbox)

	t.Setenv(string(envEmailSendDaily), "1000")
	_, err = outgoingEmailSettings()
	assert.ErrorContains(t, err, string(envEmailOutSMTPHost), "set without a host")

	t.Setenv(string(envEmailOutSMTPHost), "smtp.example.test")
	got, err := outgoingEmailSettings()
	require.NoError(t, err)
	assert.NotNil(t, got.outbox)
	assert.Equal(t, agentemail.SendLimits{Bot: 50, Org: 200, Deployment: 1000}, got.limits)

	t.Setenv(string(envEmailSendDaily), "")
	_, err = outgoingEmailSettings()
	assert.ErrorContains(t, err, string(envEmailSendDaily))
}
