package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/skill"
	"github.com/garamsh/garam/lib/errorx"
)

// The routes over garam's public skills, and the text of an applied
// skill as a member reads it for a bot of their own (ADR-0431 decisions
// 4 and 6). Each takes a person's session alone.

// WithPublicSkills serves garam's public skills from catalog.
func (s *Server) WithPublicSkills(catalog *skill.Catalog) *Server {
	s.catalog = catalog
	return s
}

// errNoCatalog refuses where the deployment names no list.
var errNoCatalog = errorx.New(errorx.KindUnavailable, "public skills are not configured")

// ListPublicSkills answers the public list to any signed-in person.
func (s *Server) ListPublicSkills(w http.ResponseWriter, r *http.Request) {
	out, err := s.publicSkills(r)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) publicSkills(r *http.Request) (apigen.PublicSkillList, error) {
	var none apigen.PublicSkillList
	// No action is asked, so no scope could bound a token: a session
	// alone is taken.
	if _, err := s.currentUser(r); err != nil {
		return none, err
	}
	if s.catalog == nil {
		return none, errNoCatalog
	}
	items, asOf, err := s.catalog.Listed()
	if err != nil {
		return none, err
	}
	out := apigen.PublicSkillList{AsOf: asOf, Items: make([]apigen.PublicSkill, len(items))}
	for i, p := range items {
		out.Items[i] = apigen.PublicSkill{
			Id: p.ID, Version: p.Version, Body: p.Body, Sha256: p.SHA256, Left: p.Left,
			Name:       apigen.PublicSkillWords{Ko: p.Name.Ko, En: p.Name.En},
			Summary:    apigen.PublicSkillWords{Ko: p.Summary.Ko, En: p.Summary.En},
			Categories: append([]string{}, p.Categories...),
			Source: apigen.PublicSkillOrigin{
				Author: p.Source.Author, Repository: p.Source.Repository, Path: p.Source.Path, Commit: p.Source.Commit,
			},
			License: apigen.PublicSkillLicense{Spdx: p.License.SPDX, Text: p.License.Text},
		}
	}
	return out, nil
}

// AddPublicSkill makes a skill of a public one and applies it, from the
// list's text: the caller names it and sends none of it.
func (s *Server) AddPublicSkill(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	out, err := s.addPublicSkill(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) addPublicSkill(r *http.Request, orgSlug apigen.Org) (apigen.OrgSkill, error) {
	var none apigen.OrgSkill
	c, err := s.publicSkillAdder(r, orgSlug)
	if err != nil {
		return none, err
	}
	var body apigen.PublicSkillAddition
	if err := decodeJSON(r, &body); err != nil {
		return none, err
	}
	if !body.Language.Valid() {
		return none, errorx.New(errorx.KindInvalidArgument, "language is ko or en")
	}
	target, err := s.targetChange(r, c, &body.Target, nil)
	if err != nil {
		return none, err
	}
	if err := s.checkSkillEngines(r.Context(), c.org, target, nil); err != nil {
		return none, err
	}
	p, err := s.catalog.Addable(body.Skill)
	if err != nil {
		return none, err
	}
	if p.Version != body.Version || p.SHA256 != body.Sha256 {
		return none, skill.ErrChanged
	}
	name, summary := p.Name.En, p.Summary.En
	if body.Language == apigen.PublicSkillKorean {
		name, summary = p.Name.Ko, p.Summary.Ko
	}
	ctx, raised := s.recording(r.Context())
	id, err := s.skills.AddPublicSkill(ctx, c.org, skill.Addition{
		By: c.user.GRN.String(), Name: name, Summary: summary, Body: p.Body, Target: *target,
		Source: skill.Source{
			Skill: p.ID, Version: p.Version, SHA256: p.SHA256, Author: p.Source.Author,
			Repository: p.Source.Repository, Commit: p.Source.Commit,
			License: p.License.SPDX, LicenseText: p.License.Text,
		},
	})
	if err != nil {
		return none, err
	}
	// The page is in the policy service before it is answered, so the
	// next request can be asked about it.
	if err := s.awaitRaised(r.Context(), raised, c.org.String()); err != nil {
		return none, err
	}
	_, out, _, err := s.readSkill(r, c, id, true)
	return out, err
}

// publicSkillAdder is who may make a skill and apply one: what
// CreateOrgSkill and ApplyOrgSkill ask, the page's reading asked where
// the page goes.
func (s *Server) publicSkillAdder(r *http.Request, orgSlug apigen.Org) (*caller, error) {
	if s.skills == nil {
		return nil, errNoCatalog
	}
	c, err := s.skillMaker(r, orgSlug, s.managingActor)
	if err != nil {
		return nil, err
	}
	if err := s.authorize(r, c.org, c.user, org.ActionBotConfigure); err != nil {
		return nil, err
	}
	if err := s.authorizeSkillWrite(r, c); err != nil {
		return nil, err
	}
	under, err := s.skills.SkillsPage(r.Context(), c.org)
	if err != nil {
		return nil, err
	}
	if err := s.mayUnder(r, c, under, org.ActionDocumentRead); err != nil {
		return nil, err
	}
	// Asked last, so who may not add is told that and nothing else.
	if s.catalog == nil {
		return nil, errNoCatalog
	}
	return c, nil
}

// GetCurrentOrgSkill answers the text of a skill that is on, to a
// member who reads its page: the version in use, or the one they
// accepted.
func (s *Server) GetCurrentOrgSkill(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, skillID apigen.SkillID, params apigen.GetCurrentOrgSkillParams) {
	out, err := s.currentSkill(r, orgSlug, skillID, params.Accepted)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) currentSkill(r *http.Request, orgSlug apigen.Org, id string, accepted *int) (apigen.OrgSkillCurrent, error) {
	var none apigen.OrgSkillCurrent
	c, err := s.skillPerson(r, orgSlug)
	if err != nil {
		return none, err
	}
	if accepted != nil && *accepted < 1 {
		return none, errorx.New(errorx.KindInvalidArgument, "accepted is at least 1")
	}
	entries, err := s.skills.ReadSkills(r.Context(), c.org, id)
	if err != nil {
		return none, err
	}
	if len(entries) == 0 || entries[0].Current == nil || !entries[0].On {
		return none, skill.ErrUnknown
	}
	readable, err := s.readableSkills(r, c, entries)
	if err != nil {
		return none, err
	}
	if !readable[entries[0].ID] {
		return none, skill.ErrUnknown
	}
	latest := entries[0].Current.Number
	number := latest
	if accepted != nil {
		number = *accepted
	}
	// A version taken back is given to nobody who accepted a newer one.
	if number > latest {
		return none, skill.ErrUnknown
	}
	v, err := s.skills.SkillVersion(r.Context(), c.org, entries[0].ID, number)
	if err != nil {
		return none, err
	}
	return apigen.OrgSkillCurrent{Version: v.Number, Name: v.Name, Summary: v.Summary, Body: v.Body, Latest: latest}, nil
}
