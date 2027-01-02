package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/agentemail/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// dueAtOnce is the most sends one pass of the sweep takes.
const dueAtOnce = 100

// Due implements agentemail.Sends.
func (s *Sends) Due(ctx context.Context) ([]agentemail.DueSend, error) {
	now := s.now()
	rows, err := db.New(s.pool).DueSends(ctx, db.DueSendsParams{
		LapsedBefore: at(now.Add(-agentemail.LapsesAfter)), LostBefore: at(now.Add(-agentemail.LostAfter)),
		LookedAfter: at(now.Add(-agentemail.LookedWithin)),
		Most:        dueAtOnce,
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "list the sends that are due", nil, nil)
	}
	out := make([]agentemail.DueSend, 0, len(rows))
	for _, row := range rows {
		org, err := grn.Parse(row.OrgGrn)
		if err != nil {
			return nil, err
		}
		bot, err := grn.Parse(row.BotGrn)
		if err != nil {
			return nil, err
		}
		out = append(out, agentemail.DueSend{Org: org, Bot: bot, ID: uuid.UUID(row.ID.Bytes), Delayed: row.Delayed})
	}
	return out, nil
}

// Advance implements agentemail.Sends.
func (s *Sends) Advance(ctx context.Context, of agentemail.DueSend) (agentemail.Send, bool, error) {
	var out agentemail.Send
	var handOver bool
	err := s.keys.WithSpaceKeys(ctx, "move a send on", func(tx pgx.Tx, keys seal.Keys) error {
		box := mailbox{q: db.New(tx), tx: tx, keys: keys, org: of.Org, bot: of.Bot}
		var err error
		out, handOver, err = s.advance(ctx, box, of)
		return err
	})
	if err != nil {
		if errorx.KindOf(err) == errorx.KindUnknown {
			err = pgxerr.Classify(err, "move a send on", nil, nil)
		}
		return agentemail.Send{}, false, err
	}
	return out, handOver, nil
}

// closeEnded refuses what has not gone from the addresses of a domain
// that ends, in the transaction that ends it: a domain connected again
// sends none of it.
func closeEnded(ctx context.Context, tx pgx.Tx, q *db.Queries, domain uuid.UUID, now time.Time) error {
	rows, err := q.CloseSendsOfDomain(ctx, db.CloseSendsOfDomainParams{DomainID: id(domain), StateAt: at(now)})
	if err != nil {
		return err
	}
	for _, row := range rows {
		box := mailbox{q: q, tx: tx}
		if box.org, err = grn.Parse(row.OrgGrn); err != nil {
			return err
		}
		if box.bot, err = grn.Parse(row.BotGrn); err != nil {
			return err
		}
		if err := q.DeleteSendRows(ctx, db.DeleteSendRowsParams{OrgGrn: row.OrgGrn, OfID: row.Key}); err != nil {
			return err
		}
		if len(row.Why) > 0 || row.WasDelayed {
			if err := box.tellBot(ctx, row.Key.Bytes, row.ThreadID.Bytes); err != nil {
				return err
			}
		}
		if row.WasDelayed {
			if err := box.tellResponsible(ctx, "event", row.Key.Bytes, row.ThreadID.Bytes); err != nil {
				return err
			}
		}
	}
	return nil
}

// hold has a delayed send wait for the responsible person's press, as one
// asked to wait does: it counts in the limits when it is pressed.
func (m mailbox) hold(ctx context.Context, send agentemail.Send, now time.Time) (agentemail.Send, error) {
	out, err := m.closeSend(ctx, send, agentemail.SendWaiting, uuid.Nil, now)
	if err != nil {
		return agentemail.Send{}, err
	}
	if err := m.q.UncountSendAddresses(ctx, db.UncountSendAddressesParams{
		OrgGrn: m.org.String(), SendKey: id(send.Key),
	}); err != nil {
		return agentemail.Send{}, err
	}
	return out, m.tellResponsible(ctx, "request", send.Key, send.Thread)
}

// advance reads the send again under the locks: what was due of it may be
// done already.
func (s *Sends) advance(ctx context.Context, box mailbox, of agentemail.DueSend) (agentemail.Send, bool, error) {
	var none agentemail.Send
	if err := box.q.HoldSending(ctx); err != nil {
		return none, false, err
	}
	if err := box.q.HoldMailboxes(ctx, box.org.String()); err != nil {
		return none, false, err
	}
	row, err := box.q.SendByID(ctx, db.SendByIDParams{OrgGrn: box.org.String(), BotGrn: box.bot.String(), ID: id(of.ID)})
	if errors.Is(err, pgx.ErrNoRows) {
		return none, false, nil
	}
	if err != nil {
		return none, false, err
	}
	_, all, err := box.held(ctx)
	if err != nil {
		return none, false, err
	}
	send, err := box.send(ctx, row, all)
	if err != nil {
		return none, false, err
	}
	now := s.now()
	var facts agentemail.SendFacts
	if _, err := box.from(ctx, send.AddressID, now, &facts); err != nil {
		return none, false, err
	}
	gone := !facts.Held || (facts.Domain != agentemail.StateConnected && facts.Domain != agentemail.StateDoubted)
	switch send.State {
	case agentemail.SendWaiting:
		switch {
		case !now.Before(send.CreatedAt.Add(agentemail.LapsesAfter)):
			out, err := box.closeSend(ctx, send, agentemail.SendLapsed, uuid.Nil, now)
			return out, false, err
		case gone:
			out, err := box.closeSend(ctx, send, agentemail.SendRefused, uuid.Nil, now)
			return out, false, err
		}
	case agentemail.SendSending:
		if !now.Before(row.StateAt.Time.Add(agentemail.LostAfter)) {
			out, err := box.closeSend(ctx, send, agentemail.SendUnclear, uuid.Nil, now)
			if err != nil {
				return none, false, err
			}
			if len(send.Why) > 0 || send.WasDelayed {
				if err := box.tellBot(ctx, send.Key, send.Thread); err != nil {
					return none, false, err
				}
			}
			return out, false, box.tellResponsible(ctx, "request", send.Key, send.Thread)
		}
	case agentemail.SendDelayed:
		if gone {
			out, err := box.closeSend(ctx, send, agentemail.SendRefused, uuid.Nil, now)
			return out, false, err
		}
		if of.Permit == agentemail.PermitOff {
			out, err := box.hold(ctx, send, now)
			return out, false, err
		}
		// One the policy was not asked about waits for the next pass.
		if facts.Domain != agentemail.StateConnected || facts.Stale || of.Permit == agentemail.PermitUnasked {
			break
		}
		if of.Permit == agentemail.PermitRefused {
			out, err := box.closeSend(ctx, send, agentemail.SendFailed, uuid.Nil, now)
			return out, false, err
		}
		state, _, _, err := s.judgePressed(ctx, box, send, now, false)
		if err != nil {
			// What refuses it now, such as an address that came back since,
			// fails it.
			if errorx.KindOf(err) == errorx.KindUnknown {
				return none, false, err
			}
			state = agentemail.SendFailed
		}
		out, err := box.closeSend(ctx, send, state, uuid.Nil, now)
		return out, state == agentemail.SendSending, err
	}
	return send, false, nil
}
