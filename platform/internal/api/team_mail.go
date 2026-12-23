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
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/teammail"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

var errNoTeamMail = errorx.New(errorx.KindUnavailable, "team mail is not configured")

// WithTeamMail sets the service that sends and answers the mail of
// teams. A server without it answers those routes unavailable.
func (s *Server) WithTeamMail(mail *teammail.Service) *Server {
	s.teamMail = mail
	return s
}

// partyIn is u as a team's mail names it.
func partyIn(u *user.User) teammail.Party {
	p := teammail.Party{GRN: u.GRN.String(), Owner: u.GRN.String()}
	if !u.OnBehalfOf.IsZero() {
		p.Owner = u.OnBehalfOf.String()
	}
	return p
}

// maySend asks of each pair whether the writer may send mail to the
// bot, each bot together with whom it acts for: what a person's mail to
// it asks, and between two bots what mail asks both ways, since the bot
// answers (ADR-0394 decision 10). It asks of others than the caller, so
// it leaves no record of a denial of theirs.
func (s *Server) maySend(ctx context.Context, pairs []teammail.Pair) ([]bool, error) {
	var asked []policydecision.Question
	var of []int
	for i, p := range pairs {
		ask := func(from, to teammail.Party, action string) error {
			q := policydecision.Question{Action: action, Probe: true}
			var err error
			if q.Subject, err = grn.Parse(from.Owner); err != nil {
				return err
			}
			if from.IsBot() {
				if q.Actor, err = grn.Parse(from.GRN); err != nil {
					return err
				}
			}
			if q.Resource, err = grn.Parse(to.GRN); err != nil {
				return err
			}
			asked, of = append(asked, q), append(of, i)
			return nil
		}
		err := ask(p.Writer, p.Bot, org.ActionBotRead)
		if err == nil && p.Writer.IsBot() {
			if err = ask(p.Writer, p.Bot, message.ActionSend); err == nil {
				err = ask(p.Bot, p.Writer, message.ActionSend)
			}
		}
		if err != nil {
			return nil, errorx.Wrap(err, "a party of a team's mail", errorx.KindInternal)
		}
	}
	may := make([]bool, len(pairs))
	for i := range may {
		may[i] = true
	}
	for from := 0; from < len(asked); from += evaluationsPerCall {
		chunk := asked[from:min(from+evaluationsPerCall, len(asked))]
		decisions, err := s.decisions.Evaluations(ctx, chunk)
		if err != nil {
			return nil, s.issuer.Undecided(ctx, chunk[0], err)
		}
		for i, d := range decisions {
			if d.ActorRefused {
				// The service may not hold the bot yet, which decides
				// nothing. One that is a bot of that owner's no more is
				// refused.
				err := s.issuer.Undecided(ctx, chunk[i], policydecision.ErrActorNotSubjects)
				if errorx.IsKind(err, errorx.KindUnavailable) {
					return nil, err
				}
			}
			may[of[from+i]] = may[of[from+i]] && d.Allowed
		}
	}
	return may, nil
}

// receivedBy answers, of each way up from a team to the one whose
// contact receives, that last team, leaving out one with a team on the
// way that c may not read: it would say that such a team is there
// (garam ADR-0411 decision 4).
func (s *Server) receivedBy(ctx context.Context, c *caller, ways map[string][]teammail.Named) (map[string]*apigen.ContactName, error) {
	var asked []contact.Question
	for _, way := range ways {
		for _, team := range way {
			asked = append(asked, contact.Question{Action: org.ActionGroupRead, On: team.ID})
		}
	}
	seen, err := s.seenBy(ctx, c, asked)
	if err != nil {
		return nil, err
	}
	out := map[string]*apigen.ContactName{}
	for team, way := range ways {
		hidden := func(t teammail.Named) bool {
			return !seen[contact.Question{Action: org.ActionGroupRead, On: t.ID}]
		}
		if len(way) > 0 && !slices.ContainsFunc(way, hidden) {
			last := way[len(way)-1]
			out[team] = &apigen.ContactName{Id: last.ID, Name: given(last.Name)}
		}
	}
	return out, nil
}

// receivers answers who would receive what c sent each of teams now, as
// receivedBy says it.
func (s *Server) receivers(ctx context.Context, c *caller, teams []string) (map[string]*apigen.ContactName, error) {
	if s.teamMail == nil || len(teams) == 0 {
		return nil, nil
	}
	ways, err := s.teamMail.Receives(ctx, c.org, partyIn(c.user), teams, s.maySend)
	if err != nil {
		return nil, err
	}
	return s.receivedBy(ctx, c, ways)
}

