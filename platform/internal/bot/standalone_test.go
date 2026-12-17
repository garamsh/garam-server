package bot_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/bot"
)

// TestEnrollmentSummary_State reads each state off the times an
// approval records. A spent approval stays spent past its expiry and a
// withdrawn one stays withdrawn, so expiry decides only an approval
// nothing else ended; the instant of expiry is already expired.
func TestEnrollmentSummary_State(t *testing.T) {
	now := time.Date(2026, 10, 18, 12, 0, 0, 0, time.UTC)
	before, after := now.Add(-time.Minute), now.Add(time.Minute)
	tests := []struct {
		name string
		e    bot.EnrollmentSummary
		want bot.EnrollmentState
	}{
		{"pending", bot.EnrollmentSummary{ExpiresAt: after}, bot.EnrollmentPending},
		{"expired", bot.EnrollmentSummary{ExpiresAt: before}, bot.EnrollmentExpired},
		{"expired at the instant", bot.EnrollmentSummary{ExpiresAt: now}, bot.EnrollmentExpired},
		{"spent past expiry", bot.EnrollmentSummary{ExpiresAt: before, SpentAt: &before}, bot.EnrollmentSpent},
		{"withdrawn past expiry", bot.EnrollmentSummary{ExpiresAt: before, WithdrawnAt: &before}, bot.EnrollmentWithdrawn},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.e.State(now))
		})
	}
}
