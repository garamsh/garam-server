package postgres

import (
	"context"
	"encoding/json"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/bot/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/sealedtext"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// KeptObject is an object as the row of a declaration or of its change
// keeps it: Plain at key version 0, and Sealed past it.
type KeptObject struct {
	// Instance and ID are the declaration's.
	Instance, ID string
	Plain        json.RawMessage
	Sealed       []byte
	Version      int32
}

func (o KeptObject) text() (sealedtext.Kept, error) {
	g, err := storedGRN(o.Instance)
	if err != nil {
		return sealedtext.Kept{}, err
	}
	return sealedtext.Kept{
		Place: declaredAt(g, o.ID),
		Text:  sealedtext.Text{Plain: string(o.Plain), Sealed: o.Sealed, Version: o.Version},
	}, nil
}

// declaredAt is where the object declared on the instance g under id is
// kept, in its declaration and in the log alike.
func declaredAt(g grn.GRN, id string) sealedtext.Place {
	return sealedtext.Place{
		Org: grn.Org(g.Organization).String(), Scope: seal.Words, Name: id, Column: bot.ColumnDeclared, Row: g.String(),
	}
}

// Object is what a row of a declaration declares.
type Object struct {
	// JSON is none for a row that holds none.
	JSON json.RawMessage
	// Unreadable is that the object does not open, and JSON is none.
	// Whoever were told that nothing is declared would take the bot down.
	Unreadable bool
}

// Opened answers what each declared object is, in their order.
func Opened(ctx context.Context, keys seal.Keys, kept ...KeptObject) ([]Object, error) {
	texts := make([]sealedtext.Kept, len(kept))
	for i, o := range kept {
		var err error
		if texts[i], err = o.text(); err != nil {
			return nil, err
		}
	}
	opened, err := sealedtext.Open(ctx, keys, texts...)
	if err != nil {
		return nil, err
	}
	out := make([]Object, len(opened))
	for i, o := range opened {
		out[i].Unreadable = o.Unreadable
		if o.Text != "" {
			out[i].JSON = json.RawMessage(o.Text)
		}
	}
	return out, nil
}

// object answers what one declaration declares, and an error where that
// does not open.
func object(ctx context.Context, keys seal.Keys, d db.BotDeclaration) (json.RawMessage, error) {
	read, err := Opened(ctx, keys, declared(d))
	if err != nil {
		return nil, err
	}
	if read[0].Unreadable {
		return nil, errorx.Wrap(sealedtext.ErrUnreadable, "declaration "+d.ID)
	}
	return read[0].JSON, nil
}

func declared(d db.BotDeclaration) KeptObject {
	return KeptObject{Instance: d.InstanceGrn, ID: d.ID, Plain: d.Object, Sealed: d.ObjectSealed, Version: d.KeyVersion}
}

// keep answers object as the rows of a write keep it. A sealed one holds
// the form the column gives an object, so that a connector is handed the
// same bytes of either.
func keep(ctx context.Context, q *db.Queries, keys seal.Keys, g grn.GRN, id string, object json.RawMessage) (KeptObject, error) {
	out := KeptObject{Instance: g.String(), ID: id}
	if object == nil || !keys.SealsWords() {
		out.Plain = object
		return out, nil
	}
	normal, err := q.NormalObject(ctx, object)
	if err != nil {
		return out, pgxerr.Classify(err, "read an object to seal", nil, nil)
	}
	text, err := sealedtext.Word(ctx, keys, declaredAt(g, id), normal)
	if err != nil {
		return out, errorx.Wrap(err, "seal what is declared")
	}
	out.Sealed, out.Version = text.Sealed, text.Version
	return out, nil
}
