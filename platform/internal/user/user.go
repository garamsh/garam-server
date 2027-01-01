// Package user owns the User aggregate.
//
// A User is identified by its GRN. Org membership is recorded in the
// org domain (Membership); the User aggregate does not duplicate it.
// A User holds no role of its own: what it may do is read from its
// membership, its groups and its projects (ADR-0162). Policies are
// stored but not yet evaluated: attaching a policy to a single subject
// is future work (ADR-0007).
package user

import (
	"crypto/rand"
	"encoding/hex"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/garamsh/garam-server/platform/internal/naming"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ServiceType is the canonical GRN service-type for users.
const ServiceType = "user"

// ErrMenusTooLarge refuses a patch that would have the menus of all of a
// person's organizations hold more than the account keeps.
var ErrMenusTooLarge = errorx.New(errorx.KindInvalidArgument, "the menus of your organizations hold more than is kept: shorten one")

// ErrUserNotFound is returned when a user lookup misses.
var ErrUserNotFound = errorx.New(errorx.KindNotFound, "user not found")

// User is a human account. Every field is one the store writes and
// reads back, and the aggregate holds no invariant over any of them,
// so they are exported and whatever restores a row does it from
// outside this package (ADR-0069).
type User struct {
	GRN      grn.GRN
	Nickname string
	Policies []string
	// Preferences are the person's own settings, which follow them to
	// any computer.
	Preferences Preferences
	CreatedAt   time.Time
	UpdatedAt   time.Time
	// Deletion is where the deletion of the account stands.
	Deletion Deletion
	// OnBehalfOf is the person or organization a bot acts for where the
	// bot is a *User only because it presented a delegated token, and
	// zero for everyone else. Only the API's authentication of that
	// token sets it; no store reads or writes it (ADR-0374 decision 4).
	OnBehalfOf grn.GRN
	// Owner is the person whose personal bot this is, where the bot
	// presents its own credential on a Cowork route and so is asked
	// about together with them, as one with a delegated token is
	// (ADR-0374 decision 4); empty for everyone else. It is no
	// delegation: it narrows the policy question and nothing else.
	Owner grn.GRN
	// Scope is the action names that delegated token was asked for,
	// empty for everyone else; a route that takes the token holds it to
	// the one action the route needs (ADR-0374 decision 2).
	Scope []string
	// DelegationDevice and DelegationSession are the device that asked
	// for that delegated token and the session behind it, and
	// DelegationIssuedAt when it was issued, which a request held open
	// reads the three switches by again; empty for everyone else.
	DelegationDevice   string
	DelegationSession  string
	DelegationIssuedAt time.Time
	// BotRun is the ID of the run that delegated token is for (ADR-0475
	// decision 3), empty where it names none and for everyone else.
	BotRun string
	// BotRunByPerson says that a person's own words began that run, and
	// BotRunOutside that words from outside the organization are in it,
	// both as read on this request. False and false where there is none.
	BotRunByPerson bool
	BotRunOutside  bool
	// Errand is the errand the request is made under, and nil for
	// everyone else. GRN is then the errand's owner, whose rights are
	// the most the request may do, and the request is no person's: a
	// route that takes a person alone asks [User.InPerson]. Only the
	// API's authentication of the errand's token sets it.
	Errand *Errand
}

// Errand is the errand a personal bot's token is for (ADR-0395 decision
// 12): the one task its bot may do for its owner.
type Errand struct {
	ID   string
	Org  grn.GRN
	Page string
	// Task is the ID of the task of a task's errand, whose Page is
	// empty.
	Task string
	// Conversation is the number of the conversation a run of a task's
	// errand is in.
	Conversation int
	Bot          grn.GRN
	// Run is the number of the run, and Session and Key the session and
	// the key it is held by.
	Run          int
	Session, Key string
	// Clean is whether the run holds no outside words (ADR-0481), which
	// only a run of a task's errand may.
	Clean bool
}

// InPerson reports whether u is a person making the request themself,
// and no bot, one on an errand of theirs included.
func (u *User) InPerson() bool {
	return u.GRN.ServiceType == ServiceType && u.OnBehalfOf.IsZero() && u.Errand == nil
}

// Preferences are what a person chose for themselves, kept with the
// account.
type Preferences struct {
	Notifications Notifications `json:"notifications"`
	// Language is the language of the apps' words: one of Languages.
	Language string `json:"language"`
	// Cowork is the person's own Cowork menu, by organization GRN
	// (ADR-0429).
	Cowork map[string]CoworkMenu `json:"cowork,omitempty"`
}

// CoworkMenu is one organization's Cowork menu as one person keeps it:
// page IDs and no name. A nil list was never chosen, which for
// Favorites is not the same as an empty one: a client shows the
// organization's pins until the person has favorites of their own.
type CoworkMenu struct {
	Order     *[]string `json:"order,omitempty"`
	Collapsed *[]string `json:"collapsed,omitempty"`
	Hidden    *[]string `json:"hidden,omitempty"`
	Favorites *[]string `json:"favorites,omitempty"`
}

// The most IDs a list of a CoworkMenu holds, and the most characters one
// has.
const (
	MenuMaxIDs       = 500
	MenuMaxFavorites = 100
	MenuMaxIDLength  = 64
)

// Check refuses a list longer than it may be and an ID that is empty or
// too long. An ID is not checked against what the person may read
// (ADR-0429 decision 2).
func (m CoworkMenu) Check() error {
	for _, list := range []struct {
		ids  *[]string
		most int
	}{{m.Order, MenuMaxIDs}, {m.Collapsed, MenuMaxIDs}, {m.Hidden, MenuMaxIDs}, {m.Favorites, MenuMaxFavorites}} {
		if list.ids == nil {
			continue
		}
		if len(*list.ids) > list.most {
			return errorx.New(errorx.KindInvalidArgument, "a list of the menu holds at most "+strconv.Itoa(list.most)+" IDs")
		}
		for _, id := range *list.ids {
			if id == "" || len(id) > MenuMaxIDLength || !utf8.ValidString(id) || strings.ContainsRune(id, 0) {
				return errorx.New(errorx.KindInvalidArgument, "an ID of the menu is 1 to "+strconv.Itoa(MenuMaxIDLength)+" characters")
			}
		}
	}
	return nil
}

// over is m with each list p names in the place of m's.
func (m CoworkMenu) over(p CoworkMenu) CoworkMenu {
	if p.Order != nil {
		m.Order = p.Order
	}
	if p.Collapsed != nil {
		m.Collapsed = p.Collapsed
	}
	if p.Hidden != nil {
		m.Hidden = p.Hidden
	}
	if p.Favorites != nil {
		m.Favorites = p.Favorites
	}
	return m
}

// Languages are the values a person's Language takes. "system" follows
// the computer's own.
var Languages = []string{"system", "en", "ko"}

// ParseLanguage reads a language a person chose.
func ParseLanguage(s string) (string, error) {
	if !slices.Contains(Languages, s) {
		return "", errorx.New(errorx.KindInvalidArgument, "a language is one of "+strings.Join(Languages, ", "))
	}
	return s, nil
}

// Notifications says which desktop notifications the person wants
// raised.
type Notifications struct {
	// Chats is a bot writing to them or replying.
	Chats bool `json:"chats"`
	// HandOffs is an item handed to them.
	HandOffs bool `json:"handOffs"`
	// Faults is a bot that stopped responding or failed to start.
	Faults bool `json:"faults"`
	// Email is what notifies them sent to their email as well. It is
	// off for a person who chose nothing: garam writes to an address
	// only on the person's say-so (ADR-0280).
	Email bool `json:"email"`
}

// DefaultPreferences are the preferences of a person who chose nothing:
// every notification is raised on the desktop and none is mailed.
func DefaultPreferences() Preferences {
	return Preferences{Notifications: Notifications{Chats: true, HandOffs: true, Faults: true}, Language: "system"}
}

// New constructs a User, stamping CreatedAt and UpdatedAt from one
// instant.
func New(g grn.GRN, nickname string) *User {
	now := time.Now().UTC()
	return &User{GRN: g, Nickname: nickname, Preferences: DefaultPreferences(), CreatedAt: now, UpdatedAt: now}
}

// NewGRN draws a user's GRN, `grn:root/iam/user/usr-<32 hex>`: an
// identifier that says nothing of the person or of how they sign in, and
// that no other user is given (garam ADR-0421 decision 1).
func NewGRN() (grn.GRN, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return grn.GRN{}, errorx.Wrap(err, "user: draw an identifier", errorx.KindInternal)
	}
	return grn.New(grn.RootOwner, ServiceType, "usr-"+hex.EncodeToString(b)), nil
}

