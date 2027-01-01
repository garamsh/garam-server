package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/skill"
	"github.com/garamsh/garam-server/platform/internal/user"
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
	c, err := s.skillMaker(r, orgSlug, s.actor)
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
	ctx, raised := s.recording(r.Context())
	made, err := s.skills.CreateSkill(ctx, c.org, c.user.GRN.String(), title)
	if err != nil {
		writeError(w, err)
		return
	}
	// The page is in the policy service before it is answered, so the
	// next request can be asked about it.
	if err := s.awaitRaised(r.Context(), raised, c.org.String()); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, apigen.OrgSkill{Id: made.ID, Name: made.Name, Page: apigen.OrgSkillPageHere})
}

// skillMaker is who may make a skill, as who reads them: writing is asked where its page
// goes, on the skills' page, or on the organization where the first
// skill is still to make it.
func (s *Server) skillMaker(r *http.Request, orgSlug apigen.Org, who func(*http.Request) (*user.User, error)) (*caller, error) {
	c, err := s.coworkIn(r, orgSlug, who)
	if err != nil {
		return nil, err
	}
	under, err := s.skills.SkillsPage(r.Context(), c.org)
	if err != nil {
		return nil, err
	}
	// The action is asked first, so a delegated token is refused for its
	// scope as on every route; then a bot is refused whatever it holds.
	if err := s.mayUnder(r, c, under, org.ActionDocumentWrite); err != nil {
		return nil, err
	}
	if !c.user.InPerson() {
		return nil, errSkillPerson
	}
	return c, nil
}
