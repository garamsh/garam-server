package product_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/product"
)

var now = time.Unix(100, 0).UTC()

func TestHandOn_ChainMovesTheItemAndSplitMakesSubItems(t *testing.T) {
	from := product.Process{ID: "a", Name: "Plan", Next: []string{"b", "c"}}
	item := product.Item{ID: "i", Product: "p", Process: "a", Title: "T", State: product.StateOpen}

	c, err := product.HandOn(product.Family{Item: item}, "u", from, []string{"b"}, now)
	require.NoError(t, err)
	assert.Equal(t, "b", c.Items[0].Process)
	assert.Len(t, c.Moves, 1)

	c, err = product.HandOn(product.Family{Item: item}, "u", from, []string{"b", "c", "b"}, now)
	require.NoError(t, err)
	require.Len(t, c.Items, 3)
	assert.Equal(t, product.StateWaiting, c.Items[0].State)
	assert.Len(t, c.Items[0].SubItems, 2)
	assert.Equal(t, "i", c.Items[1].Parent)
	assert.Len(t, c.Moves, 3)

	_, err = product.HandOn(product.Family{Item: item}, "u", from, []string{"z"}, now)
	assert.ErrorIs(t, err, product.ErrNotNext)
	_, err = product.HandOn(product.Family{Item: item}, "u", from, nil, now)
	assert.ErrorIs(t, err, product.ErrNotNext)
	item.Process = "x"
	_, err = product.HandOn(product.Family{Item: item}, "u", from, []string{"b"}, now)
	assert.ErrorIs(t, err, product.ErrMoved)
}

func TestFinish_TheLastSubItemOpensTheParent(t *testing.T) {
	end := product.Process{ID: "d"}
	parent := product.Item{ID: "p", Process: "a", State: product.StateWaiting}
	sub := product.Item{ID: "s1", Process: "d", Parent: "p", State: product.StateOpen}
	other := product.Item{ID: "s2", Process: "e", Parent: "p", State: product.StateOpen}

	c, err := product.Finish(product.Family{Item: sub, Parent: parent, Siblings: []product.Item{sub, other}}, "u", end, now)
	require.NoError(t, err)
	assert.Len(t, c.Items, 1, "a sibling is still open")

	other.State = product.StateDone
	c, err = product.Finish(product.Family{Item: sub, Parent: parent, Siblings: []product.Item{sub, other}}, "u", end, now)
	require.NoError(t, err)
	require.Len(t, c.Items, 2)
	assert.Equal(t, product.StateOpen, c.Items[1].State)

	_, err = product.Finish(product.Family{Item: sub}, "u", product.Process{ID: "d", Next: []string{"x"}}, now)
	assert.ErrorIs(t, err, product.ErrNotFinal)
	sub.State = product.StateDone
	_, err = product.Finish(product.Family{Item: sub}, "u", end, now)
	assert.ErrorIs(t, err, product.ErrDone)
}

func TestFirst_IsTheProcessNoOtherNames(t *testing.T) {
	p, ok := product.First([]product.Process{{ID: "b"}, {ID: "a", Next: []string{"b"}}})
	require.True(t, ok)
	assert.Equal(t, "a", p.ID)
	_, ok = product.First(nil)
	assert.False(t, ok)
}

func TestPromotionAndImage(t *testing.T) {
	_, _, err := product.ImageFromDataURL("data:image/svg+xml;base64,PHN2Zz4=")
	assert.ErrorIs(t, err, product.ErrImage)
	kind, data, err := product.ImageFromDataURL("data:image/png;base64,iVBORw0KGgo=")
	require.NoError(t, err)
	assert.Equal(t, "image/png", kind)
	_, err = product.Promotion{ImageType: kind, Image: data}.Valid()
	assert.NoError(t, err)
	_, err = product.Promotion{ImageType: "image/png", Image: []byte("no")}.Valid()
	assert.ErrorIs(t, err, product.ErrImage)
	assert.False(t, product.Publishable(product.Promotion{Title: "t"}, 1))
	assert.True(t, product.Publishable(product.Promotion{Title: "t", Summary: "s"}, 1))
}
