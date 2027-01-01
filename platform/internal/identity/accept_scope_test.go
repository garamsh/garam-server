package identity_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/org"
)

// A scope naming a divided action holds its parts, and a part holds
// neither the name it was divided from nor another part (ADR-0473
// decision 18).
func TestRequireScope_ADividedNameHoldsItsParts(t *testing.T) {
	assert.NoError(t, identity.RequireScope([]string{org.ActionOrgUpdate}, org.ActionPluginManage))
	assert.ErrorIs(t, identity.RequireScope([]string{org.ActionPluginManage}, org.ActionOrgUpdate),
		identity.ErrInsufficientScope)
	assert.ErrorIs(t, identity.RequireScope([]string{org.ActionGroupUpdate}, org.ActionGroupGrant),
		identity.ErrInsufficientScope)
}
