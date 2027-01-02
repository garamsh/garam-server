package postgres

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/agentemail/letter"
	"github.com/garamsh/garam-server/platform/internal/agentemail/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/blob"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/sealedtext"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// strayKept is how long a stored piece waits for its email to be written
// before it is deleted.
const strayKept = time.Hour

const (
	// textKeptWhenFull is what is kept of a text once email's share of
	// the storage is taken.
	textKeptWhenFull = 64 << 10
	// unreadRows is the most rows of email that could not be read one
	// Inbox holds.
	unreadRows = 20
	// failureKept is past how long a source keeps an email.
	failureKept = 14 * 24 * time.Hour
)

// Inbox implements agentemail.Inbound.
type Inbox struct {
	pool *pgxpool.Pool
	keys sealedtext.KeySpace
	// files is nil where this garam keeps no files.
	files blob.Store
	rooms agentemail.Room
	// share is the percent of an organization's storage email takes at
	// most (ADR-0476 decision 8).
	share int
}

// NewInbox builds the store.
func NewInbox(pool *pgxpool.Pool, keys sealedtext.KeySpace, files blob.Store, rooms agentemail.Room, share int) *Inbox {
	return &Inbox{pool: pool, keys: keys, files: files, rooms: rooms, share: share}
}

var _ agentemail.Inbound = (*Inbox)(nil)

// Recipient implements agentemail.Inbound.
func (s *Inbox) Recipient(ctx context.Context, address string, received time.Time) (agentemail.Recipient, bool, error) {
	_, name, found := strings.Cut(address, "@")
	if !found {
		return agentemail.Recipient{}, false, nil
	}
	rows, err := db.New(s.pool).NameRows(ctx, name)
	if err != nil {
		return agentemail.Recipient{}, false, errorx.Wrap(err, "read who had a domain", errorx.KindUnavailable)
	}
	for _, row := range rows {
		var changes []agentemail.Change
		if err := json.Unmarshal(row.Changes, &changes); err != nil {
			return agentemail.Recipient{}, false, errorx.Wrap(err, "read a domain's changes")
		}
		state := stateAt(changes, received)
		if !state.Holds() {
			continue
		}
		org, err := grn.Parse(row.OrgGrn)
		if err != nil {
			return agentemail.Recipient{}, false, err
		}
		var out agentemail.Recipient
		var had bool
		err = s.keys.WithSpaceKeys(ctx, "find who had an email address", func(tx pgx.Tx, keys seal.Keys) error {
			out, had = agentemail.Recipient{}, false
			m := mailbox{q: db.New(tx), tx: tx, keys: keys, org: org}
			key, found, err := m.keptDigestKey(ctx)
			if err != nil || !found {
				return err
			}
			holder, err := m.q.HolderAt(ctx, db.HolderAtParams{OrgGrn: org.String(), NameDigest: digest(key, address), Received: at(received)})
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			if m.bot, err = grn.Parse(holder.BotGrn); err != nil {
				return err
			}
			reg, err := m.registration(ctx, true)
			if err != nil {
				return err
			}
			responsible, err := m.responsible(ctx, reg)
			if err != nil {
				return err
			}
			out = agentemail.Recipient{Org: org, Bot: m.bot, AddressID: holder.AddressID.Bytes, Address: address,
				Responsible: responsible, Held: state == agentemail.StateStopped}
			had = true
			return nil
		})
		if err != nil || had {
			return out, had, err
		}
	}
	return agentemail.Recipient{}, false, nil
}

func stateAt(changes []agentemail.Change, t time.Time) agentemail.State {
	var out agentemail.State
	for _, c := range changes {
		if !c.At.After(t) {
			out = c.State
		}
	}
	return out
}

// digest is how an address is found without opening rows.
func digest(key []byte, parts ...string) []byte {
	mac := hmac.New(sha256.New, key)
	for i, p := range parts {
		if i > 0 {
			mac.Write([]byte{'\n'})
		}
		mac.Write([]byte(p))
	}
	return mac.Sum(nil)
}

func partyDigest(key []byte, address string) []byte {
	return digest(key, "party", agentemail.Normal(address))
}

