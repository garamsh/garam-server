package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestChatConfig_IsRefusedWhereASettingIsMissing: the server starts
// with every address and a build, and with no part left out.
func TestChatConfig_IsRefusedWhereASettingIsMissing(t *testing.T) {
	files := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(files, "index.html"), nil, 0o600))
	settings := map[envName]string{
		envChatOrigin: "https://chat.test", envChatAPIURL: "http://api:8080",
		envChatSignInURL: "https://garam.test/login", envChatFiles: files,
	}
	for name, value := range settings {
		t.Setenv(string(name), value)
	}

	cfg, closeFiles, err := chatConfig()

	require.NoError(t, err)
	closeFiles()
	assert.Equal(t, "chat", cfg.ClientID)
	for name, value := range settings {
		for _, bad := range []string{"", t.TempDir()} {
			t.Setenv(string(name), bad)
			_, _, err := chatConfig()
			assert.Error(t, err, "%s=%q", name, bad)
		}
		t.Setenv(string(name), value)
	}
}
