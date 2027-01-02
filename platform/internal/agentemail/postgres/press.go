package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/agentemail/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/orgchange"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Press implements agentemail.Sends.
func (s *Sends) Press(ctx context.Context, org, bot grn.GRN, p agentemail.Press) (agentemail.Send, error) {
	var out agentemail.Send
	err := s.keys.WithSpaceKeys(ctx, "answer a send", func(tx pgx.Tx, keys seal.Keys) error {
		box := mailbox{q: db.New(tx), tx: tx, keys: keys, org: org, bot: bot}
		var err error
		out, err = s.press(ctx, box, p)
		return err
	})
	if err != nil {
		if errorx.KindOf(err) == errorx.KindUnknown {
			err = pgxerr.Classify(err, "answer a send", nil, nil)
		}
		return agentemail.Send{}, err
	}
	return out, nil
}

func (s *Sends) press(ctx context.Context, box mailbox, p agentemail.Press) (agentemail.Send, error) {
	var none agentemail.Send
	// The deployment's before the organization's, as Ask holds them.
	if err := box.q.HoldSending(ctx); err != nil {
		return none, err
	}
	if err := box.q.HoldMailboxes(ctx, box.org.String()); err != nil {
		return none, err
	}
	owners, err := box.owners(ctx)
	if err != nil {
		return none, err
	}
	// The first is the bot.
	if !slices.Contains(owners[1:], p.Person.String()) {
		return none, agentemail.ErrNotResponsible
	}
	row, err := box.q.SendByID(ctx, db.SendByIDParams{OrgGrn: box.org.String(), BotGrn: box.bot.String(), ID: id(p.ID)})
	if errors.Is(err, pgx.ErrNoRows) {
		return none, agentemail.ErrSendNotFound
	}
	if err != nil {
		return none, err
	}
	if int(row.Revision) != p.Revision {
		return none, agentemail.ErrSendChanged
	}
	_, all, err := box.held(ctx)
	if err != nil {
		return none, err
	}
	send, err := box.send(ctx, row, all)
	if err != nil {
		return none, err
	}
	before := send.State
	out, err := s.answer(ctx, box, p, row, send)
	if err != nil {
		return none, err
	}
	return out, box.recordPress(ctx, p, before, out)
}

// answer does what a press asks of a send in the state it is in.
func (s *Sends) answer(ctx context.Context, box mailbox, p agentemail.Press, row db.EmailSend,
	send agentemail.Send) (agentemail.Send, error) {
	var none agentemail.Send
	now := s.now()
	// Somebody pressed, so what goes of it says nothing of being automatic.
	send.Automatic = false
	waits := send.State == agentemail.SendWaiting && now.Before(send.CreatedAt.Add(agentemail.LapsesAfter))
	switch {
	case p.Kind == agentemail.PressRefuse && waits:
		return box.closeSend(ctx, send, agentemail.SendRefused, uuid.Nil, now)
	case p.Kind == agentemail.PressEnd && send.State == agentemail.SendUnclear:
		return box.closeSend(ctx, send, agentemail.SendEnded, uuid.Nil, now)
	case p.Kind == agentemail.PressSend && waits:
		return s.release(ctx, box, row, send, p.ToReplyTo, now)
	case p.Kind == agentemail.PressSendAgain && send.State == agentemail.SendUnclear:
		return s.again(ctx, box, row, send, now)
	}
	return none, agentemail.ErrSendState
}

// pressed is what the access log keeps of a press. It holds no address
// and no subject.
type pressed struct {
	Send  uuid.UUID            `json:"send"`
	State agentemail.SendState `json:"state"`
}

// recordPress writes the access log's line of a press, in its
// transaction (ADR-0476 decision 20).
func (m mailbox) recordPress(ctx context.Context, p agentemail.Press, was agentemail.SendState,
	now agentemail.Send) error {
	if !orgchange.Requested(ctx) {
		return nil
	}
	before, err := json.Marshal(pressed{Send: p.ID, State: was})
	if err != nil {
		return err
	}
	after, err := json.Marshal(pressed{Send: now.ID, State: now.State})
	if err != nil {
		return err
	}
	return m.q.RecordEmailChange(ctx, db.RecordEmailChangeParams{
		OrgGrn: m.org.String(), BotGrn: m.bot.String(), Before: before, After: after,
	})
}

// closeSend moves a send to a state it does not leave by a press, and
// takes its request out of the Inbox.
func (m mailbox) closeSend(ctx context.Context, send agentemail.Send, state agentemail.SendState, again uuid.UUID,
	now time.Time) (agentemail.Send, error) {
	if err := m.q.PressSend(ctx, db.PressSendParams{
		OrgGrn: m.org.String(), Key: id(send.Key), State: string(state), StateAt: at(now),
		Again: pgtype.UUID{Bytes: again, Valid: again != uuid.Nil}, Automatic: send.Automatic,
	}); err != nil {
		return agentemail.Send{}, err
	}
	// A delayed one that does not go is told to the responsible person:
	// nobody was there to see it.
	unseen := send.State == agentemail.SendDelayed &&
		(state == agentemail.SendRefused || state == agentemail.SendFailed)
	send.State, send.Again = state, again
	send.WasDelayed = send.WasDelayed || state == agentemail.SendDelayed
	if err := m.q.DeleteSendRows(ctx, db.DeleteSendRowsParams{OrgGrn: m.org.String(), OfID: id(send.Key)}); err != nil {
		return agentemail.Send{}, err
	}
	if unseen {
		if err := m.tellResponsible(ctx, "event", send.Key, send.Thread); err != nil {
			return agentemail.Send{}, err
		}
	}
	// A send that waited or was delayed and ends here tells the bot. One
	// that goes on tells it as it is settled.
	ended := state == agentemail.SendRefused || state == agentemail.SendLapsed || state == agentemail.SendFailed
	if ended && (len(send.Why) > 0 || send.WasDelayed) {
		return send, m.tellBot(ctx, send.Key, send.Thread)
	}
	return send, nil
}

