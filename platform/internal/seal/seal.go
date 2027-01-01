// Package seal seals what a Cowork page stores (ADR-0356 decision 7,
// ADR-0379). An owner, an organization or a person, has a space key; a
// page's key is derived from it and never stored; and every value is
// sealed under its page's key, bound to the owner, the page, the
// column, the row and the version of the space key, so one moved
// anywhere else does not open.
package seal

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/garamsh/garam/lib/errorx"
)

const (
	// keySize is the length of a space key and of a page's.
	keySize = 32
	// format is the first byte of every sealed value.
	format = 1
	// headerSize is the format and the version of the space key.
	headerSize = 1 + 4
	nonceSize  = 12
	tagSize    = 16
	// Overhead is how much longer a sealed value is than what it holds.
	Overhead = headerSize + nonceSize + tagSize
)

// Scope is what a derived key is of. Each has its own strings, so no key
// of one opens a value of another.
type Scope struct {
	// Info begins the string the key is derived from, before the id.
	Info string
	// Value begins every binding of the values sealed under it.
	Value string
}

// The scopes of the derived keys.
var (
	// Pages are Cowork's pages and the copies people share.
	Pages = Scope{Info: "garam cowork page 1", Value: "garam cowork value 1"}
	// Conversations are a person's chats with a bot, whose key seals what
	// the bot does for a turn (ADR-0418 decision 2).
	Conversations = Scope{Info: "garam chat conversation 1", Value: "garam chat value 1"}
	// Webhooks are the addresses that start a person's automations, whose
	// key seals the secret and what the requests there say.
	Webhooks = Scope{Info: "garam webhook 1", Value: "garam webhook value 1"}
	// WorkNames are the names the bots of a person's PC gave their works
	// (ADR-0418 decision 11). No row is written any more (ADR-0472).
	WorkNames = Scope{Info: "garam bot work name 1", Value: "garam bot work name value 1"}
	// Messages are what people and bots write to one another, each row
	// under a key of its own.
	Messages = Scope{Info: "garam message 1", Value: "garam message value 1"}
	// Words are what bots are told to be and do, what is declared for a
	// cluster's bot and the words of an order, each row under a key of
	// its own (ADR-0479 decision 14).
	Words = Scope{Info: "garam words 1", Value: "garam words value 1"}
	// Drafts are the keys a person's browser seals unsaved writing with,
	// each row under a key of its own (ADR-0440).
	Drafts = Scope{Info: "garam cowork draft key 1", Value: "garam cowork draft key value 1"}
	// Tasks are an organization's tasks and what is said of them, whose
	// rows are sealed under a key of each task (ADR-0467 decision 5).
	Tasks = Scope{Info: "garam task 1", Value: "garam task value 1"}
	// KeptSecrets are the answers kept for a person to take, each row
	// under a key of its own (ADR-0473 decision 8).
	KeptSecrets = Scope{Info: "garam kept secret 1", Value: "garam kept secret value 1"}
	// Emails are an organization's email: the addresses of its bots, and
	// the value its digests are keyed by (ADR-0476 decision 11).
	Emails = Scope{Info: "garam email 1", Value: "garam email value 1"}
	// Photos are the keys people's photos are sealed with, each under a
	// key of its own (ADR-0457).
	Photos = Scope{Info: "garam user photo key 1", Value: "garam user photo key value 1"}
	// Exports are the keys the files of a company's data are sealed with,
	// each under a key of its own (ADR-0479 decision 7).
	Exports = Scope{Info: "garam org export key 1", Value: "garam org export key value 1"}
	// StaffGrants are the reasons for which an owner lets garam's staff
	// read (ADR-0479 decision 10).
	StaffGrants = Scope{Info: "garam staff grant 1", Value: "garam staff grant value 1"}
	// AccessPages are the tokens of the pages of an organization's
	// access log, sealed under a key of the organization (ADR-0473
	// decision 15).
	AccessPages = Scope{Info: "garam access log page 1", Value: "garam access log page value 1"}
)

// ErrSealed is a value that does not open where it stands: it was
// changed, moved from another place, or sealed under another key.
var ErrSealed = errorx.New(errorx.KindDataLoss, "cowork: a sealed value does not open where it stands")

// ErrText is text a text column would refuse.
var ErrText = errorx.New(errorx.KindInvalidArgument, "cowork: text holds a character that is not kept")

// Owner is whose space key seals a page: an organization, or a person
// for the copies of the personal pages they share.
type Owner struct {
	GRN    string
	Person bool
}

// SpaceKey is one version of an owner's space key. It prints as its
// version alone.
type SpaceKey struct {
	owner   Owner
	version int32
	key     [keySize]byte
}

