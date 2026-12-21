// Package botrecord owns what garam records of a bot beside where it
// runs: a person's own bots outside any organization, and the switch
// that turns one bot off (ADR-0362 decisions 1 and 9, ADR-0368).
//
// A bot an organization declares on a cluster is the organization's,
// and one a member registers with it is that member's; their records
// are internal/bot's and internal/registration's. A personal bot is a
// person's alone: the person's device declares it with the person's
// session, and garam draws its identifier. Any bot can be switched
// off, and a bot switched off is refused every exchange for its token
// until it is switched on again.
package botrecord

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ServiceType is a bot's GRN service type, whatever owns it.
const ServiceType = "bot"

// Bounds on a person's own bots.
const (
	// MaxPersonalBots is how many personal bots one person holds.
	MaxPersonalBots = 50
	// MaxName bounds what the person calls a bot.
	MaxName = 128
)

// identifierBytes is the randomness of a drawn identifier, rendered as
// twice as many hex digits: 128 bits, so no two bots draw one.
const identifierBytes = 16

// Sentinel errors.
var (
	// ErrBotNotFound is a personal bot that is not the caller's, as one
	// that does not exist is, and an organization's bot that the
	// organization neither declares nor holds a live registration of.
	ErrBotNotFound = errorx.New(errorx.KindNotFound, "bot not found")
	// ErrTooManyBots refuses a person's bot past MaxPersonalBots.
	ErrTooManyBots = errorx.New(errorx.KindResourceExhausted,
		"the person holds as many personal bots as one person may")
	// ErrNameInvalid refuses a name that is empty, over MaxName or not
	// UTF-8.
	ErrNameInvalid = errorx.New(errorx.KindInvalidArgument, "a bot's name is 1 to 128 characters")
)

// PersonalBot is a bot a person owns outside any organization. Every
// field is persisted and the type holds no invariant over them, so it
// is a data carrier (ADR-0069).
type PersonalBot struct {
	GRN       grn.GRN
	Owner     grn.GRN
	Name      string
	CreatedAt time.Time
	// SwitchedOffAt is when the bot was switched off, nil while on.
	SwitchedOffAt *time.Time
}

// Switch is an organization's bot's switch: when it was switched off,
// nil while it is on.
type Switch struct {
	Bot           grn.GRN
	SwitchedOffAt *time.Time
}

// Store keeps personal bots and every bot's switch.
type Store interface {
	// DeclarePersonal records bot, owned by owner and called name. Past
	// MaxPersonalBots of owner's it is ErrTooManyBots; an owner who is
	// no person garam holds is ErrBotNotFound.
	DeclarePersonal(ctx context.Context, owner, bot grn.GRN, name string) (PersonalBot, error)
	// ListPersonal answers owner's personal bots, oldest first.
	ListPersonal(ctx context.Context, owner grn.GRN) ([]PersonalBot, error)
	// GetPersonal answers the personal bot, or ErrBotNotFound.
	GetPersonal(ctx context.Context, bot grn.GRN) (PersonalBot, error)
	// DeletePersonal deletes owner's bot, or answers ErrBotNotFound
	// where owner holds none of that GRN.
	DeletePersonal(ctx context.Context, owner, bot grn.GRN) error
	// SwitchPersonal switches owner's bot off, or on where off is
	// false, and answers it; one owner does not hold is ErrBotNotFound.
	// Switching it to the state it is in changes nothing.
	SwitchPersonal(ctx context.Context, owner, bot grn.GRN, off bool) (PersonalBot, error)
	// SwitchOf answers the switch of bot, a bot of organization. A bot
	// that is not under organization is ErrBotNotFound.
	SwitchOf(ctx context.Context, organization, bot grn.GRN) (Switch, error)
	// SetSwitch switches bot, a bot of organization, off, or on where
	// off is false, and answers its switch. Switching it to the state
	// it is in changes nothing. A bot that is not under organization is
	// ErrBotNotFound.
	SetSwitch(ctx context.Context, organization, bot grn.GRN, off bool) (Switch, error)
	// SwitchedOff reports whether bot, of any owner, is switched off,
	// read in organization's switches for a bot under it and in the
	// bot's own record for a personal one.
	SwitchedOff(ctx context.Context, organization, bot grn.GRN) (bool, error)
}

// NewPersonalBotGRN draws a personal bot's GRN,
// `grn:root/iam/bot/pb-<32 hex>`: an identifier with no meaning, which
// no other bot is given (ADR-0362 decision 1).
func NewPersonalBotGRN() (grn.GRN, error) {
	b := make([]byte, identifierBytes)
	if _, err := rand.Read(b); err != nil {
		return grn.GRN{}, errorx.Wrap(err, "botrecord: draw an identifier", errorx.KindInternal)
	}
	return grn.New(grn.RootOwner, ServiceType, "pb-"+hex.EncodeToString(b)), nil
}

// IsPersonal reports whether g is a personal bot's GRN: a bot under
// the root owner.
func IsPersonal(g grn.GRN) bool {
	return g.Organization == grn.RootOwner && g.Service == "iam" && g.ServiceType == ServiceType && g.Locator == "" &&
		g.Validate() == nil
}

// CheckName refuses a name a person may not call a bot: empty, longer
// than MaxName, not UTF-8, or holding a NUL, which Postgres text cannot.
func CheckName(name string) error {
	if strings.TrimSpace(name) == "" || utf8.RuneCountInString(name) > MaxName || !utf8.ValidString(name) ||
		strings.ContainsRune(name, 0) {
		return ErrNameInvalid
	}
	return nil
}

// DeclarePersonal records a personal bot of owner called name, under a
// GRN garam draws (ADR-0362 decision 1).
func DeclarePersonal(ctx context.Context, store Store, owner grn.GRN, name string) (PersonalBot, error) {
	if err := CheckName(name); err != nil {
		return PersonalBot{}, err
	}
	bot, err := NewPersonalBotGRN()
	if err != nil {
		return PersonalBot{}, err
	}
	return store.DeclarePersonal(ctx, owner, bot, name)
}
