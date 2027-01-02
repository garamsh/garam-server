// Package contact answers whom a member or a bot of an organization can
// write to: those near it, those who do a kind of work, and those at
// the addresses it holds (ADR-0394, ADR-0409). What it answers are the
// rows there are, each asked of the policy service for the caller; what
// was left out leaves no sign.
package contact

import (
	"cmp"
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam-server/platform/internal/naming"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Bounds of what is asked and answered.
const (
	// MaxListed is the most entries of each part of a list, and of a
	// search.
	MaxListed = 30
	// MaxWordings and MaxWording bound what is searched for.
	MaxWordings = 5
	MaxWording  = 200
	// SearchesAMinute is how many times one caller searches in a minute.
	SearchesAMinute = 60
	// MaxLookup is the most addresses one lookup reads.
	MaxLookup = 50
	// MaxAbout is the most characters of an introduction answered.
	MaxAbout = 200

	// recentFor is how long an exchange brings its other side forward.
	recentFor = 30 * 24 * time.Hour
	// askedAtOnce and askedInAll bound the candidates asked about: so
	// many in a round, and so many before a search stops looking.
	askedAtOnce = 200
	askedInAll  = 1000
	// alikeAsked and alikeInAll bound the look-alikes asked about: so
	// many of one entry in a round, and so many in a request.
	alikeAsked = 20
	alikeInAll = 1000
	// indexFor is how long what is prepared for matching is kept.
	indexFor = 30 * time.Second
)

// Sentinel errors.
var (
	ErrNothingAsked = errorx.NewWithCode(errorx.KindInvalidArgument, "contact.nothing_asked", "give what to look for, a team to look in, or both", nil)
	ErrTeamNotFound = errorx.New(errorx.KindNotFound, "team not found")
	ErrWording      = errorx.New(errorx.KindInvalidArgument, "a search is one to five wordings, each of 1 to 200 characters")
	ErrLimit        = errorx.New(errorx.KindInvalidArgument, "a search answers 1 to 30 entries")
	ErrKind         = errorx.New(errorx.KindInvalidArgument, "an entry is a person, a bot or a team")
	ErrAddresses    = errorx.New(errorx.KindInvalidArgument, "a lookup reads 1 to 50 addresses")
)

// Kind is what an entry is.
type Kind string

// The kinds.
const (
	Person Kind = "person"
	Bot    Kind = "bot"
	Team   Kind = "team"
)

// ParseKind answers s as a kind, or ErrKind.
func ParseKind(s string) (Kind, error) {
	switch k := Kind(s); k {
	case Person, Bot, Team:
		return k, nil
	}
	return "", ErrKind
}

// Entry is a person, a bot or a team as its rows have it. A Store makes
// one with NewPerson, NewSeat or NewDeclaredBot, so that no name
// is answered as it is stored.
type Entry struct {
	// ID is its address.
	ID   string
	Kind Kind
	// GRN is its own, which policies and presence name: of a seat its
	// bot's, and empty for one with none.
	GRN  string
	Name string
	// About is what it does: what somebody wrote of it, or a declared
	// bot's role where nobody did.
	About string
	// ByMember says its name is a member's word and not the
	// organization's, and AboutByMember that About is.
	ByMember      bool
	AboutByMember bool
	// Owner answers for it: the member whose bot it is, or the keeper of
	// a vacant seat. It is empty for any other, and where none was named.
	Owner     string
	OwnerName string
	// Stopped says nothing is sent to it: it is switched off, or it or
	// its owner is suspended.
	Stopped bool
	// Look is how a bot is drawn, none where nobody chose.
	Look botlook.Look
}

// InSeat reports whether e is a seat, with a member's bot in it or none.
func (e Entry) InSeat() bool { return e.Kind == Bot && e.ID != e.GRN }

// Vacant reports whether e is a seat with no bot in it.
func (e Entry) Vacant() bool { return e.GRN == "" }

// NewPerson is a member's entry.
func NewPerson(who, nickname, intro string, suspended bool) Entry {
	return Entry{ID: who, Kind: Person, GRN: who, Name: naming.OfPerson(nickname), About: intro, ByMember: true, AboutByMember: true, Stopped: suspended}
}

// Seat is a seat for a member's bot as its rows have it.
type Seat struct {
	Address string
	// Bot is the GRN of the bot in it, empty for none.
	Bot  string
	Name string
	Job  string
	// ByMember says that a member wrote the name and the job.
	ByMember bool
	// AnsweredFor is the owner of the bot in it, or its keeper.
	AnsweredFor     string
	AnsweredForName string
	Intro           string
	Stopped         bool
}

// NewSeat is the entry of a seat, with a member's bot in it or none,
// which its job introduces until somebody writes an introduction.
func NewSeat(s Seat) Entry {
	return Entry{
		ID: s.Address, Kind: Bot, GRN: s.Bot, Name: naming.Shown(s.Name), About: cmp.Or(s.Intro, aboutOf(s.Job)),
		ByMember: s.ByMember, AboutByMember: s.ByMember && s.Intro == "",
		Owner: s.AnsweredFor, OwnerName: naming.OfPerson(s.AnsweredForName), Stopped: s.Stopped,
	}
}

// NewDeclaredBot is the entry of a bot the organization declares, which
// its role introduces until somebody writes an introduction.
func NewDeclaredBot(bot, name, role, intro string, stopped bool) Entry {
	return Entry{ID: bot, Kind: Bot, GRN: bot, Name: naming.Shown(name), About: cmp.Or(intro, aboutOf(role)), Stopped: stopped}
}

// aboutOf is a role as the one line an introduction is.
func aboutOf(role string) string {
	line := naming.Shown(strings.Join(strings.Fields(role), " "))
	if utf8.RuneCountInString(line) > MaxAbout {
		line = strings.TrimSpace(string([]rune(line)[:MaxAbout]))
	}
	return line
}

// seatType is the type of a seat's address, `grn:<org>/iam/seat/<id>`.
const seatType = "seat"

// SeatGRN is the address of the seat of org that identifier names.
func SeatGRN(org grn.GRN, identifier string) grn.GRN {
	return grn.New(org.Identifier, seatType, identifier)
}

// IsSeat reports whether g is a seat's address. It is written to and is
// nobody: no team has it as a member, and no policy names it.
func IsSeat(g grn.GRN) bool { return g.ServiceType == seatType }

// ErrSeat refuses a seat's address where somebody is to be named.
var ErrSeat = errorx.New(errorx.KindInvalidArgument, "a seat is an address to write to; name the bot in it")

// Selection says which members and bots to read. The zero one is none.
type Selection struct {
	// Every reads all of the organization's.
	Every bool
	// PeopleOnly, with Every, leaves the bots and seats unread.
	PeopleOnly bool
	// Addresses are those to read, a member's bot by its seat's or by its
	// own GRN.
	Addresses []string
	// Owner has the bots of that member read too.
	Owner string
}

// Group is a team as the tree of teams has it.
type Group struct {
	ID     string
	Name   string
	Parent string
	// About is its introduction, empty where nobody wrote one.
	About string
}

// Membership is somebody's standing in a team, by address. A member's
// bot stands where its seat does (ADR-0394 decision 8).
type Membership struct {
	Team    string
	Address string
}

// Store reads the rows of one organization.
type Store interface {
	// Entries answers the members, the live bots and the vacant seats sel
	// names.
	Entries(ctx context.Context, org grn.GRN, sel Selection) ([]Entry, error)
	// Groups answers every team.
	Groups(ctx context.Context, org grn.GRN) ([]Group, error)
	// EveryMembership answers who is in which team.
	EveryMembership(ctx context.Context, org grn.GRN) ([]Membership, error)
	// Memberships answers those of the teams and those of the members
	// named, each by address or by their own GRN.
	Memberships(ctx context.Context, org grn.GRN, teams, members []string) ([]Membership, error)
	// Exchanged answers whom who exchanged mail or a task with since
	// then, by address, and when last. It may hold some of another
	// organization.
	Exchanged(ctx context.Context, org grn.GRN, who string, since time.Time) (map[string]time.Time, error)
	// Introduce keeps the introduction of e, a person or a bot, or takes
	// it away where about is empty. One who is there no longer is
	// ErrEntryNotFound.
	Introduce(ctx context.Context, org grn.GRN, e Entry, about, by string) error
}

// Question is whether the caller may take an action on something.
type Question struct {
	Action string
	On     string
}

// Caller is who asks.
type Caller struct {
	// GRN is the caller's own, and Bot says it is a bot's.
	GRN string
	Bot bool
	// Owner is who a bot answers to: a member, or the organization.
	Owner string
	// Ask answers each question for the caller, a bot's with its owner.
	// An error is that nothing was decided.
	Ask func(ctx context.Context, questions []Question) ([]bool, error)
}

// Accepts is what an entry can be sent.
type Accepts string

// What can be sent.
const (
	Mail Accepts = "mail"
	Chat Accepts = "chat"
)

// Placed is a team an entry is in, or stands as, with the names of the
// teams above it that the caller may read, the top one first.
type Placed struct {
	ID   string
	Name string
	Path []string
}

// Contact is an entry as one caller is answered it.
type Contact struct {
	Entry
	Teams []Placed
	Path  []string
	// AnswersFor says the caller may be told who the owner is.
	AnswersFor bool
	Accepts    []Accepts
	// Match is empty but in a search by words.
	Match string
	Alike bool
}

// List is what is near the caller.
type List struct {
	Own, Teams         []Contact
	MoreOwn, MoreTeams bool
	// Presence says the caller may be told who is there.
	Presence bool
}

// Search is what somebody looks for.
type Search struct {
	Wordings []string
	// Kind is empty for every kind.
	Kind Kind
	// Team is the GRN of the team to look in, empty for everywhere.
	Team  string
	Limit int
}

// Found is what a search answers.
type Found struct {
	Contacts []Contact
	More     bool
	Presence bool
}

// Looked is what a lookup answers: the contacts by the addresses that
// were asked for.
type Looked struct {
	At       map[string]Contact
	Presence bool
}

// prepare trims s and says whether it can be searched for.
func (s Search) prepare() (Search, error) {
	if len(s.Wordings) == 0 && s.Team == "" {
		return s, ErrNothingAsked
	}
	if len(s.Wordings) > MaxWordings {
		return s, ErrWording
	}
	wordings := make([]string, len(s.Wordings))
	for i, w := range s.Wordings {
		wordings[i] = strings.TrimSpace(w)
		if wordings[i] == "" || utf8.RuneCountInString(wordings[i]) > MaxWording {
			return s, ErrWording
		}
	}
	s.Wordings = wordings
	switch {
	case s.Limit == 0 && len(wordings) > 0:
		s.Limit = 5
	case s.Limit == 0:
		s.Limit = MaxListed
	case s.Limit < 0 || s.Limit > MaxListed:
		return s, ErrLimit
	}
	return s, nil
}
