package botrequest_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/botrequest"
)

func TestValidateName(t *testing.T) {
	assert.NoError(t, botrequest.ValidateName("Release helper"))
	assert.Error(t, botrequest.ValidateName("   "))
	assert.Error(t, botrequest.ValidateName(strings.Repeat("a", botrequest.MaxName+1)))
	assert.Error(t, botrequest.ValidateName("a\x00b"))
}

func TestValidateSoul(t *testing.T) {
	assert.NoError(t, botrequest.ValidateSoul("You keep the release notes."))
	assert.Error(t, botrequest.ValidateSoul(""))
	assert.Error(t, botrequest.ValidateSoul(" \n"))
	assert.Error(t, botrequest.ValidateSoul("a\x00"))
	assert.Error(t, botrequest.ValidateSoul(strings.Repeat("a", botrequest.MaxSoul+1)))
	assert.NoError(t, botrequest.ValidateSoul(strings.Repeat("a", botrequest.MaxSoul)))
}
