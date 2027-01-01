package api

import (
	"context"
	"net/http"
	"slices"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/contact"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/seat"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The routes of the seats an organization keeps for its members' bots
// (ADR-0393). A seat is agreed to by people, so every one of them takes
// a session, but for its mail (seat_mail.go).

var (
	errNoSeats = errorx.New(errorx.KindUnavailable, "seats are not configured")
	// errNotKeeper refuses to name keeper a member who may not do what a
	// keeper does.
	errNotKeeper = errorx.New(errorx.KindInvalidArgument, "a seat's keeper is an administrator of the organization")
	errSeatBot   = errorx.New(errorx.KindInvalidArgument, "the bot named is none of the organization's")
)

// WithSeats gives the server the store of seats. A server without it
// answers their routes unavailable.
func (s *Server) WithSeats(store seat.Store) *Server {
	s.seats = store
	return s
}

// seatCall resolves the signed-in member who takes a step on a seat, as
// by reads them. What the step needs beside being one is its own check.
func (s *Server) seatCall(r *http.Request, by asker, orgSlug apigen.Org) (*caller, error) {
	u, err := by(r)
	if err != nil {
		return nil, err
	}
	if s.seats == nil {
		return nil, errNoSeats
	}
	return s.callerIn(r, orgGRN(orgSlug), u)
}

// seatCallAs is seatCall of somebody who holds action on the
// organization.
func (s *Server) seatCallAs(r *http.Request, by asker, orgSlug apigen.Org, action string) (*caller, error) {
	u, err := by(r)
	if err != nil {
		return nil, err
	}
	if s.seats == nil {
		return nil, errNoSeats
	}
	return s.authorizedCaller(r, orgGRN(orgSlug), orgGRN(orgSlug), u, action)
}

// seatStep takes a step and waits until the policy service has applied
// what it changed.
func (s *Server) seatStep(r *http.Request, c *caller, step func(context.Context) error) error {
	ctx, raised := s.recording(r.Context())
	if err := step(ctx); err != nil {
		return err
	}
	return s.awaitRaised(r.Context(), raised, c.org.String())
}

// ListBotSeats answers the organization's seats by name.
func (s *Server) ListBotSeats(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListBotSeatsParams) {
	c, err := s.seatCallAs(r, s.reader, orgSlug, org.ActionBotRead)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, listfilter.MaxPageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	seats, err := s.seats.List(r.Context(), c.org, p.Filter())
	if err != nil {
		writeError(w, err)
		return
	}
	seats, next := listfilter.Cut(seats, p, func(t seat.Seat) listfilter.Cursor {
		return listfilter.Cursor{Key: t.Last.Name, ID: t.GRN.String()}
	})
	registers, err := s.registrar(r.WithContext(policydecision.AsProbe(r.Context())), c)
	if err != nil {
		writeError(w, err)
		return
	}
	views, err := s.seatViews(r, c, registers, seats)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.BotSeatList{Seats: views, NextPageToken: next})
}

// GetBotSeat answers a seat, with its instructions to who may read them.
func (s *Server) GetBotSeat(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.SeatSlug) {
	c, err := s.seatCallAs(r, s.reader, orgSlug, org.ActionBotRead)
	if err != nil {
		writeError(w, err)
		return
	}
	registers, err := s.registrar(r.WithContext(policydecision.AsProbe(r.Context())), c)
	if err != nil {
		writeError(w, err)
		return
	}
	found, err := s.seats.Get(r.Context(), c.org, contact.SeatGRN(c.org, slug))
	if err != nil {
		writeError(w, err)
		return
	}
	views, err := s.seatViews(r, c, registers, []seat.Seat{found})
	if err != nil {
		writeError(w, err)
		return
	}
	if registers || found.ShownTo(c.user.GRN) {
		views[0].Instructions = &found.Last.Instructions
	}
	writeJSON(w, http.StatusOK, views[0])
}

// writeSeat answers a step an administrator took with the seat it left.
func (s *Server) writeSeat(w http.ResponseWriter, r *http.Request, c *caller, status int, t seat.Seat) {
	views, err := s.seatViews(r, c, true, []seat.Seat{t})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, status, views[0])
}

// CreateBotSeat makes an open seat.
func (s *Server) CreateBotSeat(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.seatCallAs(r, s.manager, orgSlug, org.ActionBotRegister)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.BotSeatDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	d := seat.Draft{Terms: termsOf(body.Terms), InstructionsShown: body.InstructionsShown == nil || *body.InstructionsShown}
	if body.About != nil && *body.About != "" {
		if d.About, err = contact.CheckIntro(*body.About); err != nil {
			writeError(w, err)
			return
		}
	}
	if body.Teams != nil {
		if d.Teams, err = s.seatTeams(r, c, *body.Teams); err != nil {
			writeError(w, err)
			return
		}
	}
	if body.Keeper != nil {
		if d.Keeper, err = s.keeperOf(r, c, *body.Keeper); err != nil {
			writeError(w, err)
			return
		}
	}
	made, err := s.seats.Create(r.Context(), c.org, c.user.GRN, d)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeSeat(w, r, c, http.StatusCreated, made)
}

