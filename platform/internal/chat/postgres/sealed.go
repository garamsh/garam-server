package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/chat/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/sealedtext"
)

// sealing runs fn in one transaction with the space keys. fn runs again
// where a key had to be fetched, so it sets what it leaves outside it
// anew.
func (s *Store) sealing(ctx context.Context, op string, fn func(q *db.Queries, keys seal.Keys) error) error {
	return s.sealingTx(ctx, op, func(_ pgx.Tx, q *db.Queries, keys seal.Keys) error { return fn(q, keys) })
}

// sealingTx is sealing for a fn that writes what another domain keeps in
// the same transaction.
func (s *Store) sealingTx(ctx context.Context, op string, fn func(tx pgx.Tx, q *db.Queries, keys seal.Keys) error) error {
	return s.keys.WithSpaceKeys(ctx, op, func(t pgx.Tx, keys seal.Keys) error { return fn(t, s.q.WithTx(t), keys) })
}

// messageAt is the place of a message's body: neither end of a message
// changes, and the resealing names the row alike.
func messageAt(org string, id pgtype.UUID, sender, recipient string) sealedtext.Place {
	return sealedtext.Place{Org: org, ID: id.Bytes, Column: chat.ColumnMessage, Row: sender + " " + recipient}
}

// nameAt is the place of the name a person gave a chat.
func nameAt(org string, settings pgtype.UUID) sealedtext.Place {
	return sealedtext.Place{Org: org, ID: settings.Bytes, Column: chat.ColumnChatName}
}

// written is the message p with body sealed, its identifier drawn here
// since its key is derived for it. A key may have to be waited for, so
// this comes before the lock of the organization's chat.
func written(ctx context.Context, keys seal.Keys, body string, p db.InsertMessageParams) (db.InsertMessageParams, error) {
	p.ID = pgtype.UUID{Bytes: uuid.New(), Valid: true}
	text, err := sealedtext.Seal(ctx, keys, messageAt(p.OrgGrn, p.ID, p.SenderGrn, p.RecipientGrn), body)
	p.Body, p.BodySealed, p.KeyVersion = text.Plain, text.Sealed, text.Version
	return p, err
}

// quote is the message a reply names, from sender and saying quoted,
// nil where the reply names none or it does not open. said is what the
// reply itself says.
func quote(sender string, quoted sealedtext.Opened, replier string, said sealedtext.Opened) *chat.Quote {
	if sender == "" || quoted.Unreadable {
		return nil
	}
	return &chat.Quote{Sender: sender, Body: quoted.Text, Again: sender == replier && !said.Unreadable && quoted.Text == said.Text}
}

// repeat is a message that only says again what it replies to.
type repeat struct {
	id, repliedTo pgtype.UUID
	sender, body  string
}

// behindAtOnce is how far one read goes back behind a message said
// again.
const behindAtOnce = 32

// behind answers what each of the messages said again quotes, by its
// identifier: the first message behind it that it does not only say
// again, through every earlier time it was said (garam ADR-0418). One
// with none behind it, or behind one that does not open, has no entry.
func behind(ctx context.Context, q *db.Queries, keys seal.Keys, org string, again []repeat) (map[string]*chat.Said, error) {
	out := map[string]*chat.Said{}
	read := map[pgtype.UUID]db.MessagesBehindRow{}
	opened := map[pgtype.UUID]sealedtext.Opened{}
	for len(again) > 0 {
		ids := make([]pgtype.UUID, len(again))
		for i, r := range again {
			ids[i] = r.repliedTo
		}
		rows, err := q.MessagesBehind(ctx, db.MessagesBehindParams{OrgGrn: org, Ids: ids, Length: behindAtOnce})
		if err != nil {
			return nil, pgxerr.Classify(err, "read what messages said again quote", nil, nil)
		}
		kept := make([]sealedtext.Kept, len(rows))
		for i, r := range rows {
			kept[i] = sealedtext.Kept{
				Place: messageAt(org, r.ID, r.SenderGrn, r.RecipientGrn),
				Text:  sealedtext.Text{Plain: r.Body, Sealed: r.BodySealed, Version: r.KeyVersion},
			}
		}
		texts, err := sealedtext.Open(ctx, keys, kept...)
		if err != nil {
			return nil, err
		}
		for i, r := range rows {
			read[r.ID], opened[r.ID] = r, texts[i]
		}
		var further []repeat
		for _, r := range again {
			asked := r.repliedTo
			for r.repliedTo.Valid {
				m, ok := read[r.repliedTo]
				if !ok {
					if r.repliedTo != asked {
						further = append(further, r)
					}
					break
				}
				text := opened[m.ID]
				if text.Unreadable {
					break
				}
				if m.SenderGrn != r.sender || text.Text != r.body {
					out[uuidString(r.id)] = &chat.Said{Sender: m.SenderGrn, Body: text.Text}
					break
				}
				r.repliedTo = m.RepliedTo
			}
		}
		again = further
	}
	return out, nil
}

// quotedRunes is the most of a quoted message a page carries.
const quotedRunes = 200

// cut is the first quotedRunes characters of s.
func cut(s string) string {
	n := 0
	for i := range s {
		if n == quotedRunes {
			return s[:i]
		}
		n++
	}
	return s
}
