package device

import (
	"context"
	"encoding/base64"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// A reader token is what a phone's notification extension reads with:
// it reads what the phone was to be woken for and opens nothing else.
const (
	// ReaderPrefix keeps one from being taken for any other token.
	ReaderPrefix = "grm_reader_"
	readerLasts  = 30 * 24 * time.Hour
	// What one read answers, and how often a phone is read for.
	readAtMost      = 5
	readCharsAtMost = 262_144
	readsAMinute    = 30
)

var (
	// ErrReaderRefused is a reader token asked for what is no phone.
	ErrReaderRefused = errorx.NewWithReason(errorx.KindInvalidArgument,
		errorx.Reason{Code: "remote.reader"}, "a reader token is given to a phone alone")
	// ErrReaderOver is a token that reads nothing: one that ended, was
	// replaced, or never was.
	ErrReaderOver = errorx.New(errorx.KindUnauthenticated, "no reader token")
	// ErrReadTooOften is a phone read for past its bound.
	ErrReadTooOften = errorx.New(errorx.KindResourceExhausted, "read too often; try again in a minute")
	// ErrNotServed is a token of an account that is not served the
	// routes.
	ErrNotServed = errorx.New(errorx.KindNotFound, "the account is not served")
)

// Reader is the phone a token reads for, and which read of this minute
// this is.
type Reader struct {
	Owner  grn.GRN
	Device remote.Hash
	Reads  int32
}

// OpenReader gives the phone id, which session claimed, a reader token
// that hashes to hash, in place of the one before, and answers when it
// ends.
func (s *Service) OpenReader(
	ctx context.Context, owner grn.GRN, session string, id remote.Hash, hash string,
) (time.Time, error) {
	return s.store.PutReader(ctx, owner, session, id, hash, readerLasts)
}

// ReadWoken answers what the phone whose token hashes to hash was to be
// woken for, the newest first, as much as one read holds. It changes
// nothing of what waits. It refuses a phone of an account that served
// does not answer true for.
func (s *Service) ReadWoken(
	ctx context.Context, hash string, served func(owner grn.GRN) bool,
) ([]remote.Envelope, error) {
	reader, err := s.store.CountRead(ctx, hash, readsAMinute)
	if err != nil {
		return nil, err
	}
	if !served(reader.Owner) {
		return nil, ErrNotServed
	}
	if reader.Reads > readsAMinute {
		return nil, ErrReadTooOften
	}
	woken, err := s.store.Woken(ctx, reader.Owner, reader.Device, readAtMost)
	if err != nil {
		return nil, err
	}
	return woken[:fitting(woken)], nil
}

// fitting is how many of envelopes, from the first, one read holds,
// counted as the characters they are sent as.
func fitting(envelopes []remote.Envelope) int {
	chars := 0
	for i, e := range envelopes {
		for _, part := range [][]byte{e.Head, e.Signature, e.Ciphertext} {
			chars += base64.RawURLEncoding.EncodedLen(len(part))
		}
		if chars > readCharsAtMost {
			return i
		}
	}
	return len(envelopes)
}