// seenBy asks asked for c, each once.
func (s *Server) seenBy(ctx context.Context, c *caller, asked []contact.Question) (map[contact.Question]bool, error) {
	seen := map[contact.Question]bool{}
	var once []contact.Question
	for _, q := range asked {
		if _, met := seen[q]; !met {
			seen[q], once = false, append(once, q)
		}
	}
	answers, err := s.answersTo(ctx, c, once)
	if err != nil {
		return nil, err
	}
	for i, q := range once {
		seen[q] = answers[i]
	}
	return seen, nil
}

// seeing is what decides whether a caller in of may be told who is at
// address.
func seeing(of grn.GRN, address string) contact.Question {
	g, err := grn.Parse(address)
	switch {
	case err != nil:
		return contact.Question{}
	case contact.IsSeat(g):
		return contact.Question{Action: org.ActionBotRead, On: contact.BotIn(of, g.Identifier).String()}
	case g.ServiceType == registration.ServiceType:
		return contact.Question{Action: org.ActionBotRead, On: address}
	}
	return contact.Question{Action: org.ActionOrgMemberList, On: of.String()}
}

func readingTeam(team string) contact.Question {
	return contact.Question{Action: org.ActionGroupRead, On: team}
}

// teamNamed is a team by its address, with its name where seen says so.
func teamNamed(id, name string, seen bool) apigen.ContactName {
	out := apigen.ContactName{Id: id}
	if seen {
		out.Name = given(name)
	}
	return out
}

// SendTeamMail stores mail for a team, from a member who may read it or
// a bot that may message it, and answers one who may not as at a team
// that is not there.
func (s *Server) SendTeamMail(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, group apigen.GroupSlug) {
	sent, err := s.mailTeam(r, orgSlug, groupGRN(orgSlug, group))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, sent)
}

func (s *Server) mailTeam(r *http.Request, orgSlug apigen.Org, team grn.GRN) (apigen.TeamMailSent, error) {
	var none apigen.TeamMailSent
	u, err := s.delegatedOrSession(r)
	if err != nil {
		return none, err
	}
	if s.teamMail == nil {
		return none, errNoTeamMail
	}
	if err := team.Validate(); err != nil {
		return none, err
	}
	c, err := s.reachingCaller(r, orgSlug, u, message.ActionSend)
	if err != nil {
		return none, err
	}
	action := org.ActionGroupRead
	if isRegisteredBot(u) {
		action = message.ActionSend
	}
	allowed, err := s.allowsEach(r.Context(), c, team, []string{action})
	if err != nil {
		return none, err
	}
	if !allowed {
		return none, teammail.ErrTeamNotFound
	}
	var req apigen.TeamMailBody
	if err := decodeJSON(r, &req); err != nil {
		return none, err
	}
	if err := registration.ValidateBody(req.Body); err != nil {
		return none, err
	}
	d := teammail.Draft{Team: team.String(), Writer: partyIn(u), Body: req.Body}
	if req.InReplyTo != nil {
		if d.InReplyTo = *req.InReplyTo; d.InReplyTo == "" {
			return none, teammail.ErrInReplyTo
		}
	}
	ctx := audit.OnBehalfOf(r.Context(), u.OnBehalfOf)
	p, way, err := s.teamMail.Deliver(ctx, c.org, d, s.maySend)
	if err != nil {
		return none, err
	}
	out := apigen.TeamMailSent{Id: p.ID, Team: p.Team, InReplyTo: given(p.InReplyTo), Body: p.Body, CreatedAt: p.CreatedAt}
	// The mail is stored, so nothing after it is an error: the writer
	// would send it again. Nobody named is what they may always be told.
	if by, err := s.receivedBy(ctx, c, map[string][]teammail.Named{p.Team: way}); err == nil {
		out.ReceivedBy = by[p.Team]
	}
	return out, nil
}

// teamMailCall is a member who takes or answers a team's mail by their
// session.
func (s *Server) teamMailCall(r *http.Request, orgSlug apigen.Org) (*caller, error) {
	u, err := s.currentUser(r)
	if err != nil {
		return nil, err
	}
	if s.teamMail == nil {
		return nil, errNoTeamMail
	}
	return s.reachingCaller(r, orgSlug, u)
}

// TakeTeamMail has the caller hold a piece they receive.
func (s *Server) TakeTeamMail(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, mail apigen.TeamMailId) {
	c, err := s.teamMailCall(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	held, err := s.teamMail.Hold(r.Context(), c.org, mail, partyIn(c.user), s.maySend)
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := s.teamMailToAPI(r.Context(), c, []teammail.Piece{held})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out[0])
}

