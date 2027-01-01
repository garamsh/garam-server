// Package sealedtext seals and opens the texts the stores of any domain
// keep, under the space key of the organization or the person a text
// belongs to. A text is bound to whose it is, its row, its column and what else
// its place names, so one moved anywhere else does not open.
package sealedtext

import (
	"context"
	"errors"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/errorx"
)

// KeySpace runs a function in one transaction with the space keys. The
// function runs again where a key had to be fetched first, so what it
// leaves outside it is what its last run set.
type KeySpace interface {
	WithSpaceKeys(ctx context.Context, what string, fn func(t pgx.Tx, keys seal.Keys) error) error
}

// Place is where a text is kept.
type Place struct {
	// Org is the GRN of the organization whose space key seals it, or of
	// the person where Person is set.
	Org    string
	Person bool
	// Scope is what the keys of its kind are for, and none is Messages.
	Scope seal.Scope
	// ID is the row's, which its key is derived for, and Name stands in
	// its place for a row that is told by no UUID.
	ID   uuid.UUID
	Name string
	// Column names the column, as "table.column" does.
	Column string
	// Row is what else of the row the text is bound to, none of which
	// changes while the row is kept.
	Row string
}

// row is what the text's row is told by.
func (p Place) row() string {
	if p.Name != "" {
		return p.Name
	}
	return p.ID.String()
}

func (p Place) owner() seal.Owner { return seal.Owner{GRN: p.Org, Person: p.Person} }

// key derives the key of the text's row from space.
func (p Place) key(space seal.SpaceKey) (*seal.Page, error) {
	scope := p.Scope
	if scope == (seal.Scope{}) {
		scope = seal.Messages
	}
	return space.Derive(scope, p.row())
}

// Text is a text as its row keeps it: Plain at key version 0, Sealed
// past it.
type Text struct {
	Plain   string
	Sealed  []byte
	Version int32
}

// Kept is a text and its place.
type Kept struct {
	Place
	Text
}

// Opened is what a kept text says.
type Opened struct {
	Text string
	// Unreadable is that the text does not open where it stands, and
	// Text is empty.
	Unreadable bool
}

// Seal answers s sealed for the place at, under the latest space key.
// It answers an error, and never plaintext, where the key cannot be
// had.
func Seal(ctx context.Context, keys seal.Keys, at Place, s string) (Text, error) {
	key, err := keys.Write(ctx, at.owner())
	if err != nil {
		return Text{}, noKey(err)
	}
	row, err := at.key(key)
	if err != nil {
		return Text{}, err
	}
	sealed, err := row.SealText(seal.Place{Column: at.Column, Row: at.Row}, s)
	if err != nil {
		return Text{}, errorx.Wrap(err, "seal "+at.Column)
	}
	return Text{Sealed: sealed, Version: key.Version()}, nil
}

// Ready answers an error where the key that Seal would use at one of the
// places cannot be had. It asks for all of them first, so that one more
// run finds them all fetched.
func Ready(ctx context.Context, keys seal.Keys, places ...Place) error {
	asked := map[seal.Owner]bool{}
	var failed error
	for _, at := range places {
		if asked[at.owner()] {
			continue
		}
		asked[at.owner()] = true
		if _, err := keys.Write(ctx, at.owner()); err != nil && failed == nil {
			failed = errorx.Wrap(noKey(err), "the key of "+at.Org)
		}
	}
	return failed
}

// Word answers s as the row at the place at, of the scope Words, is to
// keep it: sealed as Seal does, or plain where what is written is not
// sealed yet.
func Word(ctx context.Context, keys seal.Keys, at Place, s string) (Text, error) {
	if !keys.SealsWords() {
		return Text{Plain: s}, nil
	}
	return Seal(ctx, keys, at, s)
}

// ErrUnreadable is a text that has to be read and does not open.
var ErrUnreadable = errorx.New(errorx.KindDataLoss, "a sealed text does not open")

// Read is Open for texts that stand for nothing where they are empty,
// as what a bot is told to do: one that does not open is an error.
func Read(ctx context.Context, keys seal.Keys, kept ...Kept) ([]string, error) {
	opened, err := Open(ctx, keys, kept...)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(opened))
	for i, o := range opened {
		if o.Unreadable {
			return nil, errorx.Wrap(ErrUnreadable, kept[i].Column+" of "+kept[i].row())
		}
		out[i] = o.Text
	}
	return out, nil
}

// noKey is err, of a key that cannot be had. One that does not open is
// unavailable and not a loss of the text's: a process given another root
// key opens none, and what is under them is as it was.
func noKey(err error) error {
	if errorx.IsKind(err, errorx.KindDataLoss) {
		return errorx.Wrap(err, "a space key does not open", errorx.KindUnavailable)
	}
	return err
}

// spaceKey is a version of somebody's key.
type spaceKey struct {
	owner   seal.Owner
	version int32
}

// Open answers what each kept text says, in their order. One that does
// not open is logged by its place and answered as Unreadable, and keeps
// none of the others back. A key that cannot be had is an error, after
// every key was asked for, so that one more run finds them all fetched.
func Open(ctx context.Context, keys seal.Keys, kept ...Kept) ([]Opened, error) {
	return open(ctx, keys, false, kept)
}

// OpenApart is Open for texts that are to keep nothing else back: where a
// key is gone or does not open, the texts under it alone are Unreadable. A
// key that is out of reach for now is an error still, and so is every key
// where the root key is.
func OpenApart(ctx context.Context, keys seal.Keys, kept ...Kept) ([]Opened, error) {
	return open(ctx, keys, true, kept)
}

func open(ctx context.Context, keys seal.Keys, apart bool, kept []Kept) ([]Opened, error) {
	held := map[spaceKey]seal.SpaceKey{}
	shut := map[spaceKey]bool{}
	var failed error
	for _, k := range kept {
		name := spaceKey{k.owner(), k.Version}
		if _, asked := held[name]; asked || k.Version == 0 {
			continue
		}
		key, err := keys.Version(ctx, k.owner(), k.Version)
		if apart && errorx.IsKind(err, errorx.KindDataLoss) {
			slog.ErrorContext(ctx, "a space key does not open", slog.String("owner", k.Org), slog.Int("version", int(k.Version)))
			shut[name], err = true, nil
		}
		if err != nil && failed == nil {
			failed = noKey(err)
		}
		held[name] = key
	}
	if failed != nil {
		return nil, failed
	}
	out := make([]Opened, len(kept))
	for i, k := range kept {
		if k.Version == 0 {
			out[i].Text = k.Plain
			continue
		}
		if shut[spaceKey{k.owner(), k.Version}] {
			out[i].Unreadable = true
			continue
		}
		row, err := k.key(held[spaceKey{k.owner(), k.Version}])
		if err != nil {
			return nil, err
		}
		plaintext, err := row.Open(seal.Place{Column: k.Column, Row: k.Row}, k.Sealed)
		switch {
		case errors.Is(err, seal.ErrSealed):
			slog.ErrorContext(ctx, "a sealed text does not open", slog.String("column", k.Column), slog.String("id", k.row()))
			out[i].Unreadable = true
		case err != nil:
			return nil, err
		default:
			out[i].Text = string(plaintext)
		}
	}
	return out, nil
}
