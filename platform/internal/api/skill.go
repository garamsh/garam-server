package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/skill"
	"github.com/garamsh/garam/lib/errorx"
)

// WithSkills serves organizations' skills from store (ADR-0429).
func (s *Server) WithSkills(store skill.Store) *Server {
	s.skills = store
	return s
}

// errSkillPerson refuses a route of an organization's skills to a
// caller that is not a person.
var errSkillPerson = errorx.New(errorx.KindPermissionDenied, "only a person manages an organization's skills")

// CreateOrgSkill makes a skill's page, which no bot is given yet.
func (s *Server) CreateOrgSkill(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	if s.skills == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "skills are not configured"))
		return
	}
	// The action is asked first, so a delegated token is refused for its
	// scope as on every route; then a bot is refused whatever it holds.
	c, err := s.coworkBotCall(r, orgSlug, org.ActionDocumentWrite)
	if err == nil && !c.user.InPerson() {
		err = errSkillPerson
	}
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.OrgSkillCreate
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	title, err := skill.Title(body.Title)
	if err != nil {
		writeError(w, err)
		return
	}
	made, err := s.skills.CreateSkill(r.Context(), c.org, c.user.GRN.String(), title)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, apigen.OrgSkill{Id: made.ID, Name: made.Name, Page: apigen.OrgSkillPageHere})
}
