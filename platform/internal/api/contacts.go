package api

import (
	"context"
	"net/http"
	"slices"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/audit"
	"github.com/garamsh/garam-server/platform/internal/contact"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/presence"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// contactActions are what a bot's token carries to read contacts. One
// more, iam:presence.read, it may be without (ADR-0394 decision 4).
var contactActions = []string{
	org.ActionOrgMemberList, org.ActionBotRead, org.ActionGroupRead, org.ActionGroupMemberList, message.ActionSend,
}

// WithContacts sets the service that answers the contacts, and the
// limiter of each caller's searches. A server without them answers
// those routes unavailable.
func (s *Server) WithContacts(contacts *contact.Service, searches *operator.Limiter) *Server {
	s.contacts, s.contactSearches = contacts, searches
	return s
}

// contactCall is who reads contacts: a member by their session, or a
// bot of the organization by its delegated token, asked together with
// who it answers to.
func (s *Server) contactCall(r *http.Request, orgSlug apigen.Org) (*caller, contact.Caller, error) {
	if s.contacts == nil {
		return nil, contact.Caller{}, errorx.New(errorx.KindUnavailable, "contacts are not configured")
	}
	u, err := s.delegatedOrSession(r)
	if err != nil {
		return nil, contact.Caller{}, err
	}
	c, err := s.reachingCaller(r, orgSlug, u, contactActions...)
	if err != nil {
		return nil, contact.Caller{}, err
	}
	me := contact.Caller{GRN: u.GRN.String(), Bot: isRegisteredBot(u)}
	if me.Bot {
		me.Owner = u.OnBehalfOf.String()
	}
	me.Ask = func(ctx context.Context, questions []contact.Question) ([]bool, error) {
		return s.answersTo(ctx, c, questions)
	}
	return c, me, nil
}

// reachingCaller resolves u in the organization and holds a bot's token
// to actions. What the policy service says of whoever is reached is
// asked after it.
func (s *Server) reachingCaller(r *http.Request, orgSlug apigen.Org, u *user.User, actions ...string) (*caller, error) {
	if u.Errand != nil {
		// An errand is for its pages and nothing else of the
		// organization.
		return nil, identity.ErrInsufficientScope
	}
	c, err := s.callerIn(r, orgGRN(orgSlug), u)
	if err != nil {
		return nil, err
	}
	if !u.OnBehalfOf.IsZero() {
		for _, action := range actions {
			if err := identity.RequireScope(u.Scope, action); err != nil {
				return nil, err
			}
		}
	}
	return c, nil
}

// answersTo asks questions for c as probes, in as many calls as they
// take. One about an action a bot's token does not carry is refused
// without being asked.
func (s *Server) answersTo(ctx context.Context, c *caller, questions []contact.Question) ([]bool, error) {
	answers := make([]bool, len(questions))
	var asked []policydecision.Question
	var at []int
	for i, on := range questions {
		if !c.user.OnBehalfOf.IsZero() && !slices.Contains(c.user.Scope, on.Action) {
			continue
		}
		target, err := grn.Parse(on.On)
		if err != nil {
			continue
		}
		q := partiesOf(c.user)
		q.Action, q.Resource, q.Probe = on.Action, askedOn(target), true
		asked, at = append(asked, q), append(at, i)
	}
	for from := 0; from < len(asked); from += evaluationsPerCall {
		chunk := asked[from:min(from+evaluationsPerCall, len(asked))]
		decisions, err := s.together(ctx, chunk)
		if err != nil {
			return nil, err
		}
		for i := range chunk {
			answers[at[from+i]] = decisions[i].Allowed
		}
	}
	return answers, nil
}

// ListContacts answers what is near where the caller stands.
func (s *Server) ListContacts(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListContactsParams) {
	c, me, err := s.contactCall(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	working, err := knowsWorking(params.PresenceStates)
	if err != nil {
		writeError(w, err)
		return
	}
	list, err := s.contacts.List(r.Context(), c.org, me)
	if err != nil {
		writeError(w, err)
		return
	}
	there, err := s.whoIsThere(r.Context(), c.org, list.Presence, working)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.ContactList{
		Own: contactsToAPI(list.Own, there), MoreOwn: list.MoreOwn,
		Teams: contactsToAPI(list.Teams, there), MoreTeams: list.MoreTeams,
	})
}

// SearchContacts finds who fits what is looked for.
func (s *Server) SearchContacts(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.SearchContactsParams) {
	c, me, err := s.contactCall(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	working, err := knowsWorking(params.PresenceStates)
	if err != nil {
		writeError(w, err)
		return
	}
	search := contact.Search{}
	if params.Q != nil {
		search.Wordings = *params.Q
	}
	if params.Kind != nil {
		if search.Kind, err = contact.ParseKind(string(*params.Kind)); err != nil {
			writeError(w, err)
			return
		}
	}
	if params.Team != nil {
		if search.Team = *params.Team; search.Team == "" {
			writeError(w, contact.ErrTeamNotFound)
			return
		}
	}
	if params.Limit != nil {
		if search.Limit = *params.Limit; search.Limit == 0 {
			writeError(w, contact.ErrLimit)
			return
		}
	}
	if err := s.contactSearches.Check(me.GRN); err != nil {
		writeError(w, err)
		return
	}
	found, err := s.contacts.Search(r.Context(), c.org, me, search)
	if err != nil {
		writeError(w, err)
		return
	}
	there, err := s.whoIsThere(r.Context(), c.org, found.Presence, working)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.ContactSearch{Found: contactsToAPI(found.Contacts, there), More: found.More})
}

// LookupContacts answers the contacts at the addresses given.
func (s *Server) LookupContacts(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.LookupContactsParams) {
	c, me, err := s.contactCall(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	working, err := knowsWorking(params.PresenceStates)
	if err != nil {
		writeError(w, err)
		return
	}
	looked, err := s.contacts.Lookup(r.Context(), c.org, me, params.Id)
	if err != nil {
		writeError(w, err)
		return
	}
	there, err := s.whoIsThere(r.Context(), c.org, looked.Presence, working)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.ContactLookup{Entries: []apigen.ContactAt{}}
	for _, id := range params.Id {
		if found, ok := looked.At[id]; ok {
			out.Entries = append(out.Entries, apigen.ContactAt{Id: id, Contact: contactToAPI(found, there)})
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// SendSeatMail stores mail for the bot in a seat. A seat whose bot the
// caller may not write to is answered as one that is not there
// (ADR-0409 decision 3).
func (s *Server) SendSeatMail(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, seat apigen.SeatSlug) {
	target := contact.BotIn(orgGRN(orgSlug), seat)
	m, err := s.mailBot(r, orgSlug, target)
	if errorx.IsKind(err, errorx.KindNotFound) {
		err = errorx.New(errorx.KindNotFound, "seat not found")
	}
	if err != nil {
		writeError(w, err)
		return
	}
	bot := m.Bot.String()
	writeJSON(w, http.StatusCreated, apigen.SeatMail{
		Id: m.ID, Seat: contact.SeatOf(m.Bot).String(), Bot: &bot, Body: m.Body, CreatedAt: m.CreatedAt,
	})
}

// mailBot stores the request's body as mail for target, from a member
// who may read that bot or from another bot that may read it and
// message it (ADR-0388). One the caller may not is answered as one that
// is not there, and a bot's token need carry the sending alone
// (ADR-0409 decision 3).
func (s *Server) mailBot(r *http.Request, orgSlug apigen.Org, target grn.GRN) (registration.Mail, error) {
	if s.registrations == nil {
		return registration.Mail{}, errorx.New(errorx.KindUnavailable, "registered bots are not configured")
	}
	u, err := s.delegatedOrSession(r)
	if err != nil {
		return registration.Mail{}, err
	}
	if err := target.Validate(); err != nil {
		return registration.Mail{}, err
	}
	c, err := s.reachingCaller(r, orgSlug, u, message.ActionSend)
	if err != nil {
		return registration.Mail{}, err
	}
	actions := []string{org.ActionBotRead}
	if isRegisteredBot(u) {
		actions = append(actions, message.ActionSend)
	}
	allowed, err := s.allowsEach(r.Context(), c, target, actions)
	if err != nil {
		return registration.Mail{}, err
	}
	if !allowed {
		return registration.Mail{}, registration.ErrBotNotFound
	}
	if u.GRN == target {
		return registration.Mail{}, registration.ErrOwnMail
	}
	var req apigen.BotMailBody
	if err := decodeJSON(r, &req); err != nil {
		return registration.Mail{}, err
	}
	if err := registration.ValidateBody(req.Body); err != nil {
		return registration.Mail{}, err
	}
	return s.registrations.Send(audit.OnBehalfOf(r.Context(), u.OnBehalfOf), target, u.GRN, req.Body)
}

// allowsEach asks whether c may do each of actions on target, in one
// call, so that how long a refusal takes does not say which of them it
// is of.
func (s *Server) allowsEach(ctx context.Context, c *caller, target grn.GRN, actions []string) (bool, error) {
	asked := make([]policydecision.Question, len(actions))
	for i, action := range actions {
		asked[i] = partiesOf(c.user)
		asked[i].Action, asked[i].Resource = action, askedOn(target)
		asked[i].WithoutPermits = actionRules[action].withoutPermits
	}
	decisions, err := s.together(ctx, asked)
	if err != nil {
		return false, err
	}
	return !slices.ContainsFunc(decisions, func(d policydecision.Decision) bool { return !d.Allowed }), nil
}

// together asks one caller's questions in one call, and answers an
// error as evaluate does. A batch denies a question the service would
// not take and does not say why, so where a bot acts one of those is
// asked alone: the service may not have heard of the bot yet, which is
// no answer about what was asked.
func (s *Server) together(ctx context.Context, asked []policydecision.Question) ([]policydecision.Decision, error) {
	decisions, err := s.decisions.Evaluations(ctx, asked)
	if err != nil {
		return nil, s.issuer.Undecided(ctx, asked[0], err)
	}
	refused := slices.IndexFunc(decisions, func(d policydecision.Decision) bool {
		for reason := range d.Reasons {
			if reason.PolicyID == "" && reason.Error != "" {
				return true
			}
		}
		return false
	})
	if refused < 0 || asked[refused].Actor.IsZero() {
		return decisions, nil
	}
	if _, err := s.decisions.Evaluate(ctx, asked[refused]); err != nil {
		return nil, s.issuer.Undecided(ctx, asked[refused], err)
	}
	return decisions, nil
}

// memberNamed reads who is to be a member of a team or a project, which
// a seat's address is not.
func memberNamed(s string) (grn.GRN, error) {
	g, err := grn.Parse(s)
	if err != nil {
		return grn.GRN{}, err
	}
	if contact.IsSeat(g) {
		return grn.GRN{}, contact.ErrSeat
	}
	return g, nil
}

// knowsWorking says whether the caller knows the status of a bot at
// work, which it names beside those every client knows (ADR-0398).
func knowsWorking(states *apigen.PresenceStates) (bool, error) {
	if states == nil {
		return false, nil
	}
	for _, state := range *states {
		if state != string(apigen.PresenceStateWorking) {
			return false, errorx.New(errorx.KindInvalidArgument, "states names working alone")
		}
	}
	return len(*states) > 0, nil
}

// whoIsThere answers the status of the organization's members and bots
// by their own GRN, and none where the caller may not be told.
func (s *Server) whoIsThere(ctx context.Context, orgGRN grn.GRN, told, working bool) (map[string]apigen.PresenceState, error) {
	if !told || s.presences == nil {
		return nil, nil
	}
	entries, err := s.presences.Entries(ctx, orgGRN, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	there := make(map[string]apigen.PresenceState, len(entries))
	for _, e := range entries {
		status := e.Status
		if status == presence.AtWork && !working {
			status = presence.Online
		}
		there[e.Who] = apigen.PresenceState(status)
	}
	return there, nil
}

func contactsToAPI(found []contact.Contact, there map[string]apigen.PresenceState) []apigen.Contact {
	out := make([]apigen.Contact, len(found))
	for i, c := range found {
		out[i] = contactToAPI(c, there)
	}
	return out
}

func contactToAPI(c contact.Contact, there map[string]apigen.PresenceState) apigen.Contact {
	out := apigen.Contact{
		Id: c.ID, Kind: apigen.ContactKind(c.Kind), Name: given(c.Name),
		Teams: make([]apigen.ContactGroup, len(c.Teams)), Accepts: make([]apigen.ContactAccepts, len(c.Accepts)),
	}
	for i, t := range c.Teams {
		out.Teams[i] = apigen.ContactGroup{Id: t.ID, Name: t.Name, Path: t.Path}
	}
	for i, a := range c.Accepts {
		out.Accepts[i] = apigen.ContactAccepts(a)
	}
	if c.About != "" {
		by := apigen.ContactAboutByOrganization
		out.About, out.AboutBy = &c.About, &by
	}
	if c.Kind == contact.Team {
		out.Path = &c.Path
	}
	if c.ID != c.GRN {
		out.FilledBy = &apigen.ContactName{Id: c.GRN, Name: given(c.Name)}
	}
	if c.AnswersFor {
		out.AnswersFor = &apigen.ContactName{Id: c.Owner, Name: given(c.OwnerName)}
	}
	if status, ok := there[c.GRN]; ok {
		out.Presence = &status
	}
	if c.Match != "" {
		match := apigen.ContactMatch(c.Match)
		out.Match = &match
	}
	if c.Alike {
		out.Alike = &c.Alike
	}
	return out
}

// given is text that is there, and nil where it is empty.
func given(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}
