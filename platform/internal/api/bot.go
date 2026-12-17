package api

import (
	"context"
	"net/http"
	"strconv"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ListBots lists the org's bots, leaving out each bot whose own
// read the caller is denied. Requires the member role.
func (s *Server) ListBots(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListBotsParams) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	c, err := s.authorizedCaller(r, orgGRN(orgSlug), orgGRN(orgSlug), u, org.ActionBotRead)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, listfilter.MaxPageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	bots, err := s.bots.ListByOrg(r.Context(), orgGRN(orgSlug), p.Filter())
	if err != nil {
		writeError(w, err)
		return
	}
	bots, next := listfilter.Cut(bots, p, func(a *bot.Bot) listfilter.Cursor { return listfilter.Cursor{ID: a.GRN.String()} })
	bots, err = visible(s, r, c, org.ActionBotRead, bots, func(a *bot.Bot) grn.GRN { return a.GRN })
	if err != nil {
		writeError(w, err)
		return
	}
	assignments, err := s.assignmentsOf(r.Context(), orgGRN(orgSlug))
	if err != nil {
		writeError(w, err)
		return
	}
	generations, err := s.bots.LatestGenerationsByOrg(r.Context(), orgGRN(orgSlug))
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.BotPage{Bots: make([]apigen.Bot, 0, len(bots)), NextPageToken: next}
	for _, a := range bots {
		var generation *bot.Generation
		if g, ok := generations[a.GRN]; ok {
			generation = &g
		}
		out.Bots = append(out.Bots, botToAPI(a, assignments[a.GRN.String()], generation))
	}
	writeJSON(w, http.StatusOK, out)
}

// GetBot returns a bot of the org. Requires the member role.
func (s *Server) GetBot(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	g := botGRN(orgSlug, botSlug)
	if err := s.authorizeOn(r, orgGRN(orgSlug), g, u, org.ActionBotRead); err != nil {
		writeError(w, err)
		return
	}
	a, err := s.bots.Get(r.Context(), g)
	if err != nil {
		writeError(w, err)
		return
	}
	assignment, err := s.assignmentOf(r.Context(), g)
	if err != nil {
		writeError(w, err)
		return
	}
	generation, err := s.bots.LatestGeneration(r.Context(), g)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, botToAPI(a, assignment, generation))
}

// RenameBot sets or clears what the org calls a bot, and nothing
// else (ADR-0119). It is authorized on the bot's own GRN, so a
// policy denying iam:bot.rename on that bot refuses it.
func (s *Server) RenameBot(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	g := botGRN(orgSlug, botSlug)
	if err := s.authorizeOn(r, orgGRN(orgSlug), g, u, org.ActionBotRename); err != nil {
		writeError(w, err)
		return
	}
	var body apigen.BotPatch
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	var name *bot.Name
	if body.Name != nil {
		n, err := bot.ParseName(*body.Name)
		if err != nil {
			writeError(w, err)
			return
		}
		name = &n
	}
	a, err := s.bots.Rename(r.Context(), g, name)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeBot(w, r, a)
}

// SetBotContact makes a bot's contact public or private
// (ADR-0321). Configuring the bot is what may change who outside its
// organization reaches it, so it is authorized as that on the bot's
// own GRN.
func (s *Server) SetBotContact(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	g := botGRN(orgSlug, botSlug)
	if err := s.authorizeOn(r, orgGRN(orgSlug), g, u, org.ActionBotConfigure); err != nil {
		writeError(w, err)
		return
	}
	var body apigen.BotContact
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	a, err := s.bots.SetContactPublic(r.Context(), g, body.Public)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeBot(w, r, a)
}

// writeBot answers a with its assignment and latest generation.
func (s *Server) writeBot(w http.ResponseWriter, r *http.Request, a *bot.Bot) {
	g := a.GRN
	assignment, err := s.assignmentOf(r.Context(), g)
	if err != nil {
		writeError(w, err)
		return
	}
	generation, err := s.bots.LatestGeneration(r.Context(), g)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, botToAPI(a, assignment, generation))
}

