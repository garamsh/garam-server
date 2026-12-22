package transit

import (
	"context"
	"encoding/base64"
	"strings"

	"github.com/garamsh/garam/lib/errorx"
)

// The operations that take a ciphertext.
const (
	opDecrypt = "decrypt"
	opRewrap  = "rewrap"
)

// wrappedPrefix opens every ciphertext Transit answers.
const wrappedPrefix = "vault:v"

// Root wraps keys with one Transit key, which never leaves OpenBao. It
// is the Cowork's root key (ADR-0356 decision 7, ADR-0379).
type Root struct{ key *transitKey }

// NewRoot parses settings into a Root. It reaches nothing remote, as
// New does.
func NewRoot(s Settings) (*Root, error) {
	key, err := newTransitKey(s)
	if err != nil {
		return nil, err
	}
	return &Root{key: key}, nil
}

type ciphertext struct {
	Ciphertext string `json:"ciphertext"`
}

// Wrap answers plaintext encrypted under the key's latest version.
func (r *Root) Wrap(ctx context.Context, plaintext []byte) (string, error) {
	return r.wrapped(ctx, "encrypt", map[string]string{"plaintext": base64.StdEncoding.EncodeToString(plaintext)})
}

// Rewrap answers wrapped under the key's latest version. What it holds
// stays inside OpenBao.
func (r *Root) Rewrap(ctx context.Context, wrapped string) (string, error) {
	return r.wrapped(ctx, opRewrap, ciphertext{Ciphertext: wrapped})
}

func (r *Root) wrapped(ctx context.Context, op string, body any) (string, error) {
	var answer ciphertext
	if err := r.key.call(ctx, op, op+"/"+r.key.key, body, &answer); err != nil {
		return "", err
	}
	if !strings.HasPrefix(answer.Ciphertext, wrappedPrefix) {
		return "", errorx.New(errorx.KindInternal, "transit: "+op+": answer carries no ciphertext")
	}
	return answer.Ciphertext, nil
}

// Unwrap answers what wrapped holds.
func (r *Root) Unwrap(ctx context.Context, wrapped string) ([]byte, error) {
	if !strings.HasPrefix(wrapped, wrappedPrefix) {
		return nil, errorx.New(errorx.KindDataLoss, "transit: decrypt: the key was not wrapped by Transit")
	}
	var answer struct {
		Plaintext string `json:"plaintext"`
	}
	if err := r.key.call(ctx, opDecrypt, opDecrypt+"/"+r.key.key, ciphertext{Ciphertext: wrapped}, &answer); err != nil {
		return nil, err
	}
	plaintext, err := base64.StdEncoding.DecodeString(answer.Plaintext)
	if err != nil || len(plaintext) == 0 {
		// The cause would name what was answered.
		return nil, errorx.New(errorx.KindInternal, "transit: decrypt: answer carries no plaintext")
	}
	return plaintext, nil
}
