package api

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/seat"
)

// TestVersionToAPI_InstructionsThatDoNotOpenAreAbsent has a desktop keep
// what its bot is told: it takes an empty text and none for the same, and
// neither says the seat hides them.
func TestVersionToAPI_InstructionsThatDoNotOpenAreAbsent(t *testing.T) {
	got := versionToAPI(seat.Version{Terms: seat.Terms{Name: "Desk"}, Number: 2, Unreadable: true})
	assert.Nil(t, got.Instructions)
	assert.Nil(t, got.InstructionsHidden)
	assert.Equal(t, 2, got.Version)
}