// Version is the version the key's sealed values name.
func (k SpaceKey) Version() int32 { return k.version }

// Format implements fmt.Formatter, so no verb prints the key.
func (k SpaceKey) Format(s fmt.State, _ rune) {
	_, _ = fmt.Fprintf(s, "space key version %d", k.version)
}

// Page derives the key of the page id.
func (k SpaceKey) Page(id string) (*Page, error) {
	return k.Derive(Pages, id)
}

// Derive derives the key of id in the scope, which seals and opens its
// values as a Page does a page's.
func (k SpaceKey) Derive(scope Scope, id string) (*Page, error) {
	key, err := hkdf.Key(sha256.New, k.key[:], nil, scope.Info+id, keySize)
	if err != nil {
		return nil, errorx.Wrap(err, "cowork: page key", errorx.KindInternal)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errorx.Wrap(err, "cowork: page key", errorx.KindInternal)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errorx.Wrap(err, "cowork: page key", errorx.KindInternal)
	}
	return &Page{owner: k.owner, version: k.version, id: id, value: scope.Value, aead: aead}, nil
}

// Page seals and opens the values of one page under one version of its
// owner's space key.
type Page struct {
	owner   Owner
	version int32
	id      string
	// value is what every binding of its values begins with.
	value string
	aead  cipher.AEAD
}

// ID is the page's.
func (p *Page) ID() string { return p.id }

// Version is the version of the space key the page's key comes from.
func (p *Page) Version() int32 { return p.version }

// Place is where a value stands: its column, and which of the page's
// rows there holds it, empty where the page has one.
type Place struct {
	Column string
	Row    string
}

// Seal answers plaintext sealed for the place at.
func (p *Page) Seal(at Place, plaintext []byte) ([]byte, error) {
	out := make([]byte, headerSize+nonceSize, len(plaintext)+Overhead)
	out[0] = format
	binary.BigEndian.PutUint32(out[1:], uint32(p.version))
	nonce := out[headerSize:]
	if _, err := rand.Read(nonce); err != nil {
		return nil, errorx.Wrap(err, "cowork: nonce", errorx.KindInternal)
	}
	return p.aead.Seal(out, nonce, plaintext, p.binding(at)), nil
}

// SealText is Seal for text. It refuses with ErrText what a text column
// would, since a release gone back to reads the plaintext from one.
func (p *Page) SealText(at Place, s string) ([]byte, error) {
	if !utf8.ValidString(s) || strings.IndexByte(s, 0) >= 0 {
		return nil, ErrText
	}
	return p.Seal(at, []byte(s))
}

// Open answers what sealed holds, ErrSealed where it was not sealed for
// the place at of this page under this version.
func (p *Page) Open(at Place, sealed []byte) ([]byte, error) {
	if len(sealed) < Overhead || sealed[0] != format || binary.BigEndian.Uint32(sealed[1:]) != uint32(p.version) {
		return nil, ErrSealed
	}
	body := sealed[headerSize:]
	// Appended to an empty slice, so what holds nothing is not nil,
	// which a column would keep as NULL.
	plaintext, err := p.aead.Open([]byte{}, body[:nonceSize], body[nonceSize:], p.binding(at))
	if err != nil {
		return nil, ErrSealed
	}
	return plaintext, nil
}

// binding is what a value is authenticated beside: each part behind its
// length, so no two places share one.
func (p *Page) binding(at Place) []byte {
	parts := [...]string{p.value, p.owner.GRN, p.id, at.Column, at.Row}
	size := 4
	for _, part := range parts {
		size += 4 + len(part)
	}
	out := make([]byte, 0, size)
	for _, part := range parts {
		out = binary.BigEndian.AppendUint32(out, uint32(len(part)))
		out = append(out, part...)
	}
	return binary.BigEndian.AppendUint32(out, uint32(p.version))
}

// Keys answers the space keys a transaction reads and writes under.
type Keys interface {
	// Write answers the key owner's writes seal under, made where the
	// owner has none, and holds its version until the transaction ends.
	Write(ctx context.Context, owner Owner) (SpaceKey, error)
	// Version answers a version of owner's key.
	Version(ctx context.Context, owner Owner, version int32) (SpaceKey, error)
	// SealsWords is whether what is written of the scope Words is sealed
	// ([Keyring.SealingWords]).
	SealsWords() bool
}

// PageKeys answers the keys of one scope's pages, for a caller that is
// to derive no other key from a space's.
type PageKeys interface {
	// Write answers the key of id that owner's writes seal under, as
	// [Keys.Write] has it.
	Write(ctx context.Context, owner Owner, id string) (*Page, error)
	// Version answers the key of id under a version of owner's key.
	Version(ctx context.Context, owner Owner, version int32, id string) (*Page, error)
}
