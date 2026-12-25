// Package sealedtext seals and opens the texts the stores of any domain
// keep, under the space key of the organization a text belongs to. A
// text is bound to its organization, its row, its column and what else
// its place names, so one moved anywhere else does not open.
package sealedtext

import (
	"context"
	"errors"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/document/seal"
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
	// Org is the GRN of the organization whose space key seals it.
	Org string
	// ID is the row's, which its key is derived for.
	ID uuid.UUID
	// Column names the column, as "table.column" does.
	Column string
	// Row is what else of the row the text is bound to, none of which
	// changes while the row is kept.
	Row string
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
	key, err := keys.Write(ctx, seal.Owner{GRN: at.Org})
	if err != nil {
		return Text{}, noKey(err)
	}
	row, err := key.Derive(seal.Messages, at.ID.String())
	if err != nil {
		return Text{}, err
	}
	sealed, err := row.SealText(seal.Place{Column: at.Column, Row: at.Row}, s)
	if err != nil {
		return Text{}, errorx.Wrap(err, "seal "+at.Column)
	}
	return Text{Sealed: sealed, Version: key.Version()}, nil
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

// spaceKey is a version of an organization's key.
type spaceKey struct {
	org     string
	version int32
}

// Open answers what each kept text says, in their order. One that does
// not open is logged by its place and answered as Unreadable, and keeps
// none of the others back. A key that cannot be had is an error, after
// every key was asked for, so that one more run finds them all fetched.
func Open(ctx context.Context, keys seal.Keys, kept ...Kept) ([]Opened, error) {
	held := map[spaceKey]seal.SpaceKey{}
	var failed error
	for _, k := range kept {
		name := spaceKey{k.Org, k.Version}
		if _, asked := held[name]; asked || k.Version == 0 {
			continue
		}
		key, err := keys.Version(ctx, seal.Owner{GRN: k.Org}, k.Version)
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
		row, err := held[spaceKey{k.Org, k.Version}].Derive(seal.Messages, k.ID.String())
		if err != nil {
			return nil, err
		}
		plaintext, err := row.Open(seal.Place{Column: k.Column, Row: k.Row}, k.Sealed)
		switch {
		case errors.Is(err, seal.ErrSealed):
			slog.ErrorContext(ctx, "a sealed text does not open", slog.String("column", k.Column), slog.String("id", k.ID.String()))
			out[i].Unreadable = true
		case err != nil:
			return nil, err
		default:
			out[i].Text = string(plaintext)
		}
	}
	return out, nil
}
