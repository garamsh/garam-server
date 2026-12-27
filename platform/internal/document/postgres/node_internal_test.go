package postgres

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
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

// A list bounded after the templates are left out still holds its bound
// of pages (garam ADR-0436).
func TestListedUpTo_ReadsOnForAsManyAsWereTemplates(t *testing.T) {
	sheet := cowork.NewSheet()
	sheet.AsTemplate = true
	var all []document.Node
	for i := range 9 {
		n := document.Node{ID: strconv.Itoa(i)}
		if i%3 == 0 {
			n.Sheet = &sheet
		}
		all = append(all, n)
	}
	for most, want := range map[int][]string{
		4: {"1", "2", "4", "5"},
		6: {"1", "2", "4", "5", "7", "8"},
		7: {"1", "2", "4", "5", "7", "8"},
	} {
		got, err := listedUpTo(most, func(most int) ([]document.Node, error) {
			return append([]document.Node(nil), all[:min(most, len(all))]...), nil
		})
		require.NoError(t, err)
		var ids []string
		for _, n := range got {
			ids = append(ids, n.ID)
		}
		assert.Equal(t, want, ids, most)
	}
}
