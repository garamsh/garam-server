package blob

import (
	"context"
	"errors"

	"github.com/garamsh/garam/lib/errorx"
)

// errWriterClosed is a write to an UnsizedWriter past its end.
var errWriterClosed = errorx.New(errorx.KindInternal, "blob: a write to an unsized file that has ended")

// UnsizedWriter seals what is written to it in pieces and stores each as
// one object, holding one piece in memory. After an error it stores no
// more, and what it stored is no whole file: only Close writes the piece
// that ends one.
type UnsizedWriter struct {
	ctx   context.Context
	store Store
	key   UnsizedKey
	next  UnsizedPiece
	// name answers the object the piece of that number goes to.
	name func(ctx context.Context, number int) (string, error)

	held []byte
	size int64
	err  error
}

// NewUnsizedWriter constructs the writer of one try at the file. Before
// each piece it asks name for the object to store it in, so its caller
// has kept that name before the store may hold the object. ctx bounds
// every write.
func NewUnsizedWriter(ctx context.Context, store Store, key UnsizedKey, file string, try int,
	name func(ctx context.Context, number int) (string, error),
) *UnsizedWriter {
	return &UnsizedWriter{
		ctx: ctx, store: store, key: key, next: UnsizedPiece{File: file, Try: try}, name: name,
		held: make([]byte, 0, UnsizedPieceSize),
	}
}

// Write implements io.Writer.
func (w *UnsizedWriter) Write(p []byte) (int, error) {
	written := 0
	for len(p) > 0 && w.err == nil {
		// A full piece is stored once more follows, since until then it
		// may be the last.
		if len(w.held) == UnsizedPieceSize {
			w.storeHeld(false)
			continue
		}
		n := min(len(p), UnsizedPieceSize-len(w.held))
		w.held = append(w.held, p[:n]...)
		p, written = p[n:], written+n
	}
	return written, w.err
}

// Close stores the last piece, which an empty file has too. Closing a
// writer that failed answers its error again.
func (w *UnsizedWriter) Close() error {
	if w.err != nil {
		if errors.Is(w.err, errWriterClosed) {
			return nil
		}
		return w.err
	}
	w.storeHeld(true)
	if w.err != nil {
		return w.err
	}
	w.err = errWriterClosed
	return nil
}

// Size is the bytes of the pieces stored so far, before their sealing.
func (w *UnsizedWriter) Size() int64 { return w.size }

// Pieces is how many pieces are stored so far.
func (w *UnsizedWriter) Pieces() int { return w.next.Number }

// storeHeld stores the piece held and keeps why it did not.
func (w *UnsizedWriter) storeHeld(last bool) {
	w.err = func() error {
		piece := w.next
		piece.Last = last
		var err error
		if piece.Object, err = w.name(w.ctx, piece.Number); err != nil {
			return err
		}
		sealed, err := piece.Seal(w.key, w.held)
		if err != nil {
			return err
		}
		if err := w.store.Put(w.ctx, piece.Object, sealed); err != nil {
			return errorx.Wrap(err, "store a piece of an unsized file")
		}
		return nil
	}()
	if w.err == nil {
		w.size += int64(len(w.held))
		w.next.Number++
		w.held = w.held[:0]
	}
}
