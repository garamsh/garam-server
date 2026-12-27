package photo

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document/blob/memory"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

// TestSet_IsRefusedWhileEveryPlaceToDrawIsTaken: nothing is reserved for
// an upload there is no place to decode.
func TestSet_IsRefusedWhileEveryPlaceToDrawIsTaken(t *testing.T) {
	s := NewService(nil, memory.New()).(*service)
	for range MaxDrawing {
		s.drawing <- struct{}{}
	}

	_, err := s.Set(context.Background(), grn.GRN{}, nil)
	assert.ErrorIs(t, err, ErrBusy)
}

type heldBy struct {
	Repository
	held Held
}

func (r heldBy) Readable(context.Context, grn.GRN, string) (Held, error) { return r.held, nil }

// TestRead_AnObjectMovedToAnotherPersonDoesNotOpen: with the same key and
// address, the object opens for the person it was sealed for alone.
func TestRead_AnObjectMovedToAnotherPersonDoesNotOpen(t *testing.T) {
	ctx := context.Background()
	ada, bob := grn.New("root", "user", "ada"), grn.New("root", "user", "bob")
	store, key, id := memory.New(), cowork.NewFileKey(), "0123456789abcdef0123456789abcdef"
	sealed, err := cowork.SealPiece(key, piece(ada, id, 7), []byte("picture"))
	require.NoError(t, err)
	require.NoError(t, store.Put(ctx, ObjectPrefix+id, sealed))
	read := func(owner grn.GRN) error {
		_, err := NewService(heldBy{held: Held{Owner: owner, Sealing: Sealing{Key: key, Size: 7}}}, store).Read(ctx, owner, id)
		return err
	}

	require.NoError(t, read(ada))
	assert.Error(t, read(bob))
}