// assignmentsOf resolves the org's assignments in one query, keyed by
// bot GRN. A bot assigned between the two reads is absent from the
// map: the reads are not atomic, and the next request carries it.
func (s *Server) assignmentsOf(ctx context.Context, orgGRN grn.GRN) (map[string]*bot.Assignment, error) {
	assignments, err := s.bots.ListAssignmentsByOrg(ctx, orgGRN)
	if err != nil {
		return nil, err
	}
	byBot := make(map[string]*bot.Assignment, len(assignments))
	for _, a := range assignments {
		byBot[a.Bot.String()] = a
	}
	return byBot, nil
}

// assignmentOf returns the assignment holding the bot, or nil when
// none does. Assignment is a relation rather than part of the bot
// (ADR-0012), so a bot no operator holds is an ordinary answer.
func (s *Server) assignmentOf(ctx context.Context, g grn.GRN) (*bot.Assignment, error) {
	a, err := s.bots.GetAssignment(ctx, g)
	if errorx.IsKind(err, errorx.KindNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return a, nil
}

// botGRN builds the GRN of a bot owned by the org. The org
// segment scopes the identifier, so a bot of another org is not
// addressable through that org's paths.
func botGRN(orgSlug, botSlug string) grn.GRN {
	return grn.New(orgSlug, bot.ServiceType, botSlug)
}

// botToAPI renders a Bot together with the assignment holding it,
// which is nil when nothing does, and the generation garam last
// activated for it, nil before any activation. The two states stay
// separate fields: different parties report them (ADR-0012).
func botToAPI(a *bot.Bot, assignment *bot.Assignment, generation *bot.Generation) apigen.Bot {
	out := apigen.Bot{
		Grn:               a.GRN.String(),
		OrgGrn:            a.Organization.String(),
		ProvisioningState: apigen.BotProvisioningState(a.ProvisioningState),
		RuntimeState:      apigen.BotRuntimeState(a.RuntimeState),
		CreatedAt:         a.CreatedAt,
		UpdatedAt:         a.UpdatedAt,
		ProvisioningSince: a.ProvisioningSince,
		RuntimeSince:      a.RuntimeSince,
		ContactPublic:     a.ContactPublic,
	}
	if name := a.Name; name != "" {
		n := string(name)
		out.Name = &n
	}
	if generation != nil {
		g := string(*generation)
		out.Generation = &g
	}
	if assignment != nil {
		out.Assignment = &apigen.BotAssignment{
			AssigneeGrn: assignment.Assignee.String(),
			Epoch:       assignment.Epoch,
			Since:       assignment.UpdatedAt,
		}
	}
	return out
}

// The events a listing answers when the caller sets no limit, and the
// most it answers.
const ()

// ListBotEvents answers a bot's latest changes of state, newest
// first.
func (s *Server) ListBotEvents(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug, params apigen.ListBotEventsParams) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	g := botGRN(orgSlug, botSlug)
	if err := s.authorizeOn(r, orgGRN(orgSlug), g, u, org.ActionBotRead); err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, listfilter.MaxPageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	if _, err := s.bots.Get(r.Context(), g); err != nil {
		writeError(w, err)
		return
	}
	events, err := s.bots.ListEvents(r.Context(), g, p.Filter())
	if err != nil {
		writeError(w, err)
		return
	}
	events, next := listfilter.Cut(events, p, func(e bot.Event) listfilter.Cursor {
		return listfilter.At(e.At, strconv.FormatInt(e.ID, 10))
	})
	out := apigen.BotEventPage{Events: make([]apigen.BotEvent, 0, len(events)), NextPageToken: next}
	for _, e := range events {
		out.Events = append(out.Events, apigen.BotEvent{At: e.At, Kind: apigen.BotEventKind(e.Kind), State: e.State, Previous: e.Previous})
	}
	writeJSON(w, http.StatusOK, out)
}
