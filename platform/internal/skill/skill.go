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
	// MaxTeams is the most teams one skill goes to.
	MaxTeams = 20
)

var (
	// ErrTitle refuses a title no skill takes.
	ErrTitle = errorx.New(errorx.KindInvalidArgument, "a skill's title is 1 to 100 characters")
	// ErrUnknown is a skill, or a version of one, that is not there.
	ErrUnknown = errorx.New(errorx.KindNotFound, "skill not found")
	// ErrTarget refuses a target that is not every bot and not 1 to
	// MaxTeams teams the caller may read.
	ErrTarget = errorx.New(errorx.KindInvalidArgument, "a skill goes to every bot, or to 1 to 20 teams of the organization")
	// ErrChanged refuses a write by a caller who saw another page or
	// another version in use than what is there.
	ErrChanged = refused(errorx.KindFailedPrecondition, "skill.changed", "the skill or its page has changed since it was read")
	// ErrTooMany refuses switching on a skill past MaxOn.
	ErrTooMany = refused(errorx.KindFailedPrecondition, "skill.too_many", "an organization has at most 50 skills switched on")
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
// members of Teams.
type Target struct {
	All   bool
	Teams []string
}

// TargetChange is the target a caller sends, with what the caller sees
// of the organization's teams.
type TargetChange struct {
	All   bool
	Teams []string
	// Readable holds the teams of the organization the caller may read.
	Readable map[string]bool
}

// Over answers the target that the change makes of one that names held,
// the teams of it that are still there: those the caller may not read
// stay.
func (c TargetChange) Over(held []string) (Target, error) {
	if c.All {
		return Target{All: true, Teams: []string{}}, nil
	}
	teams := []string{}
	for _, team := range c.Teams {
		if !c.Readable[team] {
			return Target{}, ErrTarget
		}
		teams = append(teams, team)
	}
	for _, team := range held {
		if !c.Readable[team] {
			teams = append(teams, team)
		}
	}
	slices.Sort(teams)
	teams = slices.Compact(teams)
	if len(teams) == 0 || len(teams) > MaxTeams {
		return Target{}, ErrTarget
	}
	return Target{Teams: teams}, nil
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
