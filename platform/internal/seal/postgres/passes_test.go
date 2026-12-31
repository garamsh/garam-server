package postgres_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sealpg "github.com/garamsh/garam-server/platform/internal/seal/postgres"
)

func TestNewPasses_TakesTheServicesTables(t *testing.T) {
	for _, none := range [][]sealpg.Table{nil, {}} {
		_, err := sealpg.NewPasses(nil, none)
		assert.Error(t, err)
	}
	_, err := sealpg.NewPasses(nil, []sealpg.Table{{Name: "cowork_nodes"}})
	require.NoError(t, err)
}