// ChangeBotSeat changes a seat beside its terms.
func (s *Server) ChangeBotSeat(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.SeatSlug) {
	c, err := s.seatCallAs(r, s.manager, orgSlug, org.ActionBotRegister)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.BotSeatPatch
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	address := contact.SeatGRN(c.org, slug)
	p := seat.Patch{InstructionsShown: body.InstructionsShown}
	if p.About, err = introPatch(body.About); err != nil {
		writeError(w, err)
		return
	}
	if body.Teams != nil {
		teams, err := s.seatTeams(r, c, *body.Teams)
		if err != nil {
			writeError(w, err)
			return
		}
		// A team the caller may not read is not among those they were
		// answered, so leaving it out does not take the seat out of it.
		unseen, err := s.unseenTeams(r, c, address)
		if err != nil {
			writeError(w, err)
			return
		}
		teams = append(teams, unseen...)
		p.Teams = &teams
	}
	if body.Keeper != nil {
		keeper, err := s.keeperOf(r, c, *body.Keeper)
		if err != nil {
			writeError(w, err)
			return
		}
		p.Keeper = &keeper
	}
	changed, err := s.seats.Change(r.Context(), c.org, address, c.user.GRN, p)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeSeat(w, r, c, http.StatusOK, changed)
}

// ChangeBotSeatTerms writes the next version of a seat's terms.
func (s *Server) ChangeBotSeatTerms(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.SeatSlug) {
	c, err := s.seatCallAs(r, s.manager, orgSlug, org.ActionBotRegister)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.BotSeatTermsChange
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	changed, err := s.seats.ChangeTerms(r.Context(), c.org, contact.SeatGRN(c.org, slug), c.user.GRN, body.Version, termsOf(body.Terms))
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeSeat(w, r, c, http.StatusOK, changed)
}