// ReplyTeamMail answers a piece the caller receives, in the team's
// name.
func (s *Server) ReplyTeamMail(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, mail apigen.TeamMailId) {
	c, err := s.teamMailCall(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	var req apigen.BotMailBody
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := registration.ValidateBody(req.Body); err != nil {
		writeError(w, err)
		return
	}
	a, err := s.teamMail.Respond(r.Context(), c.org, mail, partyIn(c.user), req.Body, s.maySend,
		s.mayAnswer(r, c.org, c.user, org.ActionBotRead))
	if err != nil {
		writeError(w, err)
		return
	}
	answers := []teammail.Answer{a}
	writeJSON(w, http.StatusCreated, teamRepliesToAPI(c.user, answers, s.answersSeenIfTold(r.Context(), c.user, answers))[0])
}

// mayAnswer asks whether u may write to the bot that wrote a piece, by
// action, as mail from u to it asks (ADR-0388). A person is asked about
// by no policy.
func (s *Server) mayAnswer(r *http.Request, of grn.GRN, u *user.User, action string) func(teammail.Party) error {
	return func(writer teammail.Party) error {
		if !writer.IsBot() {
			return nil
		}
		target, err := grn.Parse(writer.GRN)
		if err != nil {
			return err
		}
		err = s.authorizeOn(r, of, target, u, action)
		if errorx.IsKind(err, errorx.KindPermissionDenied) || errorx.IsKind(err, errorx.KindNotFound) {
			return teammail.ErrWriterRefused
		}
		return err
	}
}

// ListMyTeamMail answers the mail of teams the caller receives, each
// organization's read by itself (ADR-0395 decision 7).
func (s *Server) ListMyTeamMail(w http.ResponseWriter, r *http.Request, params apigen.ListMyTeamMailParams) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.teamMail == nil {
		writeError(w, errNoTeamMail)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, nil, teammail.MaxPage)
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := s.everyTeamMail(r, u, params.OnlyOrg, p.Size, params.PageToken)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// readWaits is what one organization's part of the list read.
type readWaits struct {
	waits teammail.Waits
	shown []apigen.TeamMail
}

func (s *Server) everyTeamMail(r *http.Request, u *user.User, only *string, size int, token *string) (apigen.TeamMailList, error) {
	var out apigen.TeamMailList
	at, err := placesOf(token)
	if err != nil {
		return out, err
	}
	for _, c := range at.held {
		if _, err := c.Time(); err != nil {
			return out, err
		}
	}
	r, cancel, orgs, err := s.listOf(r, u.GRN, only, at)
	if err != nil {
		return out, err
	}
	defer cancel()
	read, err := eachOrg(s, r, orgs, only != nil, func(r *http.Request, o ownOrg) (readWaits, error) {
		var part readWaits
		var err error
		part.waits, err = s.teamMail.Received(r.Context(), o.grn, contact.AddressOf(u.GRN.String()), size+1, at.after(o.grn.String()), s.maySend)
		if err != nil {
			return part, err
		}
		part.shown, err = s.teamMailToAPI(r.Context(), &caller{org: o.grn, user: u}, part.waits.Pieces)
		return part, err
	}, nil)
	if err != nil {
		return out, err
	}
	out.Orgs = read.orgs
	parts := make(map[string][]apigen.TeamMail, len(read.values))
	for of, part := range read.values {
		parts[of] = part.shown
	}
	mail, next := mergeParts(parts, size, at, func(a, b apigen.TeamMail) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.Id, b.Id))
	}, func(m apigen.TeamMail) listfilter.Cursor { return listfilter.At(m.CreatedAt, m.Id) })
	// Where a read stopped looking before it filled a page, the next goes
	// on from there and not from the last piece it found.
	for of, part := range read.values {
		found := part.waits.Pieces
		if !part.waits.More || len(found) > size {
			continue
		}
		if n := len(found); n == 0 || at.after(of) == listfilter.At(found[n-1].CreatedAt, found[n-1].ID) {
			at.set(of, part.waits.At)
		}
		goesOn := at.token()
		next = &goesOn
	}
	out.Mail, out.NextPageToken = mail, next
	return out, nil
}

// ListMyTeamReplies answers what teams answered the caller.
func (s *Server) ListMyTeamReplies(w http.ResponseWriter, r *http.Request, params apigen.ListMyTeamRepliesParams) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.teamMail == nil {
		writeError(w, errNoTeamMail)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, teammail.MaxPage)
	if err != nil {
		writeError(w, err)
		return
	}
	answers, err := s.teamMail.Replies(r.Context(), u.GRN, p.Filter())
	if err != nil {
		writeError(w, err)
		return
	}
	answers, next := listfilter.Cut(answers, p, func(a teammail.Answer) listfilter.Cursor { return listfilter.At(a.CreatedAt, a.ID) })
	seen, err := s.answersSeen(r.Context(), u, answers)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.TeamReplyList{Replies: teamRepliesToAPI(u, answers, seen), NextPageToken: next})
}