// threadIDDigest is of the part of an ID before the @, which is what garam
// draws.
func threadIDDigest(key []byte, messageID string) []byte {
	local, _, _ := strings.Cut(messageID, "@")
	return digest(key, "thread id", local)
}

// KeepID keeps an ID of an email sent in the bot's thread, by which an
// answer to it joins the thread (ADR-0476 decision 10).
func (s *Inbox) KeepID(ctx context.Context, org, bot grn.GRN, thread uuid.UUID, messageID string) error {
	return s.keys.WithSpaceKeys(ctx, "keep a sent email's ID", func(tx pgx.Tx, keys seal.Keys) error {
		m := mailbox{q: db.New(tx), tx: tx, keys: keys, org: org}
		key, err := m.digestKey(ctx)
		if err != nil {
			return err
		}
		return m.q.KeepThreadID(ctx, db.KeepThreadIDParams{
			OrgGrn: org.String(), BotGrn: bot.String(), IDDigest: threadIDDigest(key, messageID), ThreadID: id(thread),
		})
	})
}

// Taken implements agentemail.Inbound.
func (s *Inbox) Taken(ctx context.Context, sourceID string, to agentemail.Recipient) (kept, setAside bool, err error) {
	q := db.New(s.pool)
	kept, err = q.EmailKept(ctx, db.EmailKeptParams{SourceID: sourceID, AddressID: id(to.AddressID)})
	if err == nil {
		setAside, err = q.EmailSetAside(ctx, db.EmailSetAsideParams{SourceID: sourceID, AddressID: id(to.AddressID)})
	}
	if err != nil {
		return false, false, errorx.Wrap(err, "read what was taken", errorx.KindUnavailable)
	}
	return kept, setAside, nil
}

// Since implements agentemail.Inbound.
func (s *Inbox) Since(ctx context.Context, sourceID string, to agentemail.Recipient, from time.Time) (int, int, error) {
	n, err := db.New(s.pool).ReceivedSince(ctx, db.ReceivedSinceParams{
		AddressID: id(to.AddressID), OrgGrn: to.Org.String(), SourceID: sourceID, Since: at(from),
	})
	if err != nil {
		return 0, 0, errorx.Wrap(err, "count the email that came", errorx.KindUnavailable)
	}
	return int(n.OfAddress), int(n.OfOrg), nil
}

// Tried implements agentemail.Inbound.
func (s *Inbox) Tried(ctx context.Context, sourceID string, to agentemail.Recipient, tried time.Time) error {
	err := db.New(s.pool).NoteTried(ctx, db.NoteTriedParams{
		SourceID: sourceID, AddressID: id(to.AddressID), OrgGrn: to.Org.String(), BotGrn: to.Bot.String(),
		TriedAt: at(tried),
	})
	if err != nil {
		return errorx.Wrap(err, "note a take", errorx.KindUnavailable)
	}
	return nil
}

// said is what an email says and to whom, which is sealed whole.
type said struct {
	From        []letter.Address `json:"from,omitempty"`
	To          []letter.Address `json:"to,omitempty"`
	Cc          []letter.Address `json:"cc,omitempty"`
	ReplyTo     []letter.Address `json:"reply_to,omitempty"`
	Subject     string           `json:"subject,omitempty"`
	Text        string           `json:"text,omitempty"`
	MessageID   string           `json:"message_id,omitempty"`
	InReplyTo   []string         `json:"in_reply_to,omitempty"`
	References  []string         `json:"references,omitempty"`
	Covers      map[string]bool  `json:"covers,omitempty"`
	Attachments []saidAttachment `json:"attachments,omitempty"`
}

type saidAttachment struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// stored is one attachment whose pieces are in the store.
type stored struct {
	number int
	size   int64
	key    cowork.FileKey
}

func pieceName(email uuid.UUID, number, piece int) string {
	return "email/" + email.String() + "/" + strconv.Itoa(number) + "/" + strconv.Itoa(piece)
}

