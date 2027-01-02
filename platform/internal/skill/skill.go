// Package skill is an organization's skills: the Cowork pages that say
// how it wants certain work done (ADR-0429).
package skill

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/garamsh/garam/lib/errorx"
)

// The bounds of a skill and of an organization's (ADR-0429 decisions 4
// and 13).
const (
	// MaxTitleRunes is the most characters a skill's title holds.
	MaxTitleRunes = 100
	// MaxOn is the most skills of an organization that are on at once.
	MaxOn = 50
	// MaxPlaces is the most teams and bots together one skill names
	// (garam ADR-0523 decision 1).
	MaxPlaces = 50
)

var (
	// ErrTitle refuses a title no skill takes.
	ErrTitle = errorx.New(errorx.KindInvalidArgument, "a skill's title is 1 to 100 characters")
	// ErrUnknown is a skill, or a version of one, that is not there.
	ErrUnknown = errorx.New(errorx.KindNotFound, "skill not found")
	// ErrTarget refuses a target that is not every bot and not at most
	// MaxPlaces teams and bots of the organization the caller may read.
	ErrTarget = errorx.New(errorx.KindInvalidArgument,
		"a skill goes to every bot, or to at most 50 teams and bots of the organization together")
	// ErrChanged refuses a write by a caller who saw another page or
	// another version in use than what is there.
	ErrChanged = refused(errorx.KindFailedPrecondition, "skill.changed", "the skill or its page has changed since it was read")
	// ErrTooMany refuses switching on a skill past MaxOn.
	ErrTooMany = refused(errorx.KindFailedPrecondition, "skill.too_many", "an organization has at most 50 skills switched on")
	// ErrEngineTakesNone refuses naming for a skill a bot whose engine
	// takes none (garam ADR-0526).
	ErrEngineTakesNone = refused(errorx.KindFailedPrecondition, "skill.engine_takes_none", "this bot's engine takes no skills")
	// ErrExists refuses adding a public skill the organization has.
	ErrExists = refused(errorx.KindAlreadyExists, "skill.exists", "the organization has this public skill already")
	// ErrPageExists refuses deleting a skill whose page is there.
	ErrPageExists = refused(errorx.KindFailedPrecondition, "skill.page_exists", "the skill's page is not deleted for good")
)

// Skill is one skill, which is named by the page it is written as.
type Skill struct {
	ID, Name string
}

// Target is who gets a skill: every bot of the organization, or the
// members of Teams and the bots of Bots. One that names none gives it
// to no bot of the organization's.
type Target struct {
	All   bool
	Teams []string
	Bots  []string
}

// TargetChange is the target a caller sends, with what the caller may
// read of the places in it and in the target it changes.
type TargetChange struct {
	All         bool
	Teams, Bots []string
	// Readable holds the teams of the organization and the bots the
	// caller may read.
	Readable map[string]bool
}

// Over answers the target that the change makes of held, which names
// what of it is still there: those the caller may not read stay.
// Whether a bot named is one the organization may name is the store's
// to say.
func (c TargetChange) Over(held Target) (Target, error) {
	if c.All {
		return Target{All: true, Teams: []string{}, Bots: []string{}}, nil
	}
	teams, err := c.places(c.Teams, held.Teams)
	if err != nil {
		return Target{}, err
	}
	bots, err := c.places(c.Bots, held.Bots)
	if err != nil {
		return Target{}, err
	}
	if len(teams)+len(bots) > MaxPlaces {
		return Target{}, ErrTarget
	}
	return Target{Teams: teams, Bots: bots}, nil
}

