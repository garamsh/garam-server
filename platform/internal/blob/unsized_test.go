package blob_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/blob"
	"github.com/garamsh/garam-server/platform/internal/blob/memory"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
)

const file = "0197a0c0-0000-7000-8000-000000000001"

// stored is one try at a file, with the objects its pieces are in.
type stored struct {
	store   *memory.Store
	key     blob.UnsizedKey
	objects []string
}

func write(t *testing.T, data []byte, chunk int) stored {
	t.Helper()
	s := stored{store: memory.New(), key: blob.NewUnsizedKey()}
	w := blob.NewUnsizedWriter(context.Background(), s.store, s.key, file, 1, func(_ context.Context, number int) (string, error) {
		require.Equal(t, len(s.objects), number)
		s.objects = append(s.objects, fmt.Sprintf("object-%d", number))
		return s.objects[number], nil
	})
	for part := range slices.Chunk(data, chunk) {
		n, err := w.Write(part)
		require.NoError(t, err)
		require.Equal(t, len(part), n)
	}
	require.NoError(t, w.Close())
	require.NoError(t, w.Close(), "a second Close changes nothing")
	assert.Equal(t, int64(len(data)), w.Size())
	assert.Equal(t, len(s.objects), w.Pieces())
	return s
}

// read opens the pieces in objects as a whole file of the try.
func (s stored) read(t *testing.T, objects []string) ([]byte, error) {
	t.Helper()
	var out []byte
	for i, object := range objects {
		sealed, err := s.store.Get(context.Background(), object)
		require.NoError(t, err)
		plain, err := blob.UnsizedPiece{File: file, Try: 1, Number: i, Object: object, Last: i == len(objects)-1}.Open(s.key, sealed)
		if err != nil {
			return out, err
		}
		out = append(out, plain...)
	}
	return out, nil
}

func random(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	_, err := rand.Read(b)
	require.NoError(t, err)
	return b
}

func TestUnsizedWriter_WritesWhatOpensToItsEnd(t *testing.T) {
	const piece = blob.UnsizedPieceSize
	for name, test := range map[string]struct{ size, chunk, pieces int }{
		"nothing":                  {0, 1, 1},
		"less than a piece":        {10, 3, 1},
		"one piece to its brim":    {piece, piece, 1},
		"one byte past a piece":    {piece + 1, 1 << 20, 2},
		"two pieces to their brim": {2 * piece, 3 << 20, 2},
		"in one write":             {2*piece + 5, 3 * piece, 3},
	} {
		t.Run(name, func(t *testing.T) {
			data := random(t, test.size)
			s := write(t, data, test.chunk)
			require.Len(t, s.objects, test.pieces)
			got, err := s.read(t, s.objects)
			require.NoError(t, err)
			assert.True(t, bytes.Equal(data, got), "the bytes are the ones written")
			for _, object := range s.objects {
				sealed, err := s.store.Get(context.Background(), object)
				require.NoError(t, err)
				if test.size > 0 {
					assert.False(t, bytes.Contains(sealed, data[:min(10, len(data))]), "a piece is stored sealed")
				}
			}
		})
	}
}

func TestUnsizedPiece_AFileCutShortDoesNotOpenToItsEnd(t *testing.T) {
	s := write(t, random(t, 2*blob.UnsizedPieceSize+1), 1<<20)
	_, err := s.read(t, s.objects)
	require.NoError(t, err)
	for n := 1; n < len(s.objects); n++ {
		got, err := s.read(t, s.objects[:n])
		require.ErrorIs(t, err, blob.ErrPieceDamaged, "%d of its pieces", n)
		assert.Len(t, got, (n-1)*blob.UnsizedPieceSize)
	}
}

func TestUnsizedPiece_OpensAtItsPlaceAlone(t *testing.T) {
	at := blob.UnsizedPiece{File: file, Try: 1, Number: 3, Object: "object", Last: true}
	key, plain := blob.NewUnsizedKey(), []byte("a piece")
	sealed, err := at.Seal(key, plain)
	require.NoError(t, err)
	got, err := at.Open(key, sealed)
	require.NoError(t, err)
	require.Equal(t, plain, got)

	for name, other := range map[string]blob.UnsizedPiece{
		"another file":   {File: "other", Try: 1, Number: 3, Object: "object", Last: true},
		"another try":    {File: file, Try: 2, Number: 3, Object: "object", Last: true},
		"another number": {File: file, Try: 1, Number: 4, Object: "object", Last: true},
		"another object": {File: file, Try: 1, Number: 3, Object: "other", Last: true},
		"not the last":   {File: file, Try: 1, Number: 3, Object: "object"},
	} {
		_, err := other.Open(key, sealed)
		assert.ErrorIs(t, err, blob.ErrPieceDamaged, name)
	}
	_, err = at.Open(blob.NewUnsizedKey(), sealed)
	assert.ErrorIs(t, err, blob.ErrPieceDamaged, "another key")
	sealed[len(sealed)-1] ^= 1
	_, err = at.Open(key, sealed)
	assert.ErrorIs(t, err, blob.ErrPieceDamaged, "a changed byte")
}

func TestUnsizedPiece_IsNoPieceOfACoworkFile(t *testing.T) {
	key, plain := blob.NewUnsizedKey(), []byte("a piece")
	at := blob.UnsizedPiece{File: file, Try: 1, Object: "object", Last: true}
	sealed, err := at.Seal(key, plain)
	require.NoError(t, err)
	of := cowork.Piece{File: file, Size: int64(len(plain)), Object: "object"}
	_, err = cowork.OpenPiece(cowork.FileKey(key), of, sealed)
	assert.ErrorIs(t, err, cowork.ErrPieceDamaged)

	pages, err := cowork.SealPiece(cowork.FileKey(key), of, plain)
	require.NoError(t, err)
	_, err = at.Open(key, pages)
	assert.ErrorIs(t, err, blob.ErrPieceDamaged)
	_, err = cowork.OpenPiece(cowork.FileKey(key), of, pages)
	assert.NoError(t, err, "it opens as what it is")
}

func TestUnsizedPiece_RefusesALengthItsPlaceDoesNotHold(t *testing.T) {
	key := blob.NewUnsizedKey()
	for name, test := range map[string]struct {
		last bool
		size int
		want error
	}{
		"a short one that is not the last": {false, 10, blob.ErrPieceSize},
		"one past the size":                {true, blob.UnsizedPieceSize + 1, blob.ErrPieceSize},
		"a whole one that is not the last": {false, blob.UnsizedPieceSize, nil},
		"a short last one":                 {true, 10, nil},
	} {
		_, err := blob.UnsizedPiece{File: file, Try: 1, Object: "object", Last: test.last}.Seal(key, make([]byte, test.size))
		assert.ErrorIs(t, err, test.want, name)
	}
}

func TestUnsizedWriter_StopsAtTheFirstFailure(t *testing.T) {
	away := errorx.New(errorx.KindUnavailable, "the database is away")
	store := memory.New()
	asked := 0
	w := blob.NewUnsizedWriter(context.Background(), store, blob.NewUnsizedKey(), file, 1, func(context.Context, int) (string, error) {
		if asked++; asked == 2 {
			return "", away
		}
		return "object", nil
	})
	_, err := w.Write(make([]byte, 3*blob.UnsizedPieceSize))
	require.ErrorIs(t, err, away)
	_, err = w.Write([]byte("more"))
	require.ErrorIs(t, err, away)
	require.ErrorIs(t, w.Close(), away, "a file that failed does not end")
	assert.Equal(t, 2, asked)
	assert.Equal(t, 1, w.Pieces())
}
