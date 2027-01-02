package postgres

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/agentemail/postgres/db"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/orgchange"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/sealedtext"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Mailboxes implements agentemail.Mailboxes. Addresses are sealed under
// their organization's space key.
type Mailboxes struct {
	pool *pgxpool.Pool
	keys sealedtext.KeySpace
}

// NewMailboxes builds the store.
func NewMailboxes(pool *pgxpool.Pool, keys sealedtext.KeySpace) *Mailboxes {
	return &Mailboxes{pool: pool, keys: keys}
}

var _ agentemail.Mailboxes = (*Mailboxes)(nil)

// PolicyKnows implements agentemail.Mailboxes.
func (s *Mailboxes) PolicyKnows(ctx context.Context, bot grn.GRN) (bool, error) {
	known, err := db.New(s.pool).PolicyKnows(ctx, bot.String())
	if err != nil {
		return false, errorx.Wrap(err, "ask whether the policy knows a bot")
	}
	return known, nil
}

// MayRead implements agentemail.Mailboxes.
func (s *Mailboxes) MayRead(ctx context.Context, org, bot, person grn.GRN) (bool, error) {
	may, err := db.New(s.pool).MayRead(ctx, db.MayReadParams{
		OrgGrn: org.String(), BotGrn: bot.String(), PersonGrn: person.String(),
	})
	if err != nil {
		return false, errorx.Wrap(err, "ask who reads a bot's email")
	}
	return may, nil
}

// Configure implements agentemail.Mailboxes.
func (s *Mailboxes) Configure(ctx context.Context, org, bot grn.GRN, r agentemail.Request) (agentemail.Settings, error) {
	var out agentemail.Settings
	err := s.keys.WithSpaceKeys(ctx, "set a bot's email", func(tx pgx.Tx, keys seal.Keys) error {
		m := mailbox{q: db.New(tx), tx: tx, keys: keys, org: org, bot: bot}
		var err error
		out, err = m.configure(ctx, r)
		return err
	})
	if err != nil {
		return agentemail.Settings{}, err
	}
	return out, nil
}

// mailbox is one bot's email in a transaction.
type mailbox struct {
	q        *db.Queries
	tx       pgx.Tx
	keys     seal.Keys
	org, bot grn.GRN
}

func (m mailbox) configure(ctx context.Context, r agentemail.Request) (agentemail.Settings, error) {
	var none agentemail.Settings
	if err := m.q.HoldMailboxes(ctx, m.org.String()); err != nil {
		return none, err
	}
	var f agentemail.Facts
	var err error
	set, err := m.q.GetSettings(ctx, db.GetSettingsParams{OrgGrn: m.org.String(), BotGrn: m.bot.String()})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return none, err
	}
	f.Version = set.Version
	wasOn := set.Enabled
	if f.Registration, err = m.registration(ctx, set.Version > 0); err != nil {
		return none, err
	}
	if f.Own, err = m.own(ctx); err != nil {
		return none, err
	}
	var chosen chosenAddress
	if r.Address != nil {
		if chosen, err = m.chosen(ctx, *r.Address); err != nil {
			return none, err
		}
		f.Chosen, f.DomainReceives, f.TakenBefore = chosen.address, chosen.receives, chosen.takenBefore
	}
	if f.Answerer, err = botpg.Answerer(ctx, m.tx, m.org, m.bot); err != nil {
		return none, err
	}
	if !r.Responsible.IsZero() {
		if f.ActiveResponsible, err = m.activeMember(ctx, r.Responsible); err != nil {
			return none, err
		}
	}
	if f.ReadersKnown, err = m.readersKnown(ctx, r.Readers); err != nil {
		return none, err
	}
	plan, err := agentemail.Decide(r, f)
	if err != nil {
		return none, err
	}
	// A cluster's bot that is gone keeps what it had, and is given
	// nothing new.
	if !f.Registration.Registered && (f.Version == 0 || plan.Give || r.On && !wasOn) {
		live, err := m.q.LiveBot(ctx, db.LiveBotParams{BotGrn: m.bot.String(), OrgGrn: m.org.String()})
		if err != nil {
			return none, err
		}
		if !live {
			return none, agentemail.ErrNoBot
		}
	}
	before, err := m.logged(ctx, f.Registration)
	if err != nil {
		return none, err
	}

	if err := m.q.SetSettings(ctx, db.SetSettingsParams{
		OrgGrn: m.org.String(), BotGrn: m.bot.String(), Enabled: r.On, Value: string(r.Value),
	}); err != nil {
		return none, err
	}
	if err := m.q.ClearReaders(ctx, db.ClearReadersParams{OrgGrn: m.org.String(), BotGrn: m.bot.String()}); err != nil {
		return none, err
	}
	for _, reader := range r.Readers {
		if err := m.q.AddReader(ctx, db.AddReaderParams{
			OrgGrn: m.org.String(), BotGrn: m.bot.String(), ReaderGrn: reader.String(),
		}); err != nil {
			return none, err
		}
	}
	if plan.Give {
		if err := m.give(ctx, chosen); err != nil {
			return none, err
		}
	}
	if !plan.Answerer.IsZero() {
		if err := botpg.SetAnswerer(ctx, m.tx, m.org, m.bot, plan.Answerer); err != nil {
			return none, err
		}
	}
	if err := m.record(ctx, f.Registration, before); err != nil {
		return none, err
	}
	return m.settings(ctx, f.Registration)
}