// Bytes is what an organization's email takes, which its storage counts
// with its files.
func (s *Inbox) Bytes(ctx context.Context, org grn.GRN) (int64, error) {
	n, err := db.New(s.pool).EmailBytes(ctx, org.String())
	if err != nil {
		return 0, errorx.Wrap(err, "read what email takes", errorx.KindUnavailable)
	}
	return n, nil
}

// room says whether the organization has room for size more bytes of
// email.
func (s *Inbox) room(ctx context.Context, org grn.GRN, size int64) (bool, error) {
	email, err := s.Bytes(ctx, org)
	if err != nil {
		return false, err
	}
	left, limit, err := s.rooms.Room(ctx, org)
	if err != nil {
		return false, err
	}
	return email+size <= limit/100*int64(s.share) && size <= left, nil
}

// clearedAtOnce is the most objects one clearing deletes.
const clearedAtOnce = 500

// ClearObjects deletes from the store what no email holds. What the
// store does not delete stays listed and keeps nothing after it waiting.
func (s *Inbox) ClearObjects(ctx context.Context) error {
	if s.files == nil {
		return nil
	}
	q := db.New(s.pool)
	after := db.DueDeletionsParams{
		AfterDue: pgtype.Timestamptz{InfinityModifier: pgtype.NegativeInfinity, Valid: true}, Most: clearedAtOnce,
	}
	var refused error
	for {
		due, err := q.DueDeletions(ctx, after)
		if err != nil {
			return errorx.Wrap(err, "read the objects to delete", errorx.KindUnavailable)
		}
		if len(due) == 0 {
			break
		}
		after.AfterDue, after.AfterObject = due[len(due)-1].DueFrom, due[len(due)-1].Object
		names := make([]string, len(due))
		for i, d := range due {
			names[i] = d.Object
		}
		if err := s.files.Delete(ctx, names); err != nil {
			var some *blob.NotDeletedError
			if !errors.As(err, &some) {
				return errorx.Wrap(err, "delete attachments", errorx.KindUnavailable)
			}
			refused = errors.Join(refused, err)
			names = slices.DeleteFunc(names, func(name string) bool { return slices.Contains(some.Names, name) })
		}
		if err := q.UnlistDeletions(ctx, names); err != nil {
			return errorx.Wrap(err, "unlist the deleted", errorx.KindUnavailable)
		}
	}
	if refused != nil {
		return errorx.Wrap(refused, "delete attachments", errorx.KindUnavailable)
	}
	return nil
}

// ForgetOldFailures drops the counts of email the source no longer has.
func (s *Inbox) ForgetOldFailures(ctx context.Context, now time.Time) error {
	if err := db.New(s.pool).ForgetOldFailures(ctx, at(now.Add(-failureKept))); err != nil {
		return errorx.Wrap(err, "forget old failures", errorx.KindUnavailable)
	}
	return nil
}

