package document_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam/lib/cowork"
)

// TestApplySheet_TheMarkOutlivesAServerPutBack holds that a sheet a
// server from before ADR-0439 stored, which says drawer alone, is read
// and written here, and that such a server reads what is written here.
func TestApplySheet_TheMarkOutlivesAServerPutBack(t *testing.T) {
	var stored cowork.Sheet
	require.NoError(t, json.Unmarshal([]byte(`{"drawer":true}`), &stored))
	assert.True(t, stored.Marked())

	cur := document.Node{Kind: document.NodePage, Version: 1, Sheet: &stored}
	written, err := document.ApplySheet(cur, nil, "ada", cowork.NewSheet(), 1)
	require.NoError(t, err)

	raw, err := json.Marshal(written.Sheet)
	require.NoError(t, err)
	var both struct {
		Folder, Drawer *bool
	}
	require.NoError(t, json.Unmarshal(raw, &both))
	require.NotNil(t, both.Drawer, string(raw))
	require.NotNil(t, both.Folder, string(raw))
	assert.True(t, *both.Drawer)
	assert.True(t, *both.Folder)
}
