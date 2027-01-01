package blob

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"

	"github.com/garamsh/garam/lib/errorx"
)

// UnsizedPieceSize is the bytes of each piece of an unsized file but the
// last, which holds what is left: as many as a piece of a Cowork file.
const UnsizedPieceSize = 4 << 20

// The refusals of a piece of an unsized file.
var (
	// ErrPieceSize is a piece of a length its place does not hold.
	ErrPieceSize = errorx.New(errorx.KindInvalidArgument, "blob: a piece of an unsized file is not of the length its place holds")
	// ErrPieceDamaged is a piece that is not the one its place names.
	ErrPieceDamaged = errorx.New(errorx.KindDataLoss, "blob: a piece of an unsized file does not open")
)

// UnsizedKey seals the pieces of one try at one unsized file, and no
// other's. Its keeper keeps it sealed.
type UnsizedKey [32]byte

// NewUnsizedKey is a random key for a new try.
func NewUnsizedKey() UnsizedKey {
	var k UnsizedKey
	// Read never fails; it ends the program where the system gives no
	// randomness.
	_, _ = rand.Read(k[:])
	return k
}

// UnsizedPiece names the place a piece of an unsized file is sealed to
// (ADR-0479 decision 7): a file whose size is known only at its end. In
// the place of the size and the count, a piece says whether it is the
// last, so a file cut short does not open to its end. A sealed piece
// opens at that place alone, and never as a piece of a Cowork file.
type UnsizedPiece struct {
	// File is the file's ID, and Try which time it is made, from 1.
	File string
	Try  int
	// Number is the piece's, from 0.
	Number int
	// Object is the one it is stored in, which is new for every write.
	Object string
	Last   bool
}

// Seal seals the bytes of the piece with AES-256-GCM under a random
// nonce, which leads the answer. Every piece but the last is whole, and
// any other length is [ErrPieceSize].
func (p UnsizedPiece) Seal(key UnsizedKey, plain []byte) ([]byte, error) {
	if !p.holds(len(plain)) {
		return nil, ErrPieceSize
	}
	aead, err := unsizedAEAD(key)
	if err != nil {
		return nil, err
	}
	return aead.Seal(nil, nil, plain, p.data()), nil
}

// Open opens what [UnsizedPiece.Seal] sealed for the same place under
// the same key, and answers [ErrPieceDamaged] for anything else.
func (p UnsizedPiece) Open(key UnsizedKey, sealed []byte) ([]byte, error) {
	aead, err := unsizedAEAD(key)
	if err != nil {
		return nil, err
	}
	plain, err := aead.Open(nil, nil, sealed, p.data())
	if err != nil || !p.holds(len(plain)) {
		return nil, ErrPieceDamaged
	}
	return plain, nil
}

// holds says whether the piece may be n bytes long.
func (p UnsizedPiece) holds(n int) bool {
	return n == UnsizedPieceSize || p.Last && n < UnsizedPieceSize
}

func unsizedAEAD(key UnsizedKey) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, errorx.Wrap(err, "blob: the key of an unsized file", errorx.KindInternal)
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, errorx.Wrap(err, "blob: the key of an unsized file", errorx.KindInternal)
	}
	return aead, nil
}

// data is what a piece is authenticated beside. Each string is led by
// its length, so no two places write the same bytes.
func (p UnsizedPiece) data() []byte {
	b := []byte("garam-unsized-piece/1")
	for _, s := range []string{p.File, p.Object} {
		b = binary.BigEndian.AppendUint64(b, uint64(len(s)))
		b = append(b, s...)
	}
	for _, n := range []int{p.Try, p.Number} {
		b = binary.BigEndian.AppendUint64(b, uint64(n))
	}
	if p.Last {
		return append(b, 1)
	}
	return append(b, 0)
}
