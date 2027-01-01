package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"path"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/agentemail/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/blob"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/sealedtext"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Sends implements agentemail.Sends. What a send says and to whom is
// sealed under its organization's space key.
type Sends struct {
	pool   *pgxpool.Pool
	keys   sealedtext.KeySpace
	limits agentemail.SendLimits
	now    func() time.Time
	stopAt agentemail.StopThresholds
	// files keeps the copies' content, nil where there is no store.
	files blob.Store
	rooms agentemail.Room
}

// WithFiles keeps the copies a send goes with in files, and counts them
// against what rooms answers of an organization's storage.
func (s *Sends) WithFiles(files blob.Store, rooms agentemail.Room) *Sends {
	s.files, s.rooms = files, rooms
	return s
}

// NewSends builds the store.
func NewSends(pool *pgxpool.Pool, keys sealedtext.KeySpace, limits agentemail.SendLimits,
	stopAt agentemail.StopThresholds, now func() time.Time,
) *Sends {
	return &Sends{pool: pool, keys: keys, limits: limits, stopAt: stopAt, now: now}
}

var _ agentemail.Sends = (*Sends)(nil)

// Ask implements agentemail.Sends.
func (s *Sends) Ask(ctx context.Context, org, bot grn.GRN, m agentemail.Making) (agentemail.Send, bool, error) {
	var out agentemail.Send
	var created bool
	// An email never goes without what it was asked to go with.
	if len(m.Files) != len(m.Asked.Attachments) {
		return out, false, errorx.New(errorx.KindInternal, "a send's attachments were not read")
	}
	files, objects, err := s.put(ctx, org, m.Files)
	if err != nil {
		return out, false, err
	}
	err = s.keys.WithSpaceKeys(ctx, "ask for a send", func(tx pgx.Tx, keys seal.Keys) error {
		box := mailbox{q: db.New(tx), tx: tx, keys: keys, org: org, bot: bot}
		var err error
		out, created, err = s.ask(ctx, box, m, files)
		// The pieces of one not made stay listed, and are deleted.
		if err != nil || !created || len(files) == 0 {
			return err
		}
		if err := box.keepCopies(ctx, out.Key, files); err != nil {
			return err
		}
		return box.q.UnlistDeletions(ctx, objects)
	})
	if err != nil {
		// A refusal is answered as it is, and a fault of the database
		// by its kind.
		if errorx.KindOf(err) == errorx.KindUnknown {
			err = pgxerr.Classify(err, "ask for a send", nil, nil)
		}
		return agentemail.Send{}, false, err
	}
	return out, created, nil
}

