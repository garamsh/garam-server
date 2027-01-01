package api

import (
	"net/http"

	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// keepsGuardrails refuses a change of who is in what that would take who
// makes it out from under a guardrail, unless they may lift it (ADR-0473
// decision 5). It is asked before the change is made. A deployment with
// no policy service has no guardrail. A team's move is not asked about,
// since no entity says where a team stands (ADR-0394 decision 17).
//
// The question names the writer alone, so one who is not a person
// signed in is refused: a bot's change would leave its owner and who
// asked it unasked.
func (s *Server) keepsGuardrails(
	r *http.Request, orgSlug string, by *user.User, change policyfeed.Membership,
) error {
	if !by.InPerson() {
		return errorx.New(errorx.KindPermissionDenied, "a person changes who is in what, signed in")
	}
	writer := by.GRN
	if s.policyRelay == nil {
		return nil
	}
	if s.memberships == nil {
		return errorx.New(errorx.KindInternal, "nothing reads a membership before it is changed")
	}
	moved, err := s.memberships.Proposed(r.Context(), change,
		[]policyfeed.Entity{{Type: policyfeed.UserType, ID: writer.String()}})
	if err != nil || len(moved) == 0 {
		return err
	}
	return s.policyRelay.CheckMembership(r.Context(),
		policyrelay.Write{Writer: writer, Org: orgGRN(orgSlug)}, moved)
}

// teamOf and projectOf name what a change of membership is of.
func teamOf(g grn.GRN) policyfeed.Entity {
	return policyfeed.Entity{Type: policyfeed.TeamType, ID: g.String()}
}

func projectOf(g grn.GRN) policyfeed.Entity {
	return policyfeed.Entity{Type: policyfeed.ProjectType, ID: g.String()}
}