// loggedSettings is what the access log keeps of a bot's email before or
// after a change. It holds no address.
type loggedSettings struct {
	On          bool     `json:"on"`
	Value       string   `json:"value"`
	Responsible string   `json:"responsible,omitempty"`
	Readers     []string `json:"readers,omitempty"`
}

func (m mailbox) logged(ctx context.Context, reg agentemail.Registration) (loggedSettings, error) {
	out := loggedSettings{Value: string(agentemail.PolicyAllow)}
	set, err := m.q.GetSettings(ctx, db.GetSettingsParams{OrgGrn: m.org.String(), BotGrn: m.bot.String()})
	switch {
	case err == nil:
		out.On, out.Value = set.Enabled, set.Value
	case !errors.Is(err, pgx.ErrNoRows):
		return out, err
	}
	responsible, err := m.responsible(ctx, reg)
	if err != nil {
		return out, err
	}
	if !responsible.IsZero() {
		out.Responsible = responsible.String()
	}
	out.Readers, err = m.q.ListReaders(ctx, db.ListReadersParams{OrgGrn: m.org.String(), BotGrn: m.bot.String()})
	return out, err
}

// record writes the access log's line of a request's change, in its
// transaction.
func (m mailbox) record(ctx context.Context, reg agentemail.Registration, before loggedSettings) error {
	if !orgchange.Requested(ctx) {
		return nil
	}
	after, err := m.logged(ctx, reg)
	if err != nil {
		return err
	}
	was, err := json.Marshal(before)
	if err != nil {
		return err
	}
	is, err := json.Marshal(after)
	if err != nil {
		return err
	}
	return m.q.RecordEmailChange(ctx, db.RecordEmailChangeParams{
		OrgGrn: m.org.String(), BotGrn: m.bot.String(), Before: was, After: is,
	})
}

// registration answers ErrNoBot for what can have no email.
func (m mailbox) registration(ctx context.Context, hadEmail bool) (agentemail.Registration, error) {
	row, err := m.q.RegistrationOf(ctx, db.RegistrationOfParams{BotGrn: m.bot.String(), OrgGrn: m.org.String()})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		cluster, err := m.q.ClusterBot(ctx, db.ClusterBotParams{BotGrn: m.bot.String(), OrgGrn: m.org.String()})
		switch {
		case err != nil || cluster:
			return agentemail.Registration{}, err
		case hadEmail:
			// Its registration went with its owner's account, and its
			// email stays.
			return agentemail.Registration{Registered: true, Ended: true}, nil
		}
		return agentemail.Registration{}, agentemail.ErrNoBot
	case err != nil:
		return agentemail.Registration{}, err
	case row.State == "ended":
		return agentemail.Registration{Registered: true, Ended: true}, nil
	case row.State != "active":
		return agentemail.Registration{}, agentemail.ErrNoBot
	}
	owner, err := grn.Parse(row.OwnerGrn)
	return agentemail.Registration{Registered: true, Owner: owner}, err
}

