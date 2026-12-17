package app

import (
	"encoding/json"
	"time"

	"github.com/garamsh/garam/lib/errorx"
)

// MaxAppKeys is how many public keys a registered app holds at once:
// the one it signs with and its successor while one is rotated in.
const MaxAppKeys = 2

// InstallationTokenPrefix opens a token of an installation, so a
// scanner recognises one.
const InstallationTokenPrefix = "garam_it_"

// The sentinels of the app keys.
var (
	ErrTooManyAppKeys = errorx.New(errorx.KindFailedPrecondition, "the app holds two keys")
	ErrAppKeyHeld     = errorx.New(errorx.KindAlreadyExists, "the app holds this key")
	ErrAppKeyNotFound = errorx.New(errorx.KindNotFound, "app key not found")
)

// ParseAppKey reads a registered app's public key as ParsePublicJWK
// does, and refuses a `kid` that is not its thumbprint: an assertion
// naming the owner's own would be refused with no reason given.
func ParseAppKey(raw []byte) (PublicKey, error) {
	key, err := ParsePublicJWK(raw)
	if err != nil {
		return PublicKey{}, err
	}
	var named struct {
		KID *string `json:"kid"`
	}
	if err := json.Unmarshal(raw, &named); err != nil {
		return PublicKey{}, ErrInvalidKey
	}
	if named.KID != nil && *named.KID != key.KID() {
		return PublicKey{}, errorx.New(errorx.KindInvalidArgument,
			"a key's kid is its RFC 7638 thumbprint, "+key.KID()+"; send that or none")
	}
	return key, nil
}

// AppKey is a public key a registered app's owner set. garam never
// holds its private half.
type AppKey struct {
	KID       string
	CreatedAt time.Time
}
