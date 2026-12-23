package contact

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/garamsh/garam-server/platform/internal/naming"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Errors of writing an introduction.
var (
	ErrIntroLength = errorx.New(errorx.KindInvalidArgument, "an introduction is one line of 1 to 200 characters, or null")
	ErrIntroUnseen = errorx.NewWithCode(errorx.KindInvalidArgument, "contact.intro_unseen",
		"an introduction is one line, with no line break, no character nobody sees and none that turns the text around", nil)
	ErrIntroTeam = errorx.NewWithCode(errorx.KindInvalidArgument, "contact.intro_team",
		"a team's introduction is written where the team is changed", nil)
	ErrIntroRefused  = errorx.New(errorx.KindPermissionDenied, "you may not write this introduction")
	ErrEntryNotFound = errorx.New(errorx.KindNotFound, "contact not found")
)

// CheckIntro answers about as it is kept, or why it is not: it is
// material a bot reads, so it holds nothing that is not seen (ADR-0394
// decision 7).
func CheckIntro(about string) (string, error) {
	if naming.Check(about) != nil {
		return "", ErrIntroUnseen
	}
	line := strings.TrimSpace(about)
	if n := utf8.RuneCountInString(line); n == 0 || n > MaxAbout {
		return "", ErrIntroLength
	}
	return line, nil
}

// Introduce keeps what c writes of whoever is at address, or takes it
// away where about is empty, and answers the address it is kept under.
// A person writes their own alone, and authorize is asked of a bot's.
// One c may not see is not there.
func (s *Service) Introduce(
	ctx context.Context, orgGRN grn.GRN, c Caller, address, about string, authorize func(action string, on grn.GRN) error,
) (string, error) {
	at, err := grn.Parse(address)
	if err != nil {
		return "", ErrEntryNotFound
	}
	if at.ServiceType == org.ServiceTypeGroup {
		return "", ErrIntroTeam
	}
	if at.String() == c.GRN {
		return c.GRN, s.store.Introduce(ctx, orgGRN, Entry{ID: c.GRN, GRN: c.GRN, Kind: Person}, about, c.GRN)
	}
	looked, err := s.Lookup(ctx, orgGRN, c, []string{address})
	if err != nil {
		return "", err
	}
	e, ok := looked.At[address]
	switch {
	case !ok:
		return "", ErrEntryNotFound
	case e.Kind == Person:
		return "", ErrIntroRefused
	}
	if e.Owner != "" {
		err = authorize(org.ActionBotRegister, orgGRN)
	} else if at, err = grn.Parse(e.GRN); err == nil {
		err = authorize(org.ActionBotConfigure, at)
	}
	if errorx.IsKind(err, errorx.KindNotFound) {
		// It was seen just above.
		err = ErrIntroRefused
	}
	if err != nil {
		return "", err
	}
	return e.ID, s.store.Introduce(ctx, orgGRN, e.Entry, about, c.GRN)
}