// places answers the places of one kind that the change leaves: those
// sent, and those held that the caller may not read.
func (c TargetChange) places(sent, held []string) ([]string, error) {
	out := []string{}
	for _, place := range sent {
		if !c.Readable[place] {
			return nil, ErrTarget
		}
		out = append(out, place)
	}
	for _, place := range held {
		if !c.Readable[place] {
			out = append(out, place)
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// Ref is a skill as a list orders and filters it.
type Ref struct {
	ID string
	// Made is when the page was made, or when the skill was first
	// applied where the page is deleted for good.
	Made time.Time
	// Listed is that the page is under the skills' page, and Applied
	// that a version was applied.
	Listed, Applied bool
}

// Place is where a skill's page is.
type Place int

const (
	// PageHere is a page in the tree.
	PageHere Place = iota
	// PageTrashed is a page in the trash.
	PageTrashed
	// PageGone is a page deleted for good.
	PageGone
)

// Page is a skill's page as it is now.
type Page struct {
	Text      Text
	Version   int
	Editor    string
	ChangedAt time.Time
}

// Version is one applied version.
type Version struct {
	Number int
	// PageVersion is the page's version that was copied.
	PageVersion         int
	Name, Summary, Body string
	By                  string
	At                  time.Time
	// Unopened is a version whose sealed texts do not open; they are
	// empty then.
	Unopened bool
	// Source is the public skill the skill was made from, nil where it
	// was made from none.
	Source *Source
}

// Source is what the public list said of the skill a skill was made
// from. None of it is the skill's text.
type Source struct {
	Skill   string
	Version int
	// SHA256 is that of the list's text, whatever was applied since.
	SHA256, Author, Repository, Commit, License, LicenseText string
}

// Addition makes a skill of a public one.
type Addition struct {
	By string
	// Name, Summary and Body are the list's, in one language; Body is
	// what the page says and what the first version holds.
	Name, Summary, Body string
	Source              Source
	Target              TargetChange
}

// Entry is what is held of one skill.
type Entry struct {
	ID    string
	Place Place
	// Page is nil where no member reads it: deleted for good, or kept
	// in the bots' memory.
	Page *Page
	// Current is the version in use, nil where the skill was never
	// applied; On and Target say nothing then.
	Current *Version
	On      bool
	Target  Target
}

// Changed says whether the page's title or body differs from the
// version in use. It is taken to where that version does not open, so
// that the page is offered to be applied anew.
func (e Entry) Changed() bool {
	if e.Current != nil && e.Current.Unopened {
		return e.Page != nil
	}
	return e.Page != nil && e.Current != nil && e.Page.Version != e.Current.PageVersion &&
		(e.Page.Text.Name != e.Current.Name || e.Page.Text.Body != e.Current.Body)
}

// Application applies the page of the skill ID as it is.
type Application struct {
	ID, By string
	// PageVersion is the page's version the caller was shown, and Seen
	// the version in use it was compared with, 0 where there was none.
	PageVersion, Seen int
	// Target is nil where the target stays.
	Target *TargetChange
}

// Change changes an applied skill. What is nil stays.
type Change struct {
	ID, By string
	// Seen is the version in use the caller saw, nil where the change
	// only switches the skill off.
	Seen    *int
	On      *bool
	Version *int
	Target  *TargetChange
}

// Title answers the title a new skill takes of title.
func Title(title string) (string, error) {
	title = strings.TrimSpace(title)
	if title == "" || utf8.RuneCountInString(title) > MaxTitleRunes {
		return "", ErrTitle
	}
	return title, nil
}

// TextError is a text that is not applied.
type TextError struct {
	coded
	// Line is the line of the text that holds the character refused,
	// counted from 1, and 0 where no character is.
	Line int
}

// Unwrap answers the coded refusal.
func (e *TextError) Unwrap() error { return e.coded }

// coded keeps the refusal's own kind and reason reachable through a
// typed error.
type coded = errorx.Error

func refusedText(message string, line int) error {
	return &TextError{Line: line, coded: refused(errorx.KindInvalidArgument, "skill.text", message)}
}

func refused(kind errorx.Kind, code, message string) errorx.Error {
	return errorx.NewWithReason(kind, errorx.Reason{Code: code}, message)
}