func (s *Sends) ask(ctx context.Context, box mailbox, m agentemail.Making,
	files []kept) (agentemail.Send, bool, error) {
	var none agentemail.Send
	// The deployment's before the organization's, in every send.
	if err := box.q.HoldSending(ctx); err != nil {
		return none, false, err
	}
	if err := box.q.HoldMailboxes(ctx, box.org.String()); err != nil {
		return none, false, err
	}
	asked, err := json.Marshal(m.Asked)
	if err != nil {
		return none, false, err
	}
	digestOf := sha256.Sum256(asked)
	before, err := box.q.SendByID(ctx, db.SendByIDParams{
		OrgGrn: box.org.String(), BotGrn: box.bot.String(), ID: id(m.Asked.ID),
	})
	switch {
	case err == nil:
		if string(before.RequestDigest) != string(digestOf[:]) {
			return none, false, agentemail.ErrSendReused
		}
		_, all, err := box.held(ctx)
		if err != nil {
			return none, false, err
		}
		out, err := box.send(ctx, before, all)
		return out, false, err
	case !errors.Is(err, pgx.ErrNoRows):
		return none, false, err
	}

	now := s.now()
	facts := agentemail.SendFacts{SendLimits: s.limits}
	set, err := box.q.GetSettings(ctx, db.GetSettingsParams{OrgGrn: box.org.String(), BotGrn: box.bot.String()})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return none, false, err
	}
	facts.On, facts.Value = set.Enabled, agentemail.Policy(set.Value)
	from, err := box.from(ctx, m.Asked.From, &facts)
	if err != nil {
		return none, false, err
	}
	if facts.Stopped, err = box.q.SendingStopped(ctx, box.org.String()); err != nil {
		return none, false, err
	}
	answered, err := box.answered(ctx, m.Asked.Answers)
	if err != nil {
		return none, false, err
	}
	names, err := box.q.SenderNames(ctx, db.SenderNamesParams{OrgGrn: box.org.String(), BotGrn: box.bot.String()})
	if err != nil {
		return none, false, err
	}
	if names.BotName == "" {
		names.BotName = path.Base(box.bot.String())
	}
	content := agentemail.Compose(m.Asked, answered.original, names.BotName, names.OrgName)
	draft := agentemail.Draft{To: content.To, Attachments: len(m.Asked.Attachments) > 0, Answers: answered.judged}

	digestKey, err := box.digestKey(ctx)
	if err != nil {
		return none, false, err
	}
	digests := make([][]byte, len(content.To))
	for i, to := range content.To {
		digests[i] = partyDigest(digestKey, to)
	}
	returned, err := box.q.ReturnsOf(ctx, db.ReturnsOfParams{OrgGrn: box.org.String(), Digests: digests})
	if err != nil {
		return none, false, err
	}
	for _, kind := range returned {
		facts.Returned = append(facts.Returned, agentemail.ReturnKind(kind))
	}
	if facts.Counted, err = box.counted(ctx, s.limits, len(content.To), now); err != nil {
		return none, false, err
	}
	state, why, err := agentemail.DecideSend(facts, m.Asking, draft, false)
	if err != nil {
		return none, false, err
	}
	out := agentemail.Send{
		Key: uuid.New(), ID: m.Asked.ID, Thread: answered.thread, State: state, Revision: 1, Why: why,
		AddressID: m.Asked.From, From: from, Content: content, Automatic: m.Automatic, CreatedAt: now,
	}
	for _, k := range files {
		out.Files = append(out.Files, agentemail.SendFile{Number: k.number, Name: k.what.Name, Type: k.what.Type, Size: k.size})
	}
	if err := box.insertSend(ctx, &out, m.Asked, digestOf[:], digestKey, digests, m.Asked.Answers == uuid.Nil); err != nil {
		return none, false, err
	}
	return out, true, nil
}

// from answers the address of the row a send goes from, and says in facts
// what is known of it. Forwarding is not built, so only an address of the
// bot's own is confirmed.
func (m mailbox) from(ctx context.Context, address uuid.UUID, facts *agentemail.SendFacts) (string, error) {
	rows, err := m.q.HeldAddresses(ctx, db.HeldAddressesParams{OrgGrn: m.org.String(), BotGrn: m.bot.String()})
	if err != nil {
		return "", err
	}
	_, all, err := m.held(ctx)
	if err != nil {
		return "", err
	}
	for _, row := range rows {
		if uuid.UUID(row.ID.Bytes) != address {
			continue
		}
		facts.Held = true
		facts.Confirmed = agentemail.Kind(row.Kind) == agentemail.KindOwn
		facts.Domain = agentemail.State(row.DomainState)
	}
	i := slices.IndexFunc(all, func(a agentemail.Address) bool { return a.ID == address })
	if i < 0 {
		return "", nil
	}
	return all[i].Address, nil
}

// answering is what a send takes from the email it answers.
type answering struct {
	thread   uuid.UUID
	original *agentemail.Original
	judged   *agentemail.Answered
}

