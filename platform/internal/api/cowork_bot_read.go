package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam/lib/errorx"
)

// maxBotReadCheckBot bounds the bot a read check names, as the
// specification declares.
const maxBotReadCheckBot = 253

// CheckCoworkBotRead answers whether a bot may be handed one of the
// organization's nodes to read, before the desktop hands it over
// (ADR-0319). A bot the organization declares or holds an active
// registration of is put to the policy service as the principal of
// iam:document.read on the organization; a personal bot acting for the
// caller, named by no bot, reads what the caller may, which the caller
// has already shown. A node in the trash or a memory drawer is denied
// to any bot. The answer is allow or deny and never the reason.
func (s *Server) CheckCoworkBotRead(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.coworkOn(r, orgSlug, org.ActionDocumentRead, id, s.delegatedOrSession)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkBotReadCheckRequest
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if body.Bot != nil && !c.user.OnBehalfOf.IsZero() && registration.NewBotGRN(c.org, *body.Bot) != c.user.GRN {
		// A token asks about the bot it names and no other, and the
		// answer does not say whether another exists (ADR-0374
		// decision 2).
		writeError(w, errorx.New(errorx.KindPermissionDenied, "the token is another bot's"))
		return
	}
	if body.Bot != nil && (*body.Bot == "" || len(*body.Bot) > maxBotReadCheckBot) {
		writeError(w, errorx.New(errorx.KindInvalidArgument, "a bot read check names a bot of 1 to 253 bytes or none"))
		return
	}
	n, err := s.cowork.Node(r.Context(), c.org, id)
	if err != nil {
		writeError(w, err)
		return
	}
	allowed := true
	if body.Bot != nil {
		if allowed, err = s.botMayRead(r, orgSlug, c, id, *body.Bot); err != nil {
			writeError(w, err)
			return
		}
	}
	if n.TrashedAt != nil {
		allowed = false
	}
	decision := apigen.CoworkBotReadCheckAnswerDecisionDeny
	if allowed {
		decision = apigen.CoworkBotReadCheckAnswerDecisionAllow
	}
	writeJSON(w, http.StatusOK, apigen.CoworkBotReadCheckAnswer{Decision: decision})
}

// botMayRead asks the organization's policy whether the bot named by
// id reads the page. A bot the organization holds
// nothing of is not found (ADR-0259).
func (s *Server) botMayRead(r *http.Request, orgSlug apigen.Org, c *caller, page, id string) (bool, error) {
	if s.availability == nil {
		return false, errorx.New(errorx.KindUnavailable, "bot read checks are not configured")
	}
	self, err := s.checkedBot(r.Context(), orgSlug, id)
	if err != nil {
		return false, err
	}
	q := policydecision.Question{Subject: self, Action: org.ActionDocumentRead, Resource: docOf(c.org, page), Probe: true}
	switch {
	case !c.user.OnBehalfOf.IsZero():
		// The desktop asks with the bot's delegated token: the owner
		// it speaks for and the bot must both be allowed (ADR-0374
		// decision 4).
		q.Subject, q.Actor = c.user.OnBehalfOf, self
	case !c.user.Owner.IsZero() && c.user.GRN == self:
		// So it is of a personal bot that asks about itself.
		q.Subject, q.Actor = c.user.Owner, self
	}
	decisions, err := s.decisions.Evaluations(r.Context(), []policydecision.Question{q})
	if err != nil {
		return false, errorx.Wrap(err, "policy decision", errorx.KindUnavailable)
	}
	return decisions[0].Allowed, nil
}