// NicknameMaxLength is the most characters a nickname holds.
const NicknameMaxLength = 100

// ParseNickname reads a nickname a person typed: trimmed, at least one
// character, at most NicknameMaxLength characters, text PostgreSQL
// stores, which is valid UTF-8 without NUL, and nothing nobody sees.
func ParseNickname(s string) (string, error) {
	n := strings.TrimSpace(s)
	switch {
	case !utf8.ValidString(n) || strings.ContainsRune(n, 0):
		return "", errorx.New(errorx.KindInvalidArgument, "a nickname must be UTF-8 text without NUL characters")
	case n == "":
		return "", errorx.New(errorx.KindInvalidArgument, "a nickname must not be empty")
	case utf8.RuneCountInString(n) > NicknameMaxLength:
		return "", errorx.New(errorx.KindInvalidArgument, "a nickname is at most 100 characters")
	}
	if err := naming.Check(n); err != nil {
		return "", err
	}
	return n, nil
}

// PreferencesPatch names the preferences to change; a nil field is left
// as it was.
type PreferencesPatch struct {
	Notifications *NotificationsPatch `json:"notifications,omitempty"`
	// Language is one of Languages.
	Language *string `json:"language,omitempty"`
	// Cowork replaces each list it names, for each organization it
	// names; the rest stays.
	Cowork map[string]CoworkMenu `json:"cowork,omitempty"`
}

// NotificationsPatch names the notification kinds to turn on or off.
type NotificationsPatch struct {
	Chats    *bool `json:"chats,omitempty"`
	HandOffs *bool `json:"handOffs,omitempty"`
	Faults   *bool `json:"faults,omitempty"`
	Email    *bool `json:"email,omitempty"`
}

// Apply is p over base: what a store holds once it has applied p.
func (p PreferencesPatch) Apply(base Preferences) Preferences {
	if n := p.Notifications; n != nil {
		if n.Chats != nil {
			base.Notifications.Chats = *n.Chats
		}
		if n.HandOffs != nil {
			base.Notifications.HandOffs = *n.HandOffs
		}
		if n.Faults != nil {
			base.Notifications.Faults = *n.Faults
		}
		if n.Email != nil {
			base.Notifications.Email = *n.Email
		}
	}
	if p.Language != nil {
		base.Language = *p.Language
	}
	if len(p.Cowork) > 0 {
		cowork := maps.Clone(base.Cowork)
		if cowork == nil {
			cowork = make(map[string]CoworkMenu, len(p.Cowork))
		}
		for org, menu := range p.Cowork {
			cowork[org] = cowork[org].over(menu)
		}
		base.Cowork = cowork
	}
	return base
}
