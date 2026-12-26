package postgres

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam/lib/cowork"
)

// The sheet column keeps the mark of a sheet held only for a page's own
// properties beside the sheet, and both are read back.
func TestDecodeSheet_ReadsTheMarkKeptBesideTheSheet(t *testing.T) {
	sheet := cowork.NewFolder()
	for _, own := range []bool{true, false} {
		c, err := encodeColumns(nil, &sheet, own)
		require.NoError(t, err)

		got, gotOwn, err := decodeSheet(c.sheet)

		require.NoError(t, err)
		assert.Equal(t, own, gotOwn)
		assert.Equal(t, &sheet, got)
	}
}
