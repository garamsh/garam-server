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

// Objects answers what each declared object is, in their order, and none
// for a row that holds none. One that does not open is an error: whoever
// was told that nothing is declared would take the bot down.
func Objects(ctx context.Context, keys seal.Keys, kept ...KeptObject) ([]json.RawMessage, error) {
	texts := make([]sealedtext.Kept, len(kept))
	for i, o := range kept {
		var err error
		if texts[i], err = o.text(); err != nil {
			return nil, err
		}
	}
	read, err := sealedtext.Read(ctx, keys, texts...)
	if err != nil {
		return nil, err
	}
	out := make([]json.RawMessage, len(read))
	for i, text := range read {
		if text != "" {
			out[i] = json.RawMessage(text)
		}
	}
	return out, nil
}

// object answers what one declaration declares.
func object(ctx context.Context, keys seal.Keys, d db.BotDeclaration) (json.RawMessage, error) {
	read, err := Objects(ctx, keys, declared(d))
	if err != nil {
		return nil, err
	}
	return read[0], nil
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
