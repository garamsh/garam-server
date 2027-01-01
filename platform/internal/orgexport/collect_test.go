package orgexport_test

import (
	"context"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/orgexport"
)

func TestCollected_KeepsWhatIsWrittenOfOneThing(t *testing.T) {
	var c orgexport.Collected
	said, there, err := c.Only()
	require.NoError(t, err)
	assert.False(t, there, "nothing was written")
	assert.Empty(t, said)

	require.NoError(t, c.Read(t.Context(), func(context.Context) error { return nil }))
	assert.ErrorIs(t, c.Read(t.Context(), func(context.Context) error { return io.ErrNoProgress }), io.ErrNoProgress)

	first, err := c.Create("tasks/a.json", false)
	require.NoError(t, err)
	_, err = io.WriteString(first, "one")
	require.NoError(t, err)
	said, there, err = c.Only()
	require.NoError(t, err)
	assert.True(t, there)
	assert.Equal(t, "one", string(said))

	// A file goes on after another was begun.
	second, err := c.Create("tasks/b.json", false)
	require.NoError(t, err)
	_, err = io.WriteString(second, "two")
	require.NoError(t, err)
	_, err = io.WriteString(first, " more")
	require.NoError(t, err)
	require.Len(t, c.Files, 2)
	assert.Equal(t, "tasks/a.json", c.Files[0].Name)
	assert.Equal(t, "one more", c.Files[0].String())
	assert.Equal(t, "two", c.Files[1].String())
	_, _, err = c.Only()
	require.Error(t, err, "two files are not one thing")

	c.Pass(orgexport.Item{})
	assert.Len(t, c.Passed, 1)
}
