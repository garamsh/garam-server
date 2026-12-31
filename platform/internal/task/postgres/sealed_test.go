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

// The stored form of a comment, which an earlier build's rows hold.
func TestCommentSaid_KeepsItsForm(t *testing.T) {
	raw, err := json.Marshal(commentSaid{Body: "b", Draft: "d"})
	require.NoError(t, err)
	assert.Equal(t, `{"body":"b","draft":"d"}`, string(raw))
}

func TestKeeping_ACommentKeepsTheFieldsThisBuildDoesNotKnow(t *testing.T) {
	var kept map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(`{"body":"old","draft":"d","newer":[1]}`), &kept))
	got, err := keeping(commentSaid{Body: "new", Draft: "d"}, kept)
	require.NoError(t, err)
	raw, err := json.Marshal(got)
	require.NoError(t, err)
	assert.JSONEq(t, `{"body":"new","draft":"d","newer":[1]}`, string(raw))
}