func (m mailbox) activeMember(ctx context.Context, person grn.GRN) (bool, error) {
	_, err := m.q.ActiveMember(ctx, db.ActiveMemberParams{OrgGrn: m.org.String(), UserGrn: person.String()})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (m mailbox) readersKnown(ctx context.Context, readers []grn.GRN) (bool, error) {
	for _, reader := range readers {
		known, err := m.activeMember(ctx, reader)
		if err != nil {
			return false, err
		}
		if known {
			continue
		}
		_, err = m.q.Team(ctx, db.TeamParams{OrgGrn: m.org.String(), Grn: reader.String()})
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
	}
	return true, nil
}

// held answers the addresses the bot holds, with those whose domain has
// ended told apart.
func (m mailbox) held(ctx context.Context) (live, all []agentemail.Address, err error) {
	rows, err := m.q.HeldAddresses(ctx, db.HeldAddressesParams{OrgGrn: m.org.String(), BotGrn: m.bot.String()})
	if err != nil {
		return nil, nil, err
	}
	for _, row := range rows {
		key, err := m.keys.Version(ctx, seal.Owner{GRN: m.org.String()}, row.KeyVersion)
		if err != nil {
			return nil, nil, err
		}
		of, err := key.Derive(seal.Emails, uuid.UUID(row.ID.Bytes).String())
		if err != nil {
			return nil, nil, err
		}
		said, err := of.Open(seal.Place{Column: agentemail.ColumnAddress, Row: m.org.String()}, row.NameSealed)
		if err != nil {
			return nil, nil, errorx.Wrap(err, agentemail.ColumnAddress)
		}
		a := agentemail.Address{ID: row.ID.Bytes, Address: string(said), Kind: agentemail.Kind(row.Kind)}
		all = append(all, a)
		if row.DomainState != string(agentemail.StateEnded) {
			live = append(live, a)
		}
	}
	return live, all, nil
}

// own is the address the bot holds of its own on a domain that has not
// ended.
func (m mailbox) own(ctx context.Context) (string, error) {
	live, _, err := m.held(ctx)
	if err != nil {
		return "", err
	}
	for _, a := range live {
		if a.Kind == agentemail.KindOwn {
			return a.Address, nil
		}
	}
	return "", nil
}

// chosenAddress is the address a request chooses, and the row it has
// where the organization gave it before.
type chosenAddress struct {
	address               string
	domain                uuid.UUID
	digest                []byte
	row                   uuid.UUID
	receives, takenBefore bool
}

func (m mailbox) chosen(ctx context.Context, c agentemail.Choice) (chosenAddress, error) {
	d, err := m.q.ShareDomain(ctx, db.ShareDomainParams{ID: id(c.Domain), OrgGrn: m.org.String()})
	if errors.Is(err, pgx.ErrNoRows) {
		return chosenAddress{}, agentemail.ErrNotFound
	}
	if err != nil {
		return chosenAddress{}, err
	}
	out := chosenAddress{
		address: c.Name + "@" + d.Name, domain: c.Domain,
		receives: d.State == string(agentemail.StateConnected) && d.Receives,
	}
	key, err := m.digestKey(ctx)
	if err != nil {
		return chosenAddress{}, err
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(out.address))
	out.digest = mac.Sum(nil)
	row, err := m.q.AddressByDigest(ctx, db.AddressByDigestParams{OrgGrn: m.org.String(), NameDigest: out.digest})
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return chosenAddress{}, err
	}
	out.row = row.Bytes
	out.takenBefore, err = m.q.HadByAnother(ctx, db.HadByAnotherParams{AddressID: row, BotGrn: m.bot.String()})
	return out, err
}

