package postgres_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/device/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// What was announced while nothing listened is lost.
func TestFeed_WakesEveryFollowerWhenItListensAgain(t *testing.T) {
	feed := postgres.NewFeed()
	ada, stopAda := feed.Follow(grn.New("root", "user", "ada"))
	defer stopAda()
	bob, stopBob := feed.Follow(grn.New("root", "user", "bob"))
	defer stopBob()

	feed.Listening().Connected()

	assert.Len(t, ada, 1)
	assert.Len(t, bob, 1)
}
