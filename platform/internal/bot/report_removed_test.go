package bot_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
)

// A connector of an earlier release goes on reporting the removed
// kinds, and its report is taken without them; another undeclared kind
// still refuses it.
func TestParseReport_LeavesOutARemovedKind(t *testing.T) {
	report := func(kinds ...string) []byte {
		objects := ""
		for i, kind := range kinds {
			if i > 0 {
				objects += ","
			}
			objects += `{"apiVersion":"bot.garam.sh/v1alpha1","kind":"` + kind + `","namespace":"team-a","name":"a","uid":"u",` +
				`"owner":"cluster","generation":1,"status":{}}`
		}
		return []byte(`{"observedAt":"2026-12-26T00:00:00Z","connector":{"version":"0.1.0","mode":"apply","namespaces":[]},` +
			`"declarations":[],"objects":[` + objects + `]}`)
	}

	r, err := bot.ParseReport(report("WorkspaceClass", "Bot", "BotPool", "Workspace"))
	require.NoError(t, err)
	var kept []string
	for _, o := range r.Objects {
		kept = append(kept, o.Kind)
	}
	assert.Equal(t, []string{"Bot", "Workspace"}, kept)

	_, err = bot.ParseReport(report("Secret"))
	assert.Error(t, err)
}
