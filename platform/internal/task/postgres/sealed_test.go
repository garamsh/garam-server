package postgres

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestKeeping_AHeadKeepsTheFieldsThisBuildDoesNotKnow(t *testing.T) {
	var kept map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(`{"title":"old","due":"2026-01-02","newer":{"a":1}}`), &kept))
	got, err := keeping(headSaid{Title: "new"}, kept)
	require.NoError(t, err)
	raw, err := json.Marshal(got)
	require.NoError(t, err)
	assert.JSONEq(t, `{"title":"new","status":"","assignee":"","requestedBy":"","newer":{"a":1}}`, string(raw))
}
