package api

import (
	"cmp"
	"context"
	"net/http"
	"slices"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/audit"
	"github.com/garamsh/garam-server/platform/internal/contact"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/teammail"
	"github.com/garamsh/garam-server/platform/internal/user"
)

// teamMailOfBot answers what teams answered the bot c is and, with
// received, the pieces it receives for a team, as its own mail is
// listed: more than p's size where there is more. at is where looking
// for those pieces stopped, nil where it saw them all.
func (s *Server) teamMailOfBot(ctx context.Context, c *caller, p listfilter.Page, received bool) (mail []apigen.BotMail, at *listfilter.Cursor, err error) {
	answers, err := s.teamMail.AnswersWaiting(ctx, c.org, c.user.GRN, p.Filter())
	if err != nil {
		return nil, nil, err
	}
	seen, err := s.answersSeen(ctx, c.user, answers)
	if err != nil {
		return nil, nil, err
	}
	for _, a := range answers {
		mail = append(mail, teamAnswerToBot(c.user, a, seen))
	}
	if !received {
		return mail, nil, nil
	}
	waits, err := s.teamMail.Received(ctx, c.org, contact.AddressOf(c.user.GRN.String()), p.Size+1, p.After, s.maySend)
	if err != nil {
		return nil, nil, err
	}
	if seen, err = s.seenOf(ctx, c, waits.Pieces); err != nil {
		return nil, nil, err
	}
	for _, piece := range waits.Pieces {
		mail = append(mail, s.teamPieceToBot(c, piece, seen))
	}
	if waits.More {
		at = &waits.At
	}
	return mail, at, nil
}

// pageOfBotMail is the first size of mail, the oldest first, and the
// token of the next page. stopped is where one of the lists mail is
// made of stopped short of its end, so what comes after it waits for
// the page that has seen both.
func pageOfBotMail(mail []apigen.BotMail, size int, stopped *listfilter.Cursor) ([]apigen.BotMail, *string) {
	slices.SortFunc(mail, func(a, b apigen.BotMail) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.Id, b.Id))
	})
	if stopped != nil {
		at, err := stopped.Time()
		mail = slices.DeleteFunc(mail, func(m apigen.BotMail) bool {
			return err != nil || cmp.Or(m.CreatedAt.Compare(at), cmp.Compare(m.Id, stopped.ID)) > 0
		})
	}
	var next string
	switch {
	case len(mail) > size:
		mail = mail[:size]
		next = listfilter.At(mail[size-1].CreatedAt, mail[size-1].Id).Token()
	case stopped != nil:
		next = stopped.Token()
	}
	return mail, given(next)
}

// answerAsTeam stores the bot's answer to a piece it receives.
func (s *Server) answerAsTeam(r *http.Request, c *caller, id, body string) (apigen.BotMail, error) {
	ctx := audit.OnBehalfOf(r.Context(), c.user.OnBehalfOf)
	a, err := s.teamMail.Respond(ctx, c.org, id, partyIn(c.user), body, s.maySend,
		s.mayAnswer(r, c.org, c.user, message.ActionSend))
	if err != nil {
		return apigen.BotMail{}, err
	}
	seen, err := s.seenBy(ctx, c, []contact.Question{readingTeam(a.Team)})
	if err != nil {
		return apigen.BotMail{}, err
	}
	out := teamAnswerToBot(c.user, a, seen)
	out.Person, out.Direction, out.Team.Side = a.For, apigen.BotMailDirection(registration.DirectionOut), apigen.BotMailToTeam
	return out, nil
}

// teamAnswerToBot renders what a team answered the bot u is. Whom it
// names is the team where the bot may not see who wrote it.
func teamAnswerToBot(u *user.User, a teammail.Answer, seen map[contact.Question]bool) apigen.BotMail {
	out := apigen.BotMail{
		Id: a.ID, Bot: u.GRN.String(), Person: a.Team, Direction: apigen.BotMailDirection(registration.DirectionIn),
		Team: botMailTeam(a.Team, a.TeamName, apigen.BotMailFromTeam, a.ByGaram || seen[readingTeam(a.Team)]),
		Body: a.Body, InReplyTo: given(a.InReplyTo), CreatedAt: a.CreatedAt, Standing: apigen.BotMailStanding(message.StandingInOrg),
	}
	if a.ByGaram {
		out.Team.ByGaram = &a.ByGaram
	}
	if answererSeen(u, a, seen) {
		out.Person = a.By.GRN
	}
	return out
}

// teamPieceToBot renders a piece c's bot receives for a team.
func (s *Server) teamPieceToBot(c *caller, p teammail.Piece, seen map[contact.Question]bool) apigen.BotMail {
	out := apigen.BotMail{
		Id: p.ID, Bot: c.user.GRN.String(), Person: p.Writer.GRN, Direction: apigen.BotMailDirection(registration.DirectionIn),
		Team: botMailTeam(p.Team, p.TeamName, apigen.BotMailToTeam, seen[readingTeam(p.Team)]),
		Body: p.Body, InReplyTo: given(p.InReplyTo), CreatedAt: p.CreatedAt, Standing: apigen.BotMailStanding(message.StandingInOrg),
	}
	if p.Holder != "" {
		out.HeldAt, out.Holder = &p.HeldAt, s.holderSeen(c, p, seen)
	}
	return out
}

func botMailTeam(id, name string, side apigen.BotMailTeamSide, seen bool) *apigen.BotMailTeam {
	named := teamNamed(id, name, seen)
	return &apigen.BotMailTeam{Id: named.Id, Name: named.Name, Side: side}
}
