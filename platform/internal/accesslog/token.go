package accesslog

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"encoding/json"
	"io"
	"time"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/errorx"
)

// Token is what the next page is read by. It is sealed under the
// organization's key, so it cannot be read or altered, and one made
// under a key since replaced does not open.
type Token struct {
	// Digest is of the conditions of the first page.
	Digest []byte `json:"d"`
	// From and To are the time the first page read, From zero where it
	// went back as far as is kept.
	From time.Time `json:"f,omitzero"`
	To   time.Time `json:"t"`
	// After is the last line answered.
	After Position `json:"a"`
	// Found and Held are what `q` found.
	Found []string `json:"n,omitempty"`
	Held  []string `json:"h,omitempty"`
	// More says that `q` matched more things than were found.
	More bool `json:"m,omitempty"`
}

// maxToken bounds what a token holds once opened.
const maxToken = 64 << 10

var tokenPlace = seal.Place{Column: "access_log_token"}

// Seal answers t as the text a caller sends back.
func (t Token) Seal(page *seal.Page) (string, error) {
	plain, err := json.Marshal(t)
	if err != nil {
		return "", errorx.Wrap(err, "encode page token", errorx.KindInternal)
	}
	var packed bytes.Buffer
	w, err := flate.NewWriter(&packed, flate.BestCompression)
	if err != nil {
		return "", errorx.Wrap(err, "compress page token", errorx.KindInternal)
	}
	if _, err := w.Write(plain); err != nil {
		return "", errorx.Wrap(err, "compress page token", errorx.KindInternal)
	}
	if err := w.Close(); err != nil {
		return "", errorx.Wrap(err, "compress page token", errorx.KindInternal)
	}
	sealed, err := page.Seal(tokenPlace, packed.Bytes())
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(sealed), nil
}

// OpenToken answers what s holds, refusing with [listfilter.ErrToken]
// one that page did not seal.
func OpenToken(page *seal.Page, s string) (Token, error) {
	sealed, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return Token{}, listfilter.ErrToken
	}
	packed, err := page.Open(tokenPlace, sealed)
	if err != nil {
		return Token{}, listfilter.ErrToken
	}
	plain, err := io.ReadAll(io.LimitReader(flate.NewReader(bytes.NewReader(packed)), maxToken))
	if err != nil {
		return Token{}, listfilter.ErrToken
	}
	var t Token
	if err := json.Unmarshal(plain, &t); err != nil {
		return Token{}, listfilter.ErrToken
	}
	return t, nil
}
