package yjs_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/yjs"
)

func TestEngine_DiffAnswersWhatAStateVectorLacksAndPendingWhatWaits(t *testing.T) {
	e, err := yjs.New()
	require.NoError(t, err)
	a, err := e.Open(nil)
	require.NoError(t, err)
	defer a.Close()
	_, err = a.Edit([]document.Op{{Insert: "plan 🌱"}})
	require.NoError(t, err)
	state, err := a.State()
	require.NoError(t, err)

	b, err := e.Open(state)
	require.NoError(t, err)
	defer b.Close()
	vector, err := b.StateVector()
	require.NoError(t, err)
	// "plan 🌱" is 7 UTF-16 units: the emoji takes two.
	skipped, err := a.Edit([]document.Op{{Retain: 7}, {Insert: " one"}})
	require.NoError(t, err)
	_, err = a.Edit([]document.Op{{Retain: 11}, {Insert: " two"}})
	require.NoError(t, err)

	diff, err := a.Diff(vector)
	require.NoError(t, err)
	require.NoError(t, b.Apply(diff))
	text, err := b.Text()
	require.NoError(t, err)
	assert.Equal(t, "plan 🌱 one two", text)

	pending, err := b.Pending()
	require.NoError(t, err)
	assert.False(t, pending, "control: an update whose edits it builds on are held waits on nothing")

	d, err := e.Open(nil)
	require.NoError(t, err)
	defer d.Close()
	require.NoError(t, d.Apply(skipped))
	pending, err = d.Pending()
	require.NoError(t, err)
	assert.True(t, pending, "an update built on edits the state lacks waits")

	_, err = a.Diff([]byte{0xff, 0xff, 0xff})
	assert.Error(t, err, "bytes that are not a state vector are refused")
}