// answered reads the email of an ID, or a new thread's ID for the zero
// one.
func (m mailbox) answered(ctx context.Context, email uuid.UUID) (answering, error) {
	if email == uuid.Nil {
		return answering{thread: uuid.New()}, nil
	}
	row, err := m.q.EmailToAnswer(ctx, db.EmailToAnswerParams{
		OrgGrn: m.org.String(), BotGrn: m.bot.String(), ID: id(email),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return answering{}, agentemail.ErrNotFound
	}
	if err != nil {
		return answering{}, err
	}
	var content said
	if err := m.open(ctx, email, agentemail.ColumnEmail, row.KeyVersion, row.ContentSealed, &content); err != nil {
		return answering{}, err
	}
	original := &agentemail.Original{MessageID: content.MessageID, References: content.References}
	if len(content.From) > 0 {
		original.From = agentemail.Normal(content.From[0].Address)
	}
	for _, one := range content.ReplyTo {
		if to := agentemail.Normal(one.Address); to != original.From {
			original.ReplyTo = to
			break
		}
	}
	return answering{
		thread: row.ThreadID.Bytes, original: original,
		judged: &agentemail.Answered{From: original.From, Known: row.SenderKnown, ReplyTo: original.ReplyTo},
	}, nil
}

// open opens a sealed JSON of a column of the rows of an email or a send.
func (m mailbox) open(ctx context.Context, of uuid.UUID, column string, version int32, sealed []byte, into any) error {
	key, err := m.keys.Version(ctx, seal.Owner{GRN: m.org.String()}, version)
	if err != nil {
		return err
	}
	derived, err := key.Derive(seal.Emails, of.String())
	if err != nil {
		return err
	}
	plain, err := derived.Open(seal.Place{Column: column, Row: m.org.String()}, sealed)
	if err != nil {
		return errorx.Wrap(err, column)
	}
	return json.Unmarshal(plain, into)
}

// counted is what was sent to in the window, and, for each limit n more
// would pass, how long until it has room.
func (m mailbox) counted(ctx context.Context, limits agentemail.SendLimits, n int,
	now time.Time) (agentemail.Counted, error) {
	since := at(now.Add(-agentemail.LimitWindow))
	org, bot := m.org.String(), m.bot.String()
	row, err := m.q.CountSentTo(ctx, db.CountSentToParams{OrgGrn: org, BotGrn: bot, Since: since})
	if err != nil {
		return agentemail.Counted{}, err
	}
	out := agentemail.Counted{Bot: int(row.Bot), Org: int(row.Org), Deployment: int(row.Deployment)}
	for _, of := range []struct {
		count, limit int
		frees        *time.Duration
		nth          func(skip int32) (pgtype.Timestamptz, error)
	}{
		{out.Bot, limits.Bot, &out.BotFrees, func(skip int32) (pgtype.Timestamptz, error) {
			return m.q.NthOfBot(ctx, db.NthOfBotParams{OrgGrn: org, BotGrn: bot, Since: since, Skip: skip})
		}},
		{out.Org, limits.Org, &out.OrgFrees, func(skip int32) (pgtype.Timestamptz, error) {
			return m.q.NthOfOrg(ctx, db.NthOfOrgParams{OrgGrn: org, Since: since, Skip: skip})
		}},
		{out.Deployment, limits.Deployment, &out.DeploymentFrees, func(skip int32) (pgtype.Timestamptz, error) {
			return m.q.NthOfDeployment(ctx, db.NthOfDeploymentParams{Since: since, Skip: skip})
		}},
	} {
		over := of.count + n - of.limit
		if over <= 0 {
			continue
		}
		// Nothing counted leaves: these addresses are more than the
		// limit holds.
		if of.count == 0 {
			*of.frees = agentemail.LimitWindow
			continue
		}
		// Where more is asked than the limit holds, the newest to leave
		// is the last there is.
		last, err := of.nth(int32(min(over, of.count) - 1))
		if errors.Is(err, pgx.ErrNoRows) {
			*of.frees = agentemail.LimitWindow
			continue
		}
		if err != nil {
			return agentemail.Counted{}, err
		}
		*of.frees = max(last.Time.Add(agentemail.LimitWindow).Sub(now), 0)
	}
	return out, nil
}

// insertSend writes a send as it was decided. One that goes counts its
// addresses and makes them parties of its thread; one that waits asks the
// responsible person.
func (m mailbox) insertSend(ctx context.Context, send *agentemail.Send, asked agentemail.Asked,
	requestDigest, digestKey []byte, digests [][]byte, newThread bool) error {
	if newThread {
		if err := m.q.InsertThread(ctx, db.InsertThreadParams{
			ID: id(send.Thread), OrgGrn: m.org.String(), BotGrn: m.bot.String(), CreatedAt: at(send.CreatedAt),
		}); err != nil {
			return err
		}
	} else if err := m.q.TouchThread(ctx, db.TouchThreadParams{ID: id(send.Thread), At: at(send.CreatedAt)}); err != nil {
		return err
	}
	plain, err := json.Marshal(send.Content)
	if err != nil {
		return err
	}
	sealed, version, err := m.seal(ctx, send.Key, agentemail.ColumnSend, string(plain))
	if err != nil {
		return err
	}
	why := make([]string, len(send.Why))
	for i, reason := range send.Why {
		why[i] = string(reason)
	}
	if err := m.q.InsertSend(ctx, db.InsertSendParams{
		Key: id(send.Key), ID: id(send.ID), OrgGrn: m.org.String(), BotGrn: m.bot.String(), ThreadID: id(send.Thread),
		AddressID: id(send.AddressID), State: string(send.State), Why: why, Automatic: send.Automatic,
		AnswersEmail:  pgtype.UUID{Bytes: asked.Answers, Valid: asked.Answers != uuid.Nil},
		RequestDigest: requestDigest, Size: int64(len(plain)), Attachments: int32(len(send.Files)),
		CreatedAt: at(send.CreatedAt), ContentSealed: sealed, KeyVersion: version,
	}); err != nil {
		return err
	}
	// What waits counts when it is pressed (ADR-0476 decision 17).
	var counted pgtype.Timestamptz
	if send.State != agentemail.SendWaiting {
		counted = at(send.CreatedAt)
	}
	if err := m.insertAddresses(ctx, send.Key, digests, counted); err != nil {
		return err
	}
	if send.State == agentemail.SendWaiting {
		return m.tellResponsible(ctx, "request", send.Key, send.Thread)
	}
	return m.goes(ctx, send, digestKey, digests)
}

func (m mailbox) insertAddresses(ctx context.Context, key uuid.UUID, digests [][]byte,
	counted pgtype.Timestamptz) error {
	for i, digest := range digests {
		if err := m.q.InsertSendAddress(ctx, db.InsertSendAddressParams{
			SendKey: id(key), Number: int32(i), OrgGrn: m.org.String(), BotGrn: m.bot.String(),
			AddressDigest: digest, CountedAt: counted,
		}); err != nil {
			return err
		}
	}
	return nil
}

// goes makes a send that goes part of its thread: an answer to it joins by
// its Message-ID, from somebody it was sent to (ADR-0476 decision 10).
func (m mailbox) goes(ctx context.Context, send *agentemail.Send, digestKey []byte, digests [][]byte) error {
	if err := m.q.KeepThreadID(ctx, db.KeepThreadIDParams{
		OrgGrn: m.org.String(), BotGrn: m.bot.String(), IDDigest: threadIDDigest(digestKey, send.Key.String()),
		ThreadID: id(send.Thread),
	}); err != nil {
		return err
	}
	for _, digest := range digests {
		if err := m.q.AddParty(ctx, db.AddPartyParams{
			OrgGrn: m.org.String(), ThreadID: id(send.Thread), AddressDigest: digest,
		}); err != nil {
			return err
		}
	}
	return nil
}

// tellResponsible puts a row in the responsible person's Inbox: a request
// for one that waits, an event for one whose outcome is unknown.
func (m mailbox) tellResponsible(ctx context.Context, kind string, key, thread uuid.UUID) error {
	owners, err := m.owners(ctx)
	if err != nil {
		return err
	}
	// The first is the bot, which has no request to answer.
	for _, owner := range owners[1:] {
		if err := m.row(ctx, owner, kind, key, thread); err != nil {
			return err
		}
	}
	return nil
}

// tellBot puts a row in the bot's Inbox that says a send that waited
// has ended.
func (m mailbox) tellBot(ctx context.Context, key, thread uuid.UUID) error {
	return m.row(ctx, m.bot.String(), "event", key, thread)
}

func (m mailbox) row(ctx context.Context, owner, kind string, key, thread uuid.UUID) error {
	return m.q.InsertSendRow(ctx, db.InsertSendRowParams{
		OwnerGrn: owner, OrgGrn: m.org.String(), Kind: kind,
		Link:     m.bot.String() + "/email-thread/" + thread.String(),
		ThreadID: id(thread), OfID: id(key),
	})
}

// send is a stored send as it stands.
func (m mailbox) send(ctx context.Context, row db.EmailSend, all []agentemail.Address) (agentemail.Send, error) {
	out := agentemail.Send{
		Key: row.Key.Bytes, ID: row.ID.Bytes, Thread: row.ThreadID.Bytes, State: agentemail.SendState(row.State),
		Revision: int(row.Revision), AddressID: row.AddressID.Bytes, Automatic: row.Automatic,
		CreatedAt: row.CreatedAt.Time, Again: row.Again.Bytes,
	}
	for _, reason := range row.Why {
		out.Why = append(out.Why, agentemail.WaitReason(reason))
	}
	// An address the bot holds no more is not shown.
	if i := slices.IndexFunc(all, func(a agentemail.Address) bool { return a.ID == out.AddressID }); i >= 0 {
		out.From = all[i].Address
	}
	if err := m.open(ctx, out.Key, agentemail.ColumnSend, row.KeyVersion, row.ContentSealed, &out.Content); err != nil {
		return out, err
	}
	copies, err := m.copies(ctx, out.Key)
	for _, c := range copies {
		out.Files = append(out.Files, agentemail.SendFile{Number: c.number, Name: c.what.Name, Type: c.what.Type, Size: c.size})
	}
	return out, err
}

// Get implements agentemail.Sends.
func (s *Sends) Get(ctx context.Context, org, bot grn.GRN, of uuid.UUID) (agentemail.Send, error) {
	var out agentemail.Send
	err := s.read(ctx, org, bot, "read a send", func(box mailbox, all []agentemail.Address) error {
		row, err := box.q.SendByID(ctx, db.SendByIDParams{OrgGrn: org.String(), BotGrn: bot.String(), ID: id(of)})
		if errors.Is(err, pgx.ErrNoRows) {
			return agentemail.ErrSendNotFound
		}
		if err != nil {
			return err
		}
		out, err = box.send(ctx, row, all)
		return err
	})
	return out, err
}

// List implements agentemail.Sends.
func (s *Sends) List(ctx context.Context, org, bot grn.GRN, q agentemail.SendQuery) ([]agentemail.Send, error) {
	params := db.SendsOfBotParams{
		OrgGrn: org.String(), BotGrn: bot.String(), State: string(q.State), Most: int32(q.Page.Limit),
		ThreadID: pgtype.UUID{Bytes: q.Thread, Valid: q.Thread != uuid.Nil},
	}
	if after := q.Page.After; !after.IsZero() {
		created, err := after.Time()
		if err != nil {
			return nil, err
		}
		key, err := uuid.Parse(after.ID)
		if err != nil {
			return nil, listfilter.ErrToken
		}
		params.AfterAt, params.AfterKey = at(created), id(key)
	}
	var out []agentemail.Send
	err := s.read(ctx, org, bot, "list sends", func(box mailbox, all []agentemail.Address) error {
		rows, err := box.q.SendsOfBot(ctx, params)
		if err != nil {
			return err
		}
		out = make([]agentemail.Send, 0, len(rows))
		for _, row := range rows {
			one, err := box.send(ctx, row, all)
			if err != nil {
				return err
			}
			out = append(out, one)
		}
		return nil
	})
	return out, err
}

// read runs fn over a bot's mailbox and the addresses it holds.
func (s *Sends) read(ctx context.Context, org, bot grn.GRN, op string,
	fn func(mailbox, []agentemail.Address) error) error {
	err := s.keys.WithSpaceKeys(ctx, op, func(tx pgx.Tx, keys seal.Keys) error {
		box := mailbox{q: db.New(tx), tx: tx, keys: keys, org: org, bot: bot}
		_, all, err := box.held(ctx)
		if err != nil {
			return err
		}
		return fn(box, all)
	})
	if err != nil && errorx.KindOf(err) == errorx.KindUnknown {
		return pgxerr.Classify(err, op, nil, nil)
	}
	return err
}

// Settle implements agentemail.Sends. What ends unclear is told to the
// responsible person, who alone sends it again or ends it.
func (s *Sends) Settle(ctx context.Context, org grn.GRN, key uuid.UUID, state agentemail.SendState, serviceID string) error {
	err := s.keys.WithSpaceKeys(ctx, "record how a send ended", func(tx pgx.Tx, keys seal.Keys) error {
		box := mailbox{q: db.New(tx), tx: tx, keys: keys, org: org}
		row, err := box.q.SettleSend(ctx, db.SettleSendParams{
			OrgGrn: org.String(), Key: id(key), State: string(state),
			ServiceID: pgtype.Text{String: serviceID, Valid: serviceID != ""},
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if box.bot, err = grn.Parse(row.BotGrn); err != nil {
			return err
		}
		// A send that waited tells the bot how it ended.
		if len(row.Why) > 0 {
			if err := box.tellBot(ctx, key, row.ThreadID.Bytes); err != nil {
				return err
			}
		}
		if state != agentemail.SendUnclear {
			return nil
		}
		return box.tellResponsible(ctx, "request", key, row.ThreadID.Bytes)
	})
	if err != nil && errorx.KindOf(err) == errorx.KindUnknown {
		return pgxerr.Classify(err, "record how a send ended", nil, nil)
	}
	return err
}

// CountByState counts every organization's sends by the state each stands in.
func (s *Sends) CountByState(ctx context.Context) (map[agentemail.SendState]int64, error) {
	rows, err := db.New(s.pool).CountSendsByState(ctx)
	if err != nil {
		return nil, errorx.Wrap(err, "count sends by state", errorx.KindUnavailable)
	}
	counts := make(map[agentemail.SendState]int64, len(rows))
	for _, row := range rows {
		counts[agentemail.SendState(row.State)] = row.Sends
	}
	return counts, nil
}
