package seal

import (
	"context"
	"encoding/base64"
	"strings"

	"github.com/garamsh/garam-server/platform/internal/ca"
	"github.com/garamsh/garam/lib/errorx"
)

// Root is the root key, which wraps every space key and never leaves
// what holds it. One that cannot be reached answers errorx's
// KindUnavailable, and a wrapped key that does not open KindDataLoss.
type Root interface {
	Wrap(ctx context.Context, plaintext []byte) (string, error)
	Unwrap(ctx context.Context, wrapped string) ([]byte, error)
	// Rewrap answers wrapped under the root's latest version.
	Rewrap(ctx context.Context, wrapped string) (string, error)
}

// filePrefix opens what the file root wraps, so a key wrapped by one
// root is not handed to the other.
const filePrefix = "file:v1:"

// fileBinding keeps what is wrapped here from opening as anything else
// the key-encryption key seals.
var fileBinding = []byte("cowork-space-key")

// fileRoot wraps under a key-encryption key read from a file, for
// development and tests (ADR-0356 decision 7).
type fileRoot struct{ sealer ca.Sealer }

// NewFileRoot constructs the Root that wraps with sealer.
func NewFileRoot(sealer ca.Sealer) Root { return fileRoot{sealer: sealer} }

func (r fileRoot) Wrap(ctx context.Context, plaintext []byte) (string, error) {
	sealed, err := r.sealer.Seal(ctx, fileBinding, plaintext)
	if err != nil {
		return "", err
	}
	return filePrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

func (r fileRoot) Unwrap(ctx context.Context, wrapped string) ([]byte, error) {
	encoded, ok := strings.CutPrefix(wrapped, filePrefix)
	if !ok {
		return nil, errorx.New(errorx.KindDataLoss, "cowork: the space key is wrapped by another root key than the key file's")
	}
	sealed, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, errorx.New(errorx.KindDataLoss, "cowork: the wrapped space key is not base64")
	}
	plaintext, err := r.sealer.Open(ctx, fileBinding, sealed)
	return plaintext, errorx.Wrap(err, "cowork: open under the key file", errorx.KindDataLoss)
}

func (r fileRoot) Rewrap(ctx context.Context, wrapped string) (string, error) {
	plaintext, err := r.Unwrap(ctx, wrapped)
	if err != nil {
		return "", err
	}
	return r.Wrap(ctx, plaintext)
}