// Retry has every email that was set aside tried again, and answers how
// many there were (ADR-0476 decision 8). Their Inbox rows go with it: one
// that the source no longer has would say for good that it is not read.
func (s *Inbox) Retry(ctx context.Context) (int64, error) {
	var n int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		rows, err := q.RetrySetAside(ctx)
		if err != nil {
			return err
		}
		n = int64(len(rows))
		for _, row := range rows {
			of := unreadID(row.SourceID, agentemail.Recipient{AddressID: row.AddressID.Bytes})
			if err := q.DeleteUnreadRows(ctx, db.DeleteUnreadRowsParams{OrgGrn: row.OrgGrn, OfID: id(of)}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, errorx.Wrap(err, "retry what was set aside", errorx.KindUnavailable)
	}
	return n, nil
}

// put seals the attachments into the store. Each piece is listed to be
// deleted first, and Keep takes it off the list, so that one whose email
// is never written does not stay.
func (s *Inbox) put(ctx context.Context, org grn.GRN, email uuid.UUID, all []letter.Attachment) ([]stored, []string, error) {
	var out []stored
	var objects []string
	for number, a := range all {
		for i := 0; i*cowork.PieceSize < len(a.Content); i++ {
			objects = append(objects, pieceName(email, number, i))
		}
		out = append(out, stored{number: number, size: int64(len(a.Content)), key: cowork.NewFileKey()})
	}
	if len(objects) > 0 {
		err := db.New(s.pool).ListForDeletion(ctx, db.ListForDeletionParams{
			Objects: objects, OrgGrn: org.String(), DueFrom: at(time.Now().Add(strayKept)),
		})
		if err != nil {
			return nil, nil, errorx.Wrap(err, "list the pieces to be written", errorx.KindUnavailable)
		}
	}
	for _, f := range out {
		content := all[f.number].Content
		for i := 0; i*cowork.PieceSize < len(content); i++ {
			name := pieceName(email, f.number, i)
			sealed, err := cowork.SealPiece(f.key, cowork.Piece{
				File: email.String() + "/" + strconv.Itoa(f.number), Size: f.size, Number: i, Object: name,
			}, content[i*cowork.PieceSize:min(len(content), (i+1)*cowork.PieceSize)])
			if err != nil {
				return nil, nil, err
			}
			if err := s.files.Put(ctx, name, sealed); err != nil {
				return nil, nil, errorx.Wrap(err, "store an attachment", errorx.KindUnavailable)
			}
		}
	}
	return out, objects, nil
}

// Keep implements agentemail.Inbound.
func (s *Inbox) Keep(ctx context.Context, to agentemail.Recipient, a agentemail.Arrival) error {
	email := uuid.New()
	l := &a.Letter
	// A spam's attachments are not kept (garam ADR-0482 decision 11).
	dropped := a.Spam && len(l.Attachments) > 0
	var size int64
	for _, one := range l.Attachments {
		if !dropped {
			size += int64(len(one.Content))
		}
	}
	var files []stored
	var objects []string
	attached := len(l.Attachments) > 0 && !dropped
	if attached || len(l.Text) > textKeptWhenFull {
		room, err := s.room(ctx, to.Org, size+int64(len(l.Text)))
		if err != nil {
			return err
		}
		if !room && len(l.Text) > textKeptWhenFull {
			l.Text, l.Cut = strings.ToValidUTF8(l.Text[:textKeptWhenFull], ""), true
		}
		if attached {
			if dropped = !room || s.files == nil; !dropped {
				if files, objects, err = s.put(ctx, to.Org, email, l.Attachments); err != nil {
					return err
				}
			}
		}
	}
	err := s.keys.WithSpaceKeys(ctx, "keep an email that came", func(tx pgx.Tx, keys seal.Keys) error {
		m := mailbox{q: db.New(tx), tx: tx, keys: keys, org: to.Org, bot: to.Bot}
		if err := m.q.HoldMailboxes(ctx, to.Org.String()); err != nil {
			return err
		}
		kept, err := m.q.EmailKept(ctx, db.EmailKeptParams{SourceID: a.SourceID, AddressID: id(to.AddressID)})
		if err != nil || kept {
			// The pieces stay listed, and are deleted.
			return err
		}
		return m.keep(ctx, email, to, a, dropped, files, objects)
	})
	return pgxerr.Classify(err, "keep an email that came", nil, nil)
}

func (m mailbox) keep(ctx context.Context, email uuid.UUID, to agentemail.Recipient, a agentemail.Arrival,
	dropped bool, files []stored, objects []string) error {
	l := a.Letter
	digestKey, err := m.digestKey(ctx)
	if err != nil {
		return err
	}
	var sender string
	if len(l.From) > 0 {
		sender = strings.ToLower(l.From[0].Address)
	}
	var messageDigest []byte
	repeated := false
	if l.MessageID != "" && sender != "" {
		messageDigest = digest(digestKey, "message", l.MessageID, sender)
		if repeated, err = m.q.MessageSeen(ctx, db.MessageSeenParams{
			OrgGrn: m.org.String(), BotGrn: m.bot.String(), MessageDigest: messageDigest,
		}); err != nil {
			return err
		}
	}
	// A held email is in no thread, and changes nothing of one.
	var thread uuid.UUID
	if !to.Held {
		if thread, err = m.thread(ctx, digestKey, sender, a); err != nil {
			return err
		}
	}
	content := said{From: l.From, To: l.To, Cc: l.Cc, ReplyTo: l.ReplyTo, Subject: l.Subject, Text: l.Text,
		MessageID: l.MessageID, InReplyTo: l.InReplyTo, References: l.References, Covers: a.Covers}
	for _, one := range l.Attachments {
		content.Attachments = append(content.Attachments, saidAttachment{Name: one.Name, Type: one.Type})
	}
	plain, err := json.Marshal(content)
	if err != nil {
		return err
	}
	sealed, version, err := m.seal(ctx, email, agentemail.ColumnEmail, string(plain))
	if err != nil {
		return err
	}
	if err := m.q.InsertEmail(ctx, db.InsertEmailParams{
		ID: id(email), OrgGrn: m.org.String(), BotGrn: m.bot.String(),
		ThreadID:  pgtype.UUID{Bytes: thread, Valid: !to.Held},
		AddressID: id(to.AddressID), SourceID: a.SourceID, ReceivedAt: at(a.ReceivedAt), Size: a.Size,
		Attachments: int32(len(l.Attachments)), Spam: a.Spam, Virus: a.Virus, SenderKnown: a.SenderKnown,
		Automatic: l.Automatic, Cut: l.Cut, AttachmentsDropped: dropped, Repeated: repeated, Held: to.Held,
		MessageDigest: messageDigest, ContentSealed: sealed, KeyVersion: version,
		KeptAt: at(a.KeptAt), VirusChecked: a.VirusChecked, SubjectSigned: a.Covers["subject"],
	}); err != nil {
		return err
	}
	for _, f := range files {
		key, version, err := m.seal(ctx, email, agentemail.ColumnFileKey,
			base64.StdEncoding.EncodeToString(f.key[:]), strconv.Itoa(f.number))
		if err != nil {
			return err
		}
		if err := m.q.InsertAttachment(ctx, db.InsertAttachmentParams{
			EmailID: id(email), Number: int32(f.number), OrgGrn: m.org.String(), Size: f.size,
			FileKeySealed: key, KeyVersion: version,
		}); err != nil {
			return err
		}
	}
	if len(objects) > 0 {
		if err := m.q.UnlistDeletions(ctx, objects); err != nil {
			return err
		}
	}
	if err := m.forget(ctx, a.SourceID, to); err != nil {
		return err
	}
	// Spam tells nobody (garam ADR-0482 decision 11).
	if to.Held || a.Spam {
		return nil
	}
	return m.tellCame(ctx, email, thread)
}

// tellCame puts the email's row in each Inbox that has one.
func (m mailbox) tellCame(ctx context.Context, email, thread uuid.UUID) error {
	rowOwners, err := m.owners(ctx)
	if err != nil {
		return err
	}
	link := m.bot.String() + "/email-thread/" + thread.String()
	for _, owner := range rowOwners {
		if err := m.q.InsertEmailRow(ctx, db.InsertEmailRowParams{
			OwnerGrn: owner, OrgGrn: m.org.String(), Link: link, ThreadID: id(thread), OfID: id(email),
		}); err != nil {
			return err
		}
	}
	return nil
}

// owners are whose Inbox has a row of an email: the bot and who is
// responsible for it. That is read as the email is kept: checking and
// storing take time, in which the person may have left.
func (m mailbox) owners(ctx context.Context) ([]string, error) {
	out := []string{m.bot.String()}
	reg, err := m.registration(ctx, true)
	if err != nil {
		return nil, err
	}
	person, err := m.responsible(ctx, reg)
	if err != nil || person.IsZero() {
		return out, err
	}
	active, err := m.activeMember(ctx, person)
	if err != nil || !active {
		return out, err
	}
	return append(out, person.String()), nil
}

// thread is the one the email joins: that of the first ID it names that is
// kept for the bot, where its sender is known and took part. Otherwise one
// is started.
func (m mailbox) thread(ctx context.Context, digestKey []byte, sender string, a agentemail.Arrival) (uuid.UUID, error) {
	var out pgtype.UUID
	if a.SenderKnown {
		var named []string
		if a.Covers["in-reply-to"] {
			named = append(named, a.Letter.InReplyTo...)
		}
		if a.Covers["references"] {
			named = append(named, a.Letter.References...)
		}
		for _, one := range named {
			found, err := m.q.ThreadOfID(ctx, db.ThreadOfIDParams{
				OrgGrn: m.org.String(), BotGrn: m.bot.String(),
				IDDigest: threadIDDigest(digestKey, one), AddressDigest: partyDigest(digestKey, sender),
			})
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return uuid.Nil, err
			}
			out = found
			break
		}
	}
	thread := uuid.UUID(out.Bytes)
	if out.Valid {
		if err := m.q.TouchThread(ctx, db.TouchThreadParams{ID: out, At: at(a.ReceivedAt)}); err != nil {
			return uuid.Nil, err
		}
	} else {
		thread = uuid.New()
		if err := m.q.InsertThread(ctx, db.InsertThreadParams{
			ID: id(thread), OrgGrn: m.org.String(), BotGrn: m.bot.String(), CreatedAt: at(a.ReceivedAt),
		}); err != nil {
			return uuid.Nil, err
		}
	}
	if a.SenderKnown {
		if err := m.q.AddParty(ctx, db.AddPartyParams{
			OrgGrn: m.org.String(), ThreadID: id(thread), AddressDigest: partyDigest(digestKey, sender),
		}); err != nil {
			return uuid.Nil, err
		}
	}
	return thread, nil
}

