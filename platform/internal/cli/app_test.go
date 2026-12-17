package cli_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/app"
)

// TestAppCommands_RefuseAPlatformApp holds that no server command
// changes an app the platform registered, refusing before it opens
// anything.
func TestAppCommands_RefuseAPlatformApp(t *testing.T) {
	t.Setenv("GARAM_DATABASE_URL", "")
	const billing = "grn:root/iam/app/billing"
	for _, args := range [][]string{
		{"app", "approve", billing, "1"},
		{"app", "reject", billing, "1", "--reason", "no"},
		{"app", "unpublish", billing},
		{"app", "delete", billing},
	} {
		_, err := runRoot(t, args...)
		assert.ErrorIs(t, err, app.ErrPlatformApp, args[1])
	}
}
