package agentemail

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Policy is whether a bot's email goes at once or waits for a press.
type Policy string

// The two values.
const (
	PolicyAllow Policy = "allow"
	PolicyAsk   Policy = "ask"
)

// maxReaders is the most people and teams that read beside the one who
// answers.
const maxReaders = 100

// Choice is the address a request chooses.
type Choice struct {
	Name   string
	Domain uuid.UUID
}

// Request is the whole of what a person sets of a bot's email.
type Request struct {
	On      bool
	Value   Policy
	Version int64
	// Address is needed to turn email on while the bot has none.
	Address *Choice
	// Responsible is left as it is where empty.
	Responsible grn.GRN
	// Readers are the people and teams who read; who is left out is
	// taken off.
	Readers []grn.GRN
}

// Address is an address of a bot.
type Address struct {
	ID      uuid.UUID
	Address string
	Kind    Kind
}

// Settings is a bot's email as it is set.
type Settings struct {
	On      bool
	Value   Policy
	Version int64
	// Addresses are those the bot holds.
	Addresses []Address
	// Responsible is empty where nobody is.
	Responsible grn.GRN
	Readers     []grn.GRN
}

// Registration is what a bot's registration says of it. The zero value is
// a cluster's bot, which has none.
type Registration struct {
	Registered bool
	Ended      bool
	Owner      grn.GRN
}

// Facts is what Decide reads of a bot and of what a request names.
type Facts struct {
	Registration Registration
	Version      int64
	// Own is the address the bot holds of its own whose domain has not
	// ended, or empty.
	Own string
	// Answerer is who bot_answerers names, or empty.
	Answerer grn.GRN
	// Chosen is the address the request chooses, DomainReceives whether
	// its domain is connected and receives, and TakenBefore whether
	// another bot ever had it.
	Chosen         string
	DomainReceives bool
	TakenBefore    bool
	// ActiveResponsible is whether the person the request names is an
	// active member, and ReadersKnown whether each reader is an active
	// member or a team of the organization.
	ActiveResponsible bool
	ReadersKnown      bool
}

// The 400 and 409 reasons of the settings.
const (
	ReasonSettingsChanged   = "email.settings_changed"
	ReasonResponsible       = "email.responsible"
	ReasonHasResponsible    = "email.has_responsible"
	ReasonReader            = "email.reader"
	ReasonRegistrationEnded = "email.registration_ended"
)

// Why a request is refused.
var (
	ErrSettingsChanged = errorx.NewWithReason(errorx.KindFailedPrecondition,
		errorx.Reason{Code: ReasonSettingsChanged}, "the settings were changed since they were read")
	ErrDomainState = errorx.NewWithReason(errorx.KindFailedPrecondition,
		errorx.Reason{Code: ReasonState}, "the domain is not one that is connected and receives")
	ErrResponsible = errorx.NewWithReason(errorx.KindInvalidArgument,
		errorx.Reason{Code: ReasonResponsible}, "this person cannot answer for the bot")
	ErrReader = errorx.NewWithReason(errorx.KindInvalidArgument,
		errorx.Reason{Code: ReasonReader}, "a reader is an active member or a team of the organization")
	ErrRegistrationEnded = errorx.NewWithReason(errorx.KindFailedPrecondition,
		errorx.Reason{Code: ReasonRegistrationEnded}, "the bot's registration has ended")
	ErrNoBot = errorx.New(errorx.KindNotFound, "no such bot that may have email")
	// ErrHasResponsible refuses to name who answers where somebody does.
	ErrHasResponsible = errorx.NewWithReason(errorx.KindFailedPrecondition,
		errorx.Reason{Code: ReasonHasResponsible}, "somebody is responsible for this email")
	// ErrKeepsEmail refuses a deletion that asks for the bot's email to
	// be deleted with it, which garam does not do yet.
	ErrKeepsEmail = errorx.New(errorx.KindFailedPrecondition, "this garam cannot delete a bot's email yet")
	errValue      = errorx.New(errorx.KindInvalidArgument, "the value is allow or ask")
	errNoAddress  = errorx.New(errorx.KindInvalidArgument, "an address is needed to turn email on")
)

// Plan is what a request that may be carried out changes beside the
// settings and the readers.
type Plan struct {
	// Give is that the bot is given the chosen address.
	Give bool
	// Answerer is who bot_answerers is to name, or empty where it stays.
	Answerer grn.GRN
}

