package botlook_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/botlook"
)

func TestLook_ChecksEveryPart(t *testing.T) {
	for _, taken := range []botlook.Look{
		{}, {Color: "mint"}, {Color: "mint", Head: "beret", Face: "round-glasses", Tool: "pen2"},
		{Color: strings.Repeat("a", 32)},
	} {
		assert.NoError(t, taken.Check(), "%+v", taken)
	}
	for _, refused := range []botlook.Look{
		{Head: "beret"}, {Color: "Mint"}, {Color: "2mint"}, {Color: "mint\n"}, {Color: strings.Repeat("a", 33)},
		{Color: "mint", Head: "a b"}, {Color: "mint", Face: "<b>"}, {Color: "mint", Tool: "펜"},
	} {
		assert.ErrorIs(t, refused.Check(), botlook.ErrInvalid, "%+v", refused)
	}
}

func TestLook_IsReadBackAsItWasKept(t *testing.T) {
	for _, l := range []botlook.Look{{}, {Color: "mint"}, {Color: "mint", Head: "beret", Face: "glasses", Tool: "pen"}} {
		column, err := l.Column()
		require.NoError(t, err)
		assert.Equal(t, l.IsZero(), column == nil, "none is null")
		got, err := botlook.FromColumn(column)
		require.NoError(t, err)
		assert.Equal(t, l, got)
	}
	_, err := botlook.FromColumn([]byte("["))
	assert.Error(t, err)
}
