package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Who a task goes to is given its page (garam ADR-0377 decision 10,
// ADR-0381): whoever may not open it is shared that page alone, which
// takes iam:document.manage on it as any share does. The policy service
// answers every question of it.

// assigneeIn is whom a write of a page's values gives it to, "" where
// it names nobody. A value that is no name is the store's to refuse.
func assigneeIn(values map[string]json.RawMessage) string {
	var who string
	if raw, ok := values[string(cowork.PropertyAssignee)]; !ok || json.Unmarshal(raw, &who) != nil {
		return ""
	}
	return who
}

// newAssignee is whom a change of the page id's values gives it to, ""
// where that is nobody or who has it already.
func (s *Server) newAssignee(r *http.Request, c *caller, id string, values map[string]json.RawMessage) (string, error) {
	to := assigneeIn(values)
	if to == "" {
		return "", nil
	}
	n, err := s.cowork.Node(r.Context(), c.org, id)
	if err != nil || n.Assignee() == to {
		return "", err
	}
	return to, nil
}

// giving runs do with whom the page has to be shared with for its task
// to go to the principal to, and again where who reaches the page
// changed since that was asked. page is the one that is given, or the
// one a new page goes under. do runs once with nobody where to is "".
func (s *Server) giving(r *http.Request, c *caller, page, to string, do func(document.Given) error) error {
	if to == "" {
		return do(document.Given{})
	}
	return s.asking(func() (document.Given, error) { return s.mayAssign(r, c, page, to) }, do)
}

// mayAssign refuses unless the caller may give the task of the page, or
// of one that goes under it, to the principal to, and answers whom the
// page is shared with for it. Every write that sets an assignee asks it,
// a revert and a take-back among them.
func (s *Server) mayAssign(r *http.Request, c *caller, page, to string) (document.Given, error) {
	if err := mayGiveTo(c, to); err != nil {
		return document.Given{}, err
	}
	return s.givenTo(r.Context(), c, page, to, document.RoleEdit)
}

// mayGiveTo refuses a bot whose token is not for messages: it gives
// nobody but itself work in place of one.
func mayGiveTo(c *caller, to string) error {
	if to == c.user.GRN.String() || c.user.OnBehalfOf.IsZero() {
		return nil
	}
	return identity.RequireScope(c.user.Scope, message.ActionSend)
}

// sharing is giving for a role of the page: edit for whoever a task
// goes to, and view for someone who is asked about it.
func (s *Server) sharing(r *http.Request, c *caller, page, to string, role document.ShareRole, do func(document.Given) error) error {
	return s.asking(func() (document.Given, error) { return s.givenTo(r.Context(), c, page, to, role) }, do)
}

// asking runs do with what ask answers, and again where who reaches the
// page changed since.
func (s *Server) asking(ask func() (document.Given, error), do func(document.Given) error) error {
	var err error
	for range grantTries {
		var given document.Given
		if given, err = ask(); err != nil {
			return err
		}
		if err = do(given); !errors.Is(err, document.ErrGrant) {
			return err
		}
	}
	return err
}

// givingBack answers, by page, with whom a page has to be shared for its
// task to go back to whom to names, as giving does for a new assignee.
func (s *Server) givingBack(r *http.Request, c *caller, to map[string]string) (map[string]document.GivenBack, error) {
	out := make(map[string]document.GivenBack, len(to))
	for page, who := range to {
		given, err := s.mayAssign(r, c, page, who)
		if err != nil {
			return nil, err
		}
		out[page] = document.GivenBack{To: who, Given: given}
	}
	return out, nil
}

// givenTo answers whom the page has to be shared with for to to hold
// role on it: to, and its owner too where to is a member's bot, since
// the policy service decides such a bot's call for both. Nobody is where
// they do already. A seat is the bot in it, and one with none in it takes
// a task and no question, its page shared with nobody (ADR-0393
// decision 8).
func (s *Server) givenTo(ctx context.Context, c *caller, page, to string, role document.ShareRole) (document.Given, error) {
	var out document.Given
	if to == c.user.GRN.String() {
		return out, nil
	}
	p, ok, err := s.cowork.Party(ctx, c.org, to)
	if err != nil {
		return out, err
	}
	if !ok {
		return out, document.ErrTaskOrg
	}
	if !p.Seat.IsZero() {
		if out = inSeat(p); out.Bot == "" && role == document.RoleView {
			return out, document.ErrTaskOrg
		}
		if out.Bot == "" || p.ID == c.user.GRN {
			return out, nil
		}
	}
	// The reach is read before anybody is asked about, and the store
	// holds to it.
	if out.Reach, err = s.cowork.Reach(ctx, c.org, page); err != nil {
		return out, err
	}
	target, action := c.org, org.ActionDocumentWrite
	if page != "" {
		target = docOf(c.org, page)
	}
	if role == document.RoleView {
		action = org.ActionDocumentRead
	}
	who := []grn.GRN{p.ID}
	if !p.Owner.IsZero() {
		who = append(who, p.Owner)
	}
	questions := make([]policydecision.Question, len(who))
	for i, g := range who {
		questions[i] = policydecision.Question{Subject: g, Action: action, Resource: target, Probe: true}
	}
	decisions, err := s.decisions.Evaluations(ctx, questions)
	if err != nil {
		return out, errorx.Wrap(err, "policy decision", errorx.KindUnavailable)
	}
	for i, g := range who {
		if !decisions[i].Allowed {
			out.Shares = append(out.Shares, document.ShareDraft{Recipient: g.String(), Role: role, PageOnly: true})
		}
	}
	if len(out.Shares) == 0 {
		return out, nil
	}
	asked := questionsOn(c, target, []string{org.ActionDocumentManage})
	asked[0].Probe = true
	manages, err := s.allowsAll(ctx, asked)
	if err != nil {
		return out, err
	}
	if !manages {
		return out, document.ErrTaskUnshared
	}
	return out, nil
}

// inSeat is the task given to the seat p names, before its page is shared
// with anybody.
func inSeat(p document.Party) document.Given {
	out := document.Given{Seat: p.Seat.String()}
	if !p.ID.IsZero() {
		out.Bot = p.ID.String()
	}
	return out
}

// ownerOf is who answers for the caller: a bot's owner, and a person
// themselves.
func (s *Server) ownerOf(r *http.Request, c *caller) (grn.GRN, error) {
	switch {
	case !isRegisteredBot(c.user):
		return c.user.GRN, nil
	case !c.user.OnBehalfOf.IsZero():
		return c.user.OnBehalfOf, nil
	}
	p, ok, err := s.cowork.Party(r.Context(), c.org, c.user.GRN.String())
	if err != nil {
		return grn.GRN{}, err
	}
	if !ok || p.Owner.IsZero() {
		return grn.GRN{}, registration.ErrBotNotFound
	}
	return p.Owner, nil
}

// managerOf is who manages a task c makes under no page: c's owner. A
// bot its organization runs has none, and whoever asked it for the task
// in the chat stands in (ADR-0434), which asked says.
func (s *Server) managerOf(r *http.Request, c *caller) (manager grn.GRN, asked bool, err error) {
	owner, err := s.ownerOf(r, c)
	if err != nil || owner.ServiceType == user.ServiceType {
		return owner, false, err
	}
	manager, err = s.askerOf(r, c)
	return manager, true, err
}

// askerOf is the one person whose chat turns the bot c holds, who is a
// member now and may make a page at the top. Who it is is read from the
// turns and never taken from the request.
func (s *Server) askerOf(r *http.Request, c *caller) (grn.GRN, error) {
	// No chat turn leaves no person to manage the page.
	none := document.ErrNoManager
	if s.cards == nil {
		return grn.GRN{}, none
	}
	senders, err := s.cards.Askers(r.Context(), c.org, c.user.GRN)
	switch {
	case err != nil:
		return grn.GRN{}, err
	case len(senders) == 0:
		return grn.GRN{}, none
	case len(senders) > 1:
		return grn.GRN{}, document.ErrManyAskers
	}
	// A suspended member is not active.
	p, ok, err := s.cowork.Party(r.Context(), c.org, senders[0])
	if err != nil {
		return grn.GRN{}, err
	}
	if !ok || p.Bot {
		return grn.GRN{}, document.ErrAsker
	}
	// The person did not make this request, so a denial is no attempt of
	// theirs. Asking as them refuses one with no permit.
	probe := r.WithContext(policydecision.AsProbe(r.Context()))
	err = s.authorize(probe, c.org, &user.User{GRN: p.ID}, org.ActionDocumentWrite)
	if errorx.KindOf(err) == errorx.KindPermissionDenied {
		return grn.GRN{}, document.ErrAsker
	}
	return p.ID, err
}

// listedFor is who a task that goes under no page is shared with, and
// nobody else: manager, as managerOf has it, as manage, since a bot
// manages nothing, and the bot and whoever it is given to as edit. A
// seat is answered as given has it.
func (s *Server) listedFor(r *http.Request, c *caller, manager grn.GRN, to string) (listed []document.ShareDraft, given document.Given, err error) {
	out := []document.ShareDraft{{Recipient: manager.String(), Role: document.RoleManage}}
	add := func(who grn.GRN) {
		for _, d := range out {
			if d.Recipient == who.String() {
				return
			}
		}
		out = append(out, document.ShareDraft{Recipient: who.String(), Role: document.RoleEdit})
	}
	add(c.user.GRN)
	if to == c.user.GRN.String() {
		return out, given, nil
	}
	p, ok, err := s.cowork.Party(r.Context(), c.org, to)
	if err != nil {
		return nil, given, err
	}
	if !ok {
		return nil, given, document.ErrTaskOrg
	}
	if !p.Seat.IsZero() {
		if given = inSeat(p); given.Bot == "" {
			return out, given, nil
		}
	}
	add(p.ID)
	if !p.Owner.IsZero() {
		add(p.Owner)
	}
	return out, given, nil
}
