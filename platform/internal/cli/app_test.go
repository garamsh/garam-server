package cli_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam/platform/internal/app"
)

// TestAppCommands_RefuseAPlatformApp holds that no server command
// changes an app the platform registered, refusing before it opens
// anything.
func TestAppCommands_RefuseAPlatformApp(t *testing.T) {
	t.Setenv("GARAM_DATABASE_URL", "")
	const cowork = "grn:root/iam/app/cowork"
	for _, args := range [][]string{
		{"app", "approve", cowork, "1"},
		{"app", "reject", cowork, "1", "--reason", "no"},
		{"app", "unpublish", cowork},
		{"app", "delete", cowork},
	} {
		_, err := runRoot(t, args...)
		assert.ErrorIs(t, err, app.ErrPlatformApp, args[1])
	}
}