// DeleteBotSeat deletes a seat with the bot the caller read in it.
func (s *Server) DeleteBotSeat(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.SeatSlug, params apigen.DeleteBotSeatParams) {
	c, err := s.seatCallAs(r, s.manager, orgSlug, org.ActionBotRegister)
	if err != nil {
		writeError(w, err)
		return
	}
	var bot grn.GRN
	if params.Bot != nil {
		if bot, err = seatedBot(c, *params.Bot); err != nil {
			writeError(w, err)
			return
		}
	}
	err = s.seatStep(r, c, func(ctx context.Context) error {
		return s.seats.Delete(ctx, c.org, contact.SeatGRN(c.org, slug), c.user.GRN, params.Version, bot)
	})
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// RemoveBotFromSeat takes a bot out of its seat, for its owner or
// whoever holds iam:bot.register on it. The policy service knows no bot
// that left, so one that is gone already is asked on the organization,
// or is its owner's.
func (s *Server) RemoveBotFromSeat(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.SeatSlug, params apigen.RemoveBotFromSeatParams) {
	c, err := s.seatCall(r, s.manager, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	bot, err := seatedBot(c, params.Bot)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.mayRemove(r, c, bot); err != nil {
		writeError(w, err)
		return
	}
	err = s.seatStep(r, c, func(ctx context.Context) error {
		return s.seats.Remove(ctx, c.org, contact.SeatGRN(c.org, slug), c.user.GRN, bot)
	})
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) mayRemove(r *http.Request, c *caller, bot grn.GRN) error {
	if s.registrations == nil {
		return errNoSeats
	}
	b, err := s.registrations.Get(r.Context(), bot)
	if err != nil {
		return err
	}
	on := bot
	if b.State == registration.StateEnded {
		if b.Owner == c.user.GRN {
			return nil
		}
		on = c.org
	}
	allowed, err := s.allows(r, c, on, org.ActionBotRegister)
	if err != nil {
		return err
	}
	if !allowed {
		return errorx.New(errorx.KindPermissionDenied, "insufficient role")
	}
	return nil
}

// seatedBot reads the GRN of a bot of the caller's organization.
func seatedBot(c *caller, text string) (grn.GRN, error) {
	bot, err := grn.Parse(text)
	if err != nil || bot != registration.NewBotGRN(c.org, bot.Identifier) {
		return grn.GRN{}, errSeatBot
	}
	return bot, nil
}

func termsOf(t apigen.BotSeatTerms) seat.Terms {
	return seat.Terms{Name: t.Name, Job: t.Job, Instructions: t.Instructions}
}

// seatTeams reads the teams a seat is to be in, each one the caller may
// read. Another is none of the organization's.
func (s *Server) seatTeams(r *http.Request, c *caller, named []string) ([]grn.GRN, error) {
	teams := make([]grn.GRN, 0, len(named))
	for _, text := range named {
		team, err := grn.Parse(text)
		if err != nil || team != groupGRN(c.org.Identifier, team.Identifier) {
			return nil, seat.ErrTeamUnknown
		}
		teams = append(teams, team)
	}
	if err := seat.ValidateTeams(teams); err != nil {
		return nil, err
	}
	if err := s.restsOn(r, teams...); err != nil {
		return nil, err
	}
	read, err := readableSet(s, r, c, org.ActionGroupRead, slices.Clone(teams))
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(teams, func(g grn.GRN) bool { return !read[g] }) {
		return nil, seat.ErrTeamUnknown
	}
	return teams, nil
}

func (s *Server) unseenTeams(r *http.Request, c *caller, address grn.GRN) ([]grn.GRN, error) {
	held, err := s.seats.Get(r.Context(), c.org, address)
	if err != nil {
		return nil, err
	}
	teams := make([]grn.GRN, len(held.Teams))
	for i, t := range held.Teams {
		teams[i] = t.GRN
	}
	read, err := readableSet(s, r, c, org.ActionGroupRead, slices.Clone(teams))
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(teams, func(g grn.GRN) bool { return read[g] }), nil
}

// keeperOf reads who is to answer for a seat: a member who may register
// bots.
func (s *Server) keeperOf(r *http.Request, c *caller, text string) (grn.GRN, error) {
	keeper, err := s.memberNamedBy(r, c, text)
	if err != nil {
		return grn.GRN{}, err
	}
	if err := s.restsOn(r, keeper); err != nil {
		return grn.GRN{}, err
	}
	may, err := s.answers(r.Context(), []policydecision.Question{keeps(c.org, keeper)})
	if err != nil {
		return grn.GRN{}, err
	}
	if !may[0] {
		return grn.GRN{}, errNotKeeper
	}
	return keeper, nil
}

// memberNamedBy reads a person of the organization. A bot, and anything
// else, is no member.
func (s *Server) memberNamedBy(r *http.Request, c *caller, text string) (grn.GRN, error) {
	member, err := grn.Parse(text)
	if err != nil || member.ServiceType != user.ServiceType {
		return grn.GRN{}, seat.ErrMemberUnknown
	}
	_, err = s.orgs.GetMember(r.Context(), c.org, member)
	if errorx.IsKind(err, errorx.KindNotFound) {
		return grn.GRN{}, seat.ErrMemberUnknown
	}
	return member, err
}

// keeps asks whether a member may do what a seat's keeper does.
func keeps(orgGRN, member grn.GRN) policydecision.Question {
	return policydecision.Question{Subject: member, Action: org.ActionBotRegister, Resource: orgGRN}
}

// answers asks questions of whoever each names, as probes, in as many
// calls as they take. An error of the service is unavailable, never an
// allow.
func (s *Server) answers(ctx context.Context, asked []policydecision.Question) ([]bool, error) {
	out := make([]bool, 0, len(asked))
	for i := range asked {
		asked[i].Probe = true
		asked[i].WithoutPermits = asked[i].WithoutPermits || actionRules[asked[i].Action].withoutPermits
	}
	for chunk := range slices.Chunk(asked, evaluationsPerCall) {
		decisions, err := s.decisions.Evaluations(ctx, chunk)
		if err != nil {
			return nil, errorx.Wrap(err, "policy decision", errorx.KindUnavailable)
		}
		for _, d := range decisions {
			out = append(out, d.Allowed)
		}
	}
	return out, nil
}

// seatSight is what of the seats of one organization somebody is
// answered: the teams they may read, and the keepers who are one still.
type seatSight struct{ teams, keepers map[grn.GRN]bool }

// see asks what u is answered of teams and keepers in an organization.
func (s *Server) see(ctx context.Context, u *user.User, orgGRN grn.GRN, teams []seat.Named, keepers []*seat.Named) (seatSight, error) {
	out := seatSight{teams: map[grn.GRN]bool{}, keepers: map[grn.GRN]bool{}}
	var asked []policydecision.Question
	for _, t := range teams {
		if _, had := out.teams[t.GRN]; !had {
			out.teams[t.GRN] = false
			q := partiesOf(u)
			q.Action, q.Resource = org.ActionGroupRead, t.GRN
			asked = append(asked, q)
		}
	}
	readers := len(asked)
	for _, k := range keepers {
		if k == nil {
			continue
		}
		if _, had := out.keepers[k.GRN]; !had {
			out.keepers[k.GRN] = false
			asked = append(asked, keeps(orgGRN, k.GRN))
		}
	}
	may, err := s.answers(ctx, asked)
	if err != nil {
		return seatSight{}, err
	}
	for i, q := range asked {
		if i < readers {
			out.teams[q.Resource] = may[i]
		} else {
			out.keepers[q.Subject] = may[i]
		}
	}
	return out, nil
}

func (v seatSight) readable(teams []seat.Named) []apigen.ContactName {
	out := []apigen.ContactName{}
	for _, t := range teams {
		if v.teams[t.GRN] {
			out = append(out, contactName(t))
		}
	}
	return out
}

func (v seatSight) keeper(k *seat.Named) *apigen.ContactName {
	if k == nil || !v.keepers[k.GRN] {
		return nil
	}
	out := contactName(*k)
	return &out
}

func contactName(n seat.Named) apigen.ContactName {
	return apigen.ContactName{Id: n.GRN.String(), Name: given(n.Name)}
}

// seatViews renders seats for c, without their instructions. registers
// says that c holds iam:bot.register on the organization, who alone is
// answered what waits at a seat, what its bot was not given, and every
// request.
func (s *Server) seatViews(r *http.Request, c *caller, registers bool, seats []seat.Seat) ([]apigen.BotSeat, error) {
	var teams []seat.Named
	var keepers []*seat.Named
	var addresses []grn.GRN
	for _, t := range seats {
		teams = append(append(teams, t.Teams...), t.TeamsApart...)
		keepers, addresses = append(keepers, t.Keeper), append(addresses, t.GRN)
	}
	sight, err := s.see(r.Context(), c.user, c.org, teams, keepers)
	if err != nil {
		return nil, err
	}
	kept, leftOut, tasks := map[grn.GRN]seat.Kept{}, []apigen.BotSeatRight{}, map[grn.GRN]int{}
	if registers {
		if kept, err = s.seats.Kept(r.Context(), c.org, addresses); err != nil {
			return nil, err
		}
		if tasks, err = s.seatTasks(r.Context(), c.org, kept); err != nil {
			return nil, err
		}
		var rights []seat.Right
		for _, g := range addresses {
			rights = append(rights, kept[g].LeftOut...)
		}
		if leftOut, err = s.rightViews(r, c, rights); err != nil {
			return nil, err
		}
	}
	out := make([]apigen.BotSeat, len(seats))
	for i, t := range seats {
		out[i] = apigen.BotSeat{
			Id: t.GRN.String(), State: apigen.BotSeatState(t.State), Version: t.Last.Number,
			Name: t.Last.Name, Job: t.Last.Job, InstructionsShown: t.InstructionsShown, About: given(t.About),
			Keeper: sight.keeper(t.Keeper), Teams: sight.readable(t.Teams), CreatedAt: t.CreatedAt,
		}
		if t.Bot != nil {
			apart := sight.readable(t.TeamsApart)
			out[i].Bot, out[i].TeamsApart = seatBotToAPI(*t.Bot), &apart
		}
		if t.Request != nil && (registers || t.Request.Member.GRN == c.user.GRN) {
			out[i].Request = seatRequestToAPI(*t.Request)
		}
		if registers {
			k := kept[t.GRN]
			if n := len(k.LeftOut); n > 0 {
				those := leftOut[:n]
				leftOut, out[i].LeftOut = leftOut[n:], &those
			}
			out[i].Waiting = waitingToAPI(k.Waiting, tasks[t.GRN])
		}
	}
	return out, nil
}

func seatBotToAPI(b seat.Bot) *apigen.BotSeatBot {
	out := &apigen.BotSeatBot{
		Grn: b.GRN.String(), Name: b.Name, Owner: contactName(b.Owner), AcceptedVersion: b.Accepted, Since: b.Since, Ai: toldAIToAPI(b.AI),
	}
	if b.Declined != 0 {
		out.DeclinedVersion = &b.Declined
	}
	if b.Isolation != "" {
		isolation := apigen.BotIsolation(b.Isolation)
		out.Isolation = &isolation
	}
	return out
}

func seatRequestToAPI(q seat.Request) *apigen.BotSeatRequest {
	return &apigen.BotSeatRequest{
		Id: q.ID, By: apigen.BotSeatRequestBy(q.By), Member: contactName(q.Member), Version: q.Version, At: q.At,
	}
}

func waitingToAPI(w seat.Waiting, tasks int) *apigen.BotSeatWaiting {
	out := &apigen.BotSeatWaiting{Messages: w.Messages, Tasks: tasks, From: make([]apigen.ContactName, len(w.From))}
	for i, who := range w.From {
		out.From[i] = contactName(who)
	}
	if !w.Since.IsZero() {
		out.Since = &w.Since
	}
	return out
}
