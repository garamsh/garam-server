package api

import (
	"context"
	"encoding/json"
	"maps"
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

var errNoContacts = errorx.New(errorx.KindUnavailable, "contacts are not configured")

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
		return nil, contact.Caller{}, errNoContacts
	}
	u, err := s.delegatedOrSession(r)
	if err != nil {
		return nil, contact.Caller{}, err
	}
	c, err := s.reachingCaller(r, orgSlug, u, contactActions...)
	if err != nil {
		return nil, contact.Caller{}, err
	}
	return c, s.contactCaller(c), nil
}

// contactCaller is c as the contacts know it.
func (s *Server) contactCaller(c *caller) contact.Caller {
	me := contact.Caller{GRN: c.user.GRN.String(), Bot: isRegisteredBot(c.user)}
	if me.Bot {
		me.Owner = c.user.OnBehalfOf.String()
	}
	me.Ask = func(ctx context.Context, questions []contact.Question) ([]bool, error) {
		return s.answersTo(ctx, c, questions)
	}
	return me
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
	received, err := s.receiversOf(r.Context(), c, list.Teams)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.ContactList{
		Own: contactsToAPI(list.Own, there, nil), MoreOwn: list.MoreOwn,
		Teams: contactsToAPI(list.Teams, there, received), MoreTeams: list.MoreTeams,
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
	received, err := s.receiversOf(r.Context(), c, found.Contacts)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.ContactSearch{Found: contactsToAPI(found.Contacts, there, received), More: found.More})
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
	received, err := s.receiversOf(r.Context(), c, slices.Collect(maps.Values(looked.At)))
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.ContactLookup{Entries: []apigen.ContactAt{}}
	for _, id := range params.Id {
		if found, ok := looked.At[id]; ok {
			out.Entries = append(out.Entries, apigen.ContactAt{Id: id, Contact: contactToAPI(found, there, received)})
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// PutContactIntro writes the introduction of the caller themself, or of
// a bot they may change. It takes a session, so no bot writes one.
func (s *Server) PutContactIntro(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.contacts == nil {
		writeError(w, errNoContacts)
		return
	}
	c, err := s.reachingCaller(r, orgSlug, u)
	if err != nil {
		writeError(w, err)
		return
	}
	var body introBody
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	about, err := introPatch(body.About)
	if err == nil && about == nil {
		err = errorx.New(errorx.KindInvalidArgument, "about is required")
	}
	if err != nil {
		writeError(w, err)
		return
	}
	id, err := s.contacts.Introduce(r.Context(), c.org, s.contactCaller(c), body.Id, *about,
		func(action string, on grn.GRN) error { return s.authorizeOn(r, c.org, on, u, action) })
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.ContactIntro{Id: id, About: given(*about)})
}

// introBody is apigen.ContactIntro with an about that is not there told
// from one that is null.
type introBody struct {
	Id    string          `json:"id"`
	About json.RawMessage `json:"about"`
}

// introPatch reads an introduction to write: nil where the body has
// none, and empty where it is to be taken away.
func introPatch(raw json.RawMessage) (*string, error) {
	written, err := textPatch(raw, "about")
	if err != nil || written == nil || string(raw) == "null" {
		return written, err
	}
	line, err := contact.CheckIntro(*written)
	return &line, err
}

// textPatch reads a member that may be null: nil where the body has
// none, and empty where it is null.
func textPatch(raw json.RawMessage, member string) (*string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var named *string
	if err := json.Unmarshal(raw, &named); err != nil {
		return nil, errorx.New(errorx.KindInvalidArgument, member+" is text or null")
	}
	if named == nil {
		return new(string), nil
	}
	return named, nil
}

// SendSeatMail stores mail for the bot in a seat. A seat whose bot the
// caller may not write to is answered as one that is not there
// (ADR-0409 decision 3).
func (s *Server) SendSeatMail(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, seat apigen.SeatSlug) {
	address := contact.SeatGRN(orgGRN(orgSlug), seat)
	m, err := s.mailBot(r, orgSlug, func(ctx context.Context) (grn.GRN, error) { return s.registrations.InSeat(ctx, address) })
	if errorx.IsKind(err, errorx.KindNotFound) {
		err = errorx.New(errorx.KindNotFound, "seat not found")
	}
	if err != nil {
		writeError(w, err)
		return
	}
	bot := m.Bot.String()
	writeJSON(w, http.StatusCreated, apigen.SeatMail{
		Id: m.ID, Seat: address.String(), Bot: &bot, Body: m.Body, CreatedAt: m.CreatedAt,
	})
}

// mailBot stores the request's body as mail for the bot find answers,
// which is looked for once the caller is known, from a member
// who may read that bot or from another bot that may read it and
// message it (ADR-0388). One the caller may not is answered as one that
// is not there, and a bot's token need carry the sending alone
// (ADR-0409 decision 3).
func (s *Server) mailBot(r *http.Request, orgSlug apigen.Org, find func(context.Context) (grn.GRN, error)) (registration.Mail, error) {
	if s.registrations == nil {
		return registration.Mail{}, errorx.New(errorx.KindUnavailable, "registered bots are not configured")
	}
	u, err := s.delegatedOrSession(r)
	if err != nil {
		return registration.Mail{}, err
	}
	c, err := s.reachingCaller(r, orgSlug, u, message.ActionSend)
	if err != nil {
		return registration.Mail{}, err
	}
	target, err := find(r.Context())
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
// error as evaluate does. Where a bot acts, one the service refuses is
// an error and no denial: it may not have heard of the bot yet.
func (s *Server) together(ctx context.Context, asked []policydecision.Question) ([]policydecision.Decision, error) {
	decisions, err := s.decisions.Evaluations(ctx, asked)
	if err != nil {
		return nil, s.issuer.Undecided(ctx, asked[0], err)
	}
	if i := slices.IndexFunc(decisions, func(d policydecision.Decision) bool { return d.ActorRefused }); i >= 0 {
		return nil, s.issuer.Undecided(ctx, asked[i], policydecision.ErrActorNotSubjects)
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

// receiversOf answers who would receive what c sent each team among
// found that takes its mail.
func (s *Server) receiversOf(ctx context.Context, c *caller, found []contact.Contact) (map[string]*apigen.ContactName, error) {
	var teams []string
	for _, f := range found {
		if f.Kind == contact.Team && len(f.Accepts) > 0 {
			teams = append(teams, f.ID)
		}
	}
	return s.receivers(ctx, c, teams)
}

func contactsToAPI(found []contact.Contact, there map[string]apigen.PresenceState, received map[string]*apigen.ContactName) []apigen.Contact {
	out := make([]apigen.Contact, len(found))
	for i, c := range found {
		out[i] = contactToAPI(c, there, received)
	}
	return out
}

func contactToAPI(c contact.Contact, there map[string]apigen.PresenceState, received map[string]*apigen.ContactName) apigen.Contact {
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
		if c.AboutByMember {
			by = apigen.ContactAboutBySelf
		}
		out.About, out.AboutBy = &c.About, &by
	}
	if c.Kind == contact.Team {
		out.Path, out.ReceivedBy = &c.Path, received[c.ID]
	}
	if c.Vacant() {
		vacant := true
		out.Vacant = &vacant
	} else if c.InSeat() {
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
