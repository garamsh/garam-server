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
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/garamsh/garam-server/platform/internal/botlook"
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
	// MaxDisplayName bounds the name people read for a bot.
	MaxDisplayName = 100
	// MaxEngine and MaxModel bound what a PC says a bot runs on.
	MaxEngine = 64
	MaxModel  = 128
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
	// ErrDisplayNameInvalid refuses a name people may not read for a
	// bot: see [CheckDisplayName].
	ErrDisplayNameInvalid = errorx.New(errorx.KindInvalidArgument,
		"a bot's display name is 1 to 100 characters with no space at either end and no control or reordering character")
	// ErrAIInvalid refuses an engine or a model that names nothing: see
	// [AI.Check].
	ErrAIInvalid = errorx.New(errorx.KindInvalidArgument,
		"a bot's engine is 1 to 64 characters and its model, which needs an engine, up to 128, with no control character")
	// ErrPCInvalid refuses a PC's ID that is not of the form a PC draws.
	ErrPCInvalid = errorx.New(errorx.KindInvalidArgument, "a PC's ID is 16 to 64 letters, digits, - or _")
	// ErrOtherPC refuses to delete a record that names a PC without
	// naming that PC, and to declare a bot with no PC beside one of its
	// name that names one (ADR-0395 decision 18).
	ErrOtherPC = errorx.NewWithCode(errorx.KindFailedPrecondition, "bot.other_pc", "the bot is of another PC", nil)
)

// pcID is the form of the ID a PC draws for itself.
var pcID = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)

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
	// PC is the ID of the PC the bot is of, empty where its record
	// names none.
	PC string
	// PCName is what that PC signed in as when it last declared the
	// bot, empty where it said nothing. It is shown to the owner, and
	// nothing is decided by it.
	PCName string
	// DisplayName is what people read as the bot's name, empty where
	// its PC declared none, and Name is read then. Nothing is found or
	// decided by it.
	DisplayName string
	// Look is how the bot is drawn, none where its PC declared none.
	Look botlook.Look
	// AI is what the bot runs on as its PC said it, none where it said
	// none. It is shown to the owner, and nothing is decided by it.
	AI AI
}

// AI is the engine a bot runs on, by the identifier a declaration names
// its harness by, and the model, empty where none is set.
type AI struct {
	Engine string
	Model  string
}

// Check refuses a model with no engine, and either one over its bound,
// not UTF-8 or holding a control character. The zero AI says none and
// passes.
func (a AI) Check() error {
	bad := func(v string, most int) bool {
		return !utf8.ValidString(v) || utf8.RuneCountInString(v) > most || strings.ContainsFunc(v, unicode.IsControl)
	}
	if a.Engine == "" && a.Model != "" || bad(a.Engine, MaxEngine) || bad(a.Model, MaxModel) {
		return ErrAIInvalid
	}
	return nil
}

// Declaration is what a declaration of a personal bot says. PC and
// PCName are empty where the declaration names no PC.
type Declaration struct {
	Name   string
	PC     string
	PCName string
	// DisplayName is kept as it is given, empty removing the one kept.
	DisplayName string
	// Look is kept as DisplayName is, none removing the one kept.
	Look botlook.Look
	// AI is kept as DisplayName is, none removing the one kept.
	AI AI
}

// Switch is an organization's bot's switch: when it was switched off,
// nil while it is on.
type Switch struct {
	Bot           grn.GRN
	SwitchedOffAt *time.Time
}

// Store keeps personal bots and every bot's switch.
type Store interface {
	// DeclarePersonal records what d says as bot, owned by owner, and
	// reports that it did. With a PC, owner's bot of that name and PC
	// is answered instead, or else the oldest of that name that names
	// no PC takes this one; either keeps d.PCName, d.DisplayName, d.Look and d.AI. With no PC, a bot of
	// that name that names one is ErrOtherPC. Past MaxPersonalBots of
	// owner's a new one is ErrTooManyBots; an owner who is no person
	// garam holds is ErrBotNotFound.
	DeclarePersonal(ctx context.Context, owner, bot grn.GRN, d Declaration) (PersonalBot, bool, error)
	// ListPersonal answers owner's personal bots, oldest first.
	ListPersonal(ctx context.Context, owner grn.GRN) ([]PersonalBot, error)
	// GetPersonal answers the personal bot, or ErrBotNotFound.
	GetPersonal(ctx context.Context, bot grn.GRN) (PersonalBot, error)
	// DeletePersonal deletes owner's bot, or answers ErrBotNotFound
	// where owner holds none of that GRN, and ErrOtherPC where its
	// record names a PC that is not pc.
	DeletePersonal(ctx context.Context, owner, bot grn.GRN, pc string) error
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

// CheckDisplayName refuses a name people may not read for a bot: longer
// than MaxDisplayName, not UTF-8, starting or ending with white space,
// or holding a control character or one that reorders the text around
// it. Empty names none and passes.
func CheckDisplayName(name string) error {
	if name == "" {
		return nil
	}
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) > MaxDisplayName || strings.TrimSpace(name) != name ||
		strings.ContainsFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) }) {
		return ErrDisplayNameInvalid
	}
	return nil
}

// CheckPC refuses a PC's ID that is not of the form a PC draws. Empty
// names no PC and passes.
func CheckPC(pc string) error {
	if pc != "" && !pcID.MatchString(pc) {
		return ErrPCInvalid
	}
	return nil
}

// DeclarePersonal declares a personal bot of owner, a new one under a
// GRN garam draws (ADR-0362 decision 1), and reports whether it is new.
// A name of the PC is kept only beside its ID.
func DeclarePersonal(ctx context.Context, store Store, owner grn.GRN, d Declaration) (PersonalBot, bool, error) {
	if err := CheckName(d.Name); err != nil {
		return PersonalBot{}, false, err
	}
	if err := CheckDisplayName(d.DisplayName); err != nil {
		return PersonalBot{}, false, err
	}
	if err := d.Look.Check(); err != nil {
		return PersonalBot{}, false, err
	}
	if err := d.AI.Check(); err != nil {
		return PersonalBot{}, false, err
	}
	if err := CheckPC(d.PC); err != nil {
		return PersonalBot{}, false, err
	}
	if d.PC == "" {
		d.PCName = ""
	}
	bot, err := NewPersonalBotGRN()
	if err != nil {
		return PersonalBot{}, false, err
	}
	return store.DeclarePersonal(ctx, owner, bot, d)
}