// Decide answers what a request changes, or why it is refused.
func Decide(r Request, f Facts) (Plan, error) {
	var p Plan
	switch {
	case r.Value != PolicyAllow && r.Value != PolicyAsk:
		return p, errValue
	case f.Registration.Ended:
		return p, ErrRegistrationEnded
	case r.Version != f.Version:
		return p, ErrSettingsChanged
	case len(r.Readers) > maxReaders || !f.ReadersKnown:
		return p, ErrReader
	}
	if r.Address != nil && f.Chosen != f.Own {
		switch {
		case f.Own != "" || f.TakenBefore:
			return p, ErrAddressUsed
		case !f.DomainReceives:
			return p, ErrDomainState
		}
		p.Give = true
	}
	if r.On && f.Own == "" && !p.Give {
		return p, errNoAddress
	}
	switch {
	case r.Responsible.IsZero():
		if r.On && !f.Registration.Registered && f.Answerer.IsZero() {
			return p, ErrResponsible
		}
	case !f.ActiveResponsible:
		return p, ErrResponsible
	case f.Registration.Registered:
		// Its owner answers for it with no row.
		if r.Responsible != f.Registration.Owner {
			return p, ErrResponsible
		}
	case r.Responsible != f.Answerer:
		p.Answerer = r.Responsible
	}
	return p, nil
}

// Unowned is a bot's email nobody is responsible for.
type Unowned struct {
	Bot       grn.GRN
	Addresses []Address
}

// Mailboxes keeps bots' addresses, settings and readers.
type Mailboxes interface {
	// Configure reads the facts of a request, asks Decide, and writes
	// what it answers, in one transaction. It answers ErrNoBot for a
	// bot that can have no email, and ErrNotFound for a domain that is
	// not the organization's.
	Configure(ctx context.Context, org, bot grn.GRN, r Request) (Settings, error)
	// MayRead answers whether the person is an active member who
	// answers for the bot or is among its readers. No role does.
	MayRead(ctx context.Context, org, bot, person grn.GRN) (bool, error)
	// PolicyKnows answers whether the policy service can be asked about
	// the bot, which it cannot of one that is gone.
	PolicyKnows(ctx context.Context, bot grn.GRN) (bool, error)
	// Read answers a bot's email, version 0 of one never set, and
	// ErrNoBot for a bot that can have none.
	Read(ctx context.Context, org, bot grn.GRN) (Settings, error)
	// Name makes person answer for email nobody answers for, and answers
	// ErrNoBot for a bot that never had email.
	Name(ctx context.Context, org, bot, person grn.GRN) (Settings, error)
	// Unowned answers, in the order of their GRNs and after after, up to
	// limit bots whose email nobody answers for.
	Unowned(ctx context.Context, org grn.GRN, after string, limit int) ([]Unowned, error)
	// PartyNames answers what those of parties that have a name are
	// called.
	PartyNames(ctx context.Context, org grn.GRN, parties []grn.GRN) (map[grn.GRN]string, error)
}

// Recipients is the address book of bots' email.
type Recipients struct{ repo Mailboxes }

// NewRecipients builds the service.
func NewRecipients(repo Mailboxes) *Recipients { return &Recipients{repo: repo} }

// Configure turns a bot's email on or off and sets who it is for.
func (s *Recipients) Configure(ctx context.Context, org, bot grn.GRN, r Request) (Settings, error) {
	if r.Address != nil {
		if err := LocalName(r.Address.Name); err != nil {
			return Settings{}, err
		}
	}
	slices.SortFunc(r.Readers, func(a, b grn.GRN) int { return strings.Compare(a.String(), b.String()) })
	r.Readers = slices.Compact(r.Readers)
	// Before the store, which asks after each under the organization's
	// lock.
	if len(r.Readers) > maxReaders {
		return Settings{}, ErrReader
	}
	return s.repo.Configure(ctx, org, bot, r)
}

// MayReadAll answers whether every one of those who asked in a run may
// read a bot's email. A request that names no run has nobody who asked,
// and may not.
func (s *Recipients) MayReadAll(ctx context.Context, org, bot grn.GRN, askers []grn.GRN) (bool, error) {
	for _, asker := range askers {
		may, err := s.repo.MayRead(ctx, org, bot, asker)
		if err != nil || !may {
			return false, err
		}
	}
	return len(askers) > 0, nil
}

// PolicyKnows answers whether the policy service can be asked about the
// bot.
func (s *Recipients) PolicyKnows(ctx context.Context, bot grn.GRN) (bool, error) {
	return s.repo.PolicyKnows(ctx, bot)
}

// Read answers a bot's email.
func (s *Recipients) Read(ctx context.Context, org, bot grn.GRN) (Settings, error) {
	return s.repo.Read(ctx, org, bot)
}

// Name makes person answer for email nobody answers for.
func (s *Recipients) Name(ctx context.Context, org, bot, person grn.GRN) (Settings, error) {
	return s.repo.Name(ctx, org, bot, person)
}

// Unowned lists the bots whose email nobody answers for.
func (s *Recipients) Unowned(ctx context.Context, org grn.GRN, after string, limit int) ([]Unowned, error) {
	return s.repo.Unowned(ctx, org, after, limit)
}

// PartyNames answers what people, teams and bots are called.
func (s *Recipients) PartyNames(ctx context.Context, org grn.GRN, parties []grn.GRN) (map[grn.GRN]string, error) {
	return s.repo.PartyNames(ctx, org, parties)
}