// digestKey is the organization's, drawn at its first use.
func (m mailbox) digestKey(ctx context.Context) ([]byte, error) {
	owner := seal.Owner{GRN: m.org.String()}
	place := seal.Place{Column: agentemail.ColumnDigestKey, Row: m.org.String()}
	row, err := m.q.GetDigestKey(ctx, m.org.String())
	if err == nil {
		key, err := m.keys.Version(ctx, owner, row.KeyVersion)
		if err != nil {
			return nil, err
		}
		of, err := key.Derive(seal.Emails, m.org.String())
		if err != nil {
			return nil, err
		}
		return of.Open(place, row.DigestKeySealed)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	drawn := make([]byte, sha256.Size)
	rand.Read(drawn)
	key, err := m.keys.Write(ctx, owner)
	if err != nil {
		return nil, err
	}
	of, err := key.Derive(seal.Emails, m.org.String())
	if err != nil {
		return nil, err
	}
	sealed, err := of.Seal(place, drawn)
	if err != nil {
		return nil, err
	}
	return drawn, m.q.InsertDigestKey(ctx, db.InsertDigestKeyParams{
		OrgGrn: m.org.String(), DigestKeySealed: sealed, KeyVersion: key.Version(),
	})
}

// give has the bot hold the address, under the row it had before where it
// had one.
func (m mailbox) give(ctx context.Context, c chosenAddress) error {
	now := time.Now()
	if c.row == uuid.Nil {
		c.row = uuid.New()
		key, err := m.keys.Write(ctx, seal.Owner{GRN: m.org.String()})
		if err != nil {
			return err
		}
		of, err := key.Derive(seal.Emails, c.row.String())
		if err != nil {
			return err
		}
		sealed, err := of.SealText(seal.Place{Column: agentemail.ColumnAddress, Row: m.org.String()}, c.address)
		if err != nil {
			return err
		}
		if err := m.q.InsertAddress(ctx, db.InsertAddressParams{
			ID: id(c.row), OrgGrn: m.org.String(), DomainID: id(c.domain), Kind: string(agentemail.KindOwn),
			NameSealed: sealed, NameDigest: c.digest, KeyVersion: key.Version(), CreatedAt: at(now),
		}); err != nil {
			return err
		}
	} else if err := m.q.MoveAddress(ctx, db.MoveAddressParams{
		ID: id(c.row), DomainID: id(c.domain), OrgGrn: m.org.String(),
	}); err != nil {
		return err
	}
	return m.q.HoldAddress(ctx, db.HoldAddressParams{
		AddressID: id(c.row), OrgGrn: m.org.String(), BotGrn: m.bot.String(), HeldFrom: at(now),
	})
}

// responsible is the owner of an active registration, or who
// bot_answerers names.
func (m mailbox) responsible(ctx context.Context, reg agentemail.Registration) (grn.GRN, error) {
	if reg.Registered && !reg.Ended {
		return reg.Owner, nil
	}
	return botpg.Answerer(ctx, m.tx, m.org, m.bot)
}

// settings reads what is set.
func (m mailbox) settings(ctx context.Context, reg agentemail.Registration) (agentemail.Settings, error) {
	var none agentemail.Settings
	set, err := m.q.GetSettings(ctx, db.GetSettingsParams{OrgGrn: m.org.String(), BotGrn: m.bot.String()})
	if err != nil {
		return none, err
	}
	out := agentemail.Settings{On: set.Enabled, Value: agentemail.Policy(set.Value), Version: set.Version}
	if _, out.Addresses, err = m.held(ctx); err != nil {
		return none, err
	}
	if out.Responsible, err = m.responsible(ctx, reg); err != nil {
		return none, err
	}
	readers, err := m.q.ListReaders(ctx, db.ListReadersParams{OrgGrn: m.org.String(), BotGrn: m.bot.String()})
	if err != nil {
		return none, err
	}
	for _, r := range readers {
		reader, err := grn.Parse(r)
		if err != nil {
			return none, err
		}
		out.Readers = append(out.Readers, reader)
	}
	return out, nil
}

// Read implements agentemail.Mailboxes.
func (s *Mailboxes) Read(ctx context.Context, org, bot grn.GRN) (agentemail.Settings, error) {
	var out agentemail.Settings
	err := s.keys.WithSpaceKeys(ctx, "read a bot's email", func(tx pgx.Tx, keys seal.Keys) error {
		m := mailbox{q: db.New(tx), tx: tx, keys: keys, org: org, bot: bot}
		version, err := m.version(ctx)
		if err != nil {
			return err
		}
		reg, err := m.registration(ctx, version > 0)
		if err != nil {
			return err
		}
		if version > 0 {
			out, err = m.settings(ctx, reg)
			return err
		}
		out = agentemail.Settings{Value: agentemail.PolicyAllow}
		out.Responsible, err = m.responsible(ctx, reg)
		return err
	})
	if err != nil {
		return agentemail.Settings{}, err
	}
	return out, nil
}

// Name implements agentemail.Mailboxes.
func (s *Mailboxes) Name(ctx context.Context, org, bot, person grn.GRN) (agentemail.Settings, error) {
	var out agentemail.Settings
	err := s.keys.WithSpaceKeys(ctx, "name who answers for a bot's email", func(tx pgx.Tx, keys seal.Keys) error {
		m := mailbox{q: db.New(tx), tx: tx, keys: keys, org: org, bot: bot}
		if err := m.q.HoldMailboxes(ctx, org.String()); err != nil {
			return err
		}
		version, err := m.version(ctx)
		if err != nil {
			return err
		}
		if version == 0 {
			return agentemail.ErrNoBot
		}
		reg, err := m.registration(ctx, true)
		if err != nil {
			return err
		}
		now, err := m.responsible(ctx, reg)
		if err != nil {
			return err
		}
		if !now.IsZero() {
			return agentemail.ErrHasResponsible
		}
		active, err := m.activeMember(ctx, person)
		if err != nil {
			return err
		}
		if !active {
			return agentemail.ErrResponsible
		}
		before, err := m.logged(ctx, reg)
		if err != nil {
			return err
		}
		if err := botpg.SetAnswerer(ctx, tx, org, bot, person); err != nil {
			return err
		}
		// Who saves what they read before this is told it changed.
		if err := m.q.BumpSettings(ctx, db.BumpSettingsParams{OrgGrn: org.String(), BotGrn: bot.String()}); err != nil {
			return err
		}
		if err := m.record(ctx, reg, before); err != nil {
			return err
		}
		out, err = m.settings(ctx, reg)
		return err
	})
	if err != nil {
		return agentemail.Settings{}, err
	}
	return out, nil
}

// Unowned implements agentemail.Mailboxes.
func (s *Mailboxes) Unowned(ctx context.Context, org grn.GRN, after string, limit int) ([]agentemail.Unowned, error) {
	var out []agentemail.Unowned
	err := s.keys.WithSpaceKeys(ctx, "list the email nobody answers for", func(tx pgx.Tx, keys seal.Keys) error {
		out = nil
		bots, err := db.New(tx).UnownedBots(ctx, db.UnownedBotsParams{OrgGrn: org.String(), After: after, Most: int32(limit)})
		if err != nil {
			return err
		}
		for _, one := range bots {
			bot, err := grn.Parse(one)
			if err != nil {
				return err
			}
			m := mailbox{q: db.New(tx), tx: tx, keys: keys, org: org, bot: bot}
			_, addresses, err := m.held(ctx)
			if err != nil {
				return err
			}
			out = append(out, agentemail.Unowned{Bot: bot, Addresses: addresses})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// PartyNames implements agentemail.Mailboxes.
func (s *Mailboxes) PartyNames(ctx context.Context, org grn.GRN, parties []grn.GRN) (map[grn.GRN]string, error) {
	asked := make([]string, len(parties))
	for i, p := range parties {
		asked[i] = p.String()
	}
	rows, err := db.New(s.pool).PartyNames(ctx, db.PartyNamesParams{OrgGrn: org.String(), Grns: asked})
	if err != nil {
		return nil, errorx.Wrap(err, "name the parties of email")
	}
	out := make(map[grn.GRN]string, len(rows))
	for _, row := range rows {
		party, err := grn.Parse(row.Grn)
		if err != nil {
			return nil, err
		}
		out[party] = row.Name
	}
	return out, nil
}

// version is that of the bot's settings, 0 where it has none.
func (m mailbox) version(ctx context.Context) (int64, error) {
	set, err := m.q.GetSettings(ctx, db.GetSettingsParams{OrgGrn: m.org.String(), BotGrn: m.bot.String()})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return set.Version, err
}