// teamMailToAPI renders pieces for c, who receives them, with a team's
// name and who holds one where c may see them.
func (s *Server) teamMailToAPI(ctx context.Context, c *caller, pieces []teammail.Piece) ([]apigen.TeamMail, error) {
	seen, err := s.seenOf(ctx, c, pieces)
	if err != nil {
		return nil, err
	}
	out := make([]apigen.TeamMail, len(pieces))
	for i, p := range pieces {
		out[i] = apigen.TeamMail{
			Id: p.ID, Org: c.org.Identifier, Team: teamNamed(p.Team, p.TeamName, seen[readingTeam(p.Team)]),
			From:      apigen.ContactName{Id: contact.AddressOf(p.Writer.GRN), Name: given(p.WriterName)},
			InReplyTo: given(p.InReplyTo), Body: p.Body, CreatedAt: p.CreatedAt,
		}
		if p.Holder != "" {
			out[i].HeldAt, out[i].Holder = &p.HeldAt, s.holderSeen(c, p, seen)
		}
	}
	return out, nil
}

// seenOf asks what teamMailToAPI tells c only where they may see it.
func (s *Server) seenOf(ctx context.Context, c *caller, pieces []teammail.Piece) (map[contact.Question]bool, error) {
	var asked []contact.Question
	for _, p := range pieces {
		asked = append(asked, readingTeam(p.Team))
		if p.Holder != "" {
			asked = append(asked, seeing(c.org, p.Holder))
		}
	}
	return s.seenBy(ctx, c, asked)
}

// holderSeen is who holds p, nil where c may not see them. One sees
// themself whatever their token carries: a piece with no holder named
// reads as another's, and nobody would answer it.
func (s *Server) holderSeen(c *caller, p teammail.Piece, seen map[contact.Question]bool) *apigen.ContactName {
	if p.Holder != contact.AddressOf(c.user.GRN.String()) && !seen[seeing(c.org, p.Holder)] {
		return nil
	}
	return &apigen.ContactName{Id: p.Holder, Name: given(p.HolderName)}
}

// teamRepliesToAPI renders answers, of any of their organizations, for
// u, naming whom seen says u may see.
func teamRepliesToAPI(u *user.User, answers []teammail.Answer, seen map[contact.Question]bool) []apigen.TeamReply {
	out := make([]apigen.TeamReply, len(answers))
	for i, a := range answers {
		out[i] = apigen.TeamReply{
			Id: a.ID, Org: a.Org.Identifier, Team: teamNamed(a.Team, a.TeamName, a.ByGaram || seen[readingTeam(a.Team)]),
			InReplyTo: a.InReplyTo, Body: a.Body, CreatedAt: a.CreatedAt,
		}
		if a.ByGaram {
			out[i].ByGaram = &a.ByGaram
		}
		if by := contact.AddressOf(a.By.GRN); answererSeen(u, a, seen) {
			out[i].By = &apigen.ContactName{Id: by, Name: given(a.ByName)}
		}
	}
	return out
}

// answersSeen asks what an answer tells u only where they may see it,
// each in its organization.
func (s *Server) answersSeen(ctx context.Context, u *user.User, answers []teammail.Answer) (map[contact.Question]bool, error) {
	asked := map[grn.GRN][]contact.Question{}
	for _, a := range answers {
		if a.ByGaram {
			continue
		}
		asked[a.Org] = append(asked[a.Org], readingTeam(a.Team))
		if a.By.GRN != "" {
			asked[a.Org] = append(asked[a.Org], seeing(a.Org, contact.AddressOf(a.By.GRN)))
		}
	}
	seen := map[contact.Question]bool{}
	for of, questions := range asked {
		answered, err := s.seenBy(ctx, &caller{org: of, user: u}, questions)
		if err != nil {
			return nil, err
		}
		for q, yes := range answered {
			seen[q] = yes
		}
	}
	return seen, nil
}

// answersSeenIfTold is answersSeen of answers just stored: nothing after
// that is an error, or the writer would send them again, so where it is
// not told what u may see, it is nothing.
func (s *Server) answersSeenIfTold(ctx context.Context, u *user.User, answers []teammail.Answer) map[contact.Question]bool {
	seen, err := s.answersSeen(ctx, u, answers)
	if err != nil {
		return nil
	}
	return seen
}

// answererSeen says whether u may be told who wrote a for the team.
func answererSeen(u *user.User, a teammail.Answer, seen map[contact.Question]bool) bool {
	return a.By.GRN != "" && (a.By.GRN == u.GRN.String() || seen[seeing(a.Org, contact.AddressOf(a.By.GRN))])
}