// judgePressed asks DecideSend again of a send that was decided before,
// with the facts as they are now, and answers where it goes and the
// digests of its addresses. count is false for one whose addresses are
// counted already.
func (s *Sends) judgePressed(ctx context.Context, box mailbox, send agentemail.Send,
	now time.Time, count bool) (agentemail.SendState, []byte, [][]byte, error) {
	digestKey, err := box.digestKey(ctx)
	if err != nil {
		return "", nil, nil, err
	}
	facts, _, digests, err := s.facts(ctx, box, send.AddressID, send.Content.To, digestKey, now, count)
	if err != nil {
		return "", nil, nil, err
	}
	state, _, err := agentemail.DecideSend(facts, agentemail.Asking{}, agentemail.Draft{To: send.Content.To}, true)
	return state, digestKey, digests, err
}

// release lets a waiting send go, as it was shown or, where the person
// picked it, to the Reply-To in place of the From it answers.
func (s *Sends) release(ctx context.Context, box mailbox, row db.EmailSend, send agentemail.Send, toReplyTo bool,
	now time.Time) (agentemail.Send, error) {
	var none agentemail.Send
	if toReplyTo {
		if send.Content.ReplyTo == "" {
			return none, agentemail.ErrNoReplyTo
		}
		answered, err := box.answered(ctx, row.AnswersEmail.Bytes)
		if err != nil {
			return none, err
		}
		// With none of it going to that From, the press would change
		// nothing and send to another than the person picked.
		if !slices.Contains(send.Content.To, answered.original.From) {
			return none, agentemail.ErrNoReplyTo
		}
		to := make([]string, 0, len(send.Content.To))
		for _, one := range send.Content.To {
			if one == answered.original.From {
				one = send.Content.ReplyTo
			}
			if !slices.Contains(to, one) {
				to = append(to, one)
			}
		}
		send.Content.To = to
	}
	state, digestKey, digests, err := s.judgePressed(ctx, box, send, now, true)
	if err != nil {
		return none, err
	}
	if toReplyTo {
		plain, err := json.Marshal(send.Content)
		if err != nil {
			return none, err
		}
		sealed, version, err := box.seal(ctx, send.Key, agentemail.ColumnSend, string(plain))
		if err != nil {
			return none, err
		}
		if err := box.q.RewriteSend(ctx, db.RewriteSendParams{
			OrgGrn: box.org.String(), Key: id(send.Key), ContentSealed: sealed, KeyVersion: pgtype.Int4{Int32: version, Valid: true},
			Size: int64(len(plain)),
		}); err != nil {
			return none, err
		}
	}
	// The addresses are counted as of the press.
	if err := box.q.DeleteSendAddresses(ctx, db.DeleteSendAddressesParams{
		OrgGrn: box.org.String(), SendKey: id(send.Key),
	}); err != nil {
		return none, err
	}
	if err := box.insertAddresses(ctx, send.Key, digests, at(now)); err != nil {
		return none, err
	}
	if err := box.goes(ctx, &send, digestKey, digests); err != nil {
		return none, err
	}
	// It goes now, and its thread is the newest again.
	if err := box.q.TouchThread(ctx, db.TouchThreadParams{ID: id(send.Thread), At: at(now)}); err != nil {
		return none, err
	}
	return box.closeSend(ctx, send, state, uuid.Nil, now)
}

// again makes a send of its own out of one whose outcome is unknown, and
// ends that one in the same transaction.
func (s *Sends) again(ctx context.Context, box mailbox, row db.EmailSend, old agentemail.Send,
	now time.Time) (agentemail.Send, error) {
	var none agentemail.Send
	state, digestKey, digests, err := s.judgePressed(ctx, box, old, now, true)
	if err != nil {
		return none, err
	}
	out := old
	out.Key, out.ID, out.State, out.Revision = uuid.New(), uuid.New(), state, 1
	out.Why, out.Automatic, out.CreatedAt, out.Again = nil, false, now, uuid.Nil
	// No request asked for it, so no request may name its id.
	requestDigest := sha256.Sum256(out.Key[:])
	asked := agentemail.Asked{Answers: row.AnswersEmail.Bytes}
	copies, err := box.copies(ctx, old.Key)
	if err != nil {
		return none, err
	}
	if err := box.insertSend(ctx, &out, asked, requestDigest[:], digestKey, digests, false); err != nil {
		return none, err
	}
	// Both sends name the one content in the store.
	if err := box.keepCopies(ctx, out.Key, copies); err != nil {
		return none, err
	}
	if _, err := box.closeSend(ctx, old, agentemail.SendEnded, out.ID, now); err != nil {
		return none, err
	}
	return out, nil
}
