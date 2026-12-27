package bot_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
)

// agentHarness is the spec.agent.harness raw names, and whether it names one.
func agentHarness(t *testing.T, raw []byte) (string, bool) {
	t.Helper()
	var parsed struct {
		Spec struct {
			Agent map[string]any `json:"agent"`
		} `json:"spec"`
	}
	require.NoError(t, json.Unmarshal(raw, &parsed))
	harness, named := parsed.Spec.Agent["harness"].(string)
	return harness, named
}

func TestParseEngine_TakesAnyLabelAndClaudeCodeWhereUnset(t *testing.T) {
	for value, want := range map[string]string{"": "claude-code", "codex": "codex", "not-known-yet-2": "not-known-yet-2"} {
		engine, err := bot.ParseEngine(value)
		require.NoError(t, err, value)
		assert.Equal(t, want, engine, value)
	}
	for _, value := range []string{"Claude Code", "-codex", "codex-", strings.Repeat("a", 64)} {
		_, err := bot.ParseEngine(value)
		assert.Error(t, err, value)
	}
}

// A declaration that names an engine keeps it, so only one with none is
// given the server's (garam-server ADR-0437).
func TestWithDefaultHarness_FillsOnlyAnAgentThatNamesNoEngine(t *testing.T) {
	raw, err := bot.WithDefaultHarness(aBotWithAgent(`{"model":"claude-sonnet-4-5"}`), "codex")
	require.NoError(t, err)
	harness, _ := agentHarness(t, raw)
	assert.Equal(t, "codex", harness)

	for _, named := range []string{`{"harness":"claude-code"}`, `{"harness":""}`} {
		kept, err := bot.WithDefaultHarness(aBotWithAgent(named), "codex")
		require.NoError(t, err)
		assert.Equal(t, string(aBotWithAgent(named)), string(kept), "a named engine is answered as it is")
	}
}