// seal seals s for a column of the email's rows.
func (m mailbox) seal(ctx context.Context, email uuid.UUID, column, s string, more ...string) ([]byte, int32, error) {
	key, err := m.keys.Write(ctx, seal.Owner{GRN: m.org.String()})
	if err != nil {
		return nil, 0, err
	}
	of, err := key.Derive(seal.Emails, email.String())
	if err != nil {
		return nil, 0, err
	}
	sealed, err := of.SealText(seal.Place{Column: column, Row: strings.Join(append([]string{m.org.String()}, more...), " ")}, s)
	return sealed, key.Version(), err
}

// keptDigestKey is the organization's, where one was drawn.
func (m mailbox) keptDigestKey(ctx context.Context) ([]byte, bool, error) {
	if _, err := m.q.GetDigestKey(ctx, m.org.String()); errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	} else if err != nil {
		return nil, false, err
	}
	key, err := m.digestKey(ctx)
	return key, err == nil, err
}

// unreadID tells the row of one email that could not be read.
func unreadID(sourceID string, to agentemail.Recipient) uuid.UUID {
	return uuid.NewSHA1(to.AddressID, []byte(sourceID))
}

func (m mailbox) forget(ctx context.Context, sourceID string, to agentemail.Recipient) error {
	if err := m.q.ForgetFailures(ctx, db.ForgetFailuresParams{SourceID: sourceID, AddressID: id(to.AddressID)}); err != nil {
		return err
	}
	return m.q.DeleteUnreadRows(ctx, db.DeleteUnreadRowsParams{OrgGrn: m.org.String(), OfID: id(unreadID(sourceID, to))})
}

// Failed implements agentemail.Inbound.
func (s *Inbox) Failed(ctx context.Context, sourceID string, to agentemail.Recipient, limit int) (bool, error) {
	var setAside bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		var err error
		setAside, err = q.CountFailure(ctx, db.CountFailureParams{
			SourceID: sourceID, AddressID: id(to.AddressID), OrgGrn: to.Org.String(), BotGrn: to.Bot.String(),
			Bound: int32(limit),
		})
		if err != nil || !setAside || to.Responsible.IsZero() || to.Held {
			return err
		}
		return q.InsertUnreadRow(ctx, db.InsertUnreadRowParams{
			OwnerGrn: to.Responsible.String(), OrgGrn: to.Org.String(), Link: to.Bot.String(),
			OfID: id(unreadID(sourceID, to)), Most: unreadRows,
		})
	})
	if err != nil {
		return false, errorx.Wrap(err, "count a failed take", errorx.KindUnavailable)
	}
	return setAside, nil
}
