package cli

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/account"
	"github.com/garamsh/garam-server/platform/internal/photo"
	"github.com/garamsh/garam/lib/grn"
)

type erasedAccounts struct {
	account.Eraser
	err error
}

func (e erasedAccounts) Erase(context.Context, grn.GRN) error { return e.err }

type clearedPhotos struct {
	photo.Service
	times int
}

func (c *clearedPhotos) Clear(context.Context) error {
	c.times++
	return nil
}

// TestClearingPhotos_ClearsOnceAnAccountIsErased: the photo of an erased
// account does not wait for the sweep, and one not erased clears nothing.
func TestClearingPhotos_ClearsOnceAnAccountIsErased(t *testing.T) {
	photos := &clearedPhotos{}
	failed := errors.New("held")
	who := grn.GRN{}

	assert.ErrorIs(t, clearingPhotos{Eraser: erasedAccounts{err: failed}, photos: photos}.Erase(context.Background(), who), failed)
	assert.Zero(t, photos.times)
	assert.NoError(t, clearingPhotos{Eraser: erasedAccounts{}, photos: photos}.Erase(context.Background(), who))
	assert.Equal(t, 1, photos.times)
}
