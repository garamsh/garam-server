package api

import (
	"net/http"
	"slices"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/skill"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The routes over what an organization applies of its skills (ADR-0429).
// Applying, changing, deleting and reading a version ask
// iam:bot.configure on the organization; what a page says now asks
// iam:document.read on the page, and is shaped in one place
// (skillView).

// skillPageSize is the most skills one page of the list holds.
const skillPageSize = 100

// skillPerson is a person of the organization who calls a route of its
// skills.
func (s *Server) skillPerson(r *http.Request, orgSlug apigen.Org) (*caller, error) {
	if s.skills == nil {
		return nil, errorx.New(errorx.KindUnavailable, "skills are not configured")
	}
	c, err := s.coworkIn(r, orgSlug, s.actor)
	if err != nil {
		return nil, err
	}
	// A delegated token is refused for its scope as on every route, and
	// then anything that is not a person.
	if err := requireScope(c.user, org.ActionDocumentRead); err != nil {
		return nil, err
	}
	if !c.user.InPerson() {
		return nil, errSkillPerson
	}
	return c, nil
}

// skillManager is a person who may apply the organization's skills, as
// who reads them.
func (s *Server) skillManager(r *http.Request, orgSlug apigen.Org, who func(*http.Request) (*user.User, error)) (*caller, error) {
	if s.skills == nil {
		return nil, errorx.New(errorx.KindUnavailable, "skills are not configured")
	}
	c, err := s.coworkIn(r, orgSlug, who)
	if err != nil {
		return nil, err
	}
	// The action is asked first, so a delegated token is refused for its
	// scope as on every route; then a bot is refused whatever it holds.
	if err := s.authorize(r, c.org, c.user, org.ActionBotConfigure); err != nil {
		return nil, err
	}
	if !c.user.InPerson() {
		return nil, errSkillPerson
	}
	return c, nil
}

// authorizeSkillWrite is what a skill's text or its switch takes beside
// skillManager: bots follow the text, so it asks the evidence of the
// administrator's role (ADR-0473 decision 4).
func (s *Server) authorizeSkillWrite(r *http.Request, c *caller) error {
	return s.authorizeByRole(r, c.org, c.user, roleHeldBy[org.RoleAdmin])
}

// mayApply asks what skillManager and authorizeSkillWrite do, to say it
// and not to refuse.
func (s *Server) mayApply(r *http.Request, c *caller) (bool, error) {
	probe := r.WithContext(policydecision.AsProbe(r.Context()))
	may, err := s.allows(probe, c, c.org, org.ActionBotConfigure)
	if err != nil || !may {
		return false, err
	}
	err = s.authorizeSkillWrite(probe, c)
	if errorx.IsKind(err, errorx.KindPermissionDenied) {
		return false, nil
	}
	return err == nil, err
}

// readableSkills answers which of the pages of entries the caller
// reads, by the ID of the skill. A page no member reads is none's.
func (s *Server) readableSkills(r *http.Request, c *caller, entries []skill.Entry) (map[string]bool, error) {
	pages := make([]grn.GRN, 0, len(entries))
	for _, e := range entries {
		if e.Page != nil {
			pages = append(pages, docOf(c.org, e.ID))
		}
	}
	set, err := readableSet(s, r, c, org.ActionDocumentRead, pages)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(set))
	for page := range set {
		out[page.Identifier] = true
	}
	return out, nil
}

// skillPlaces is what the caller sees of the places of a skill: the
// organization's teams, and those of its bots that were asked about.
type skillPlaces struct{ there, readable map[string]bool }

// skillPlaces reads what the caller sees of the teams, and of bots.
func (s *Server) skillPlaces(r *http.Request, c *caller, bots []string) (skillPlaces, error) {
	groups, err := s.orgs.ListGroups(r.Context(), c.org, listfilter.Filter{})
	if err != nil {
		return skillPlaces{}, err
	}
	t := skillPlaces{there: make(map[string]bool, len(groups)), readable: map[string]bool{}}
	teams := make([]grn.GRN, len(groups))
	for i, g := range groups {
		teams[i], t.there[g.GRN.String()] = g.GRN, true
	}
	named := make([]grn.GRN, 0, len(bots))
	for _, bot := range bots {
		// What is no GRN names nothing the caller reads.
		if g, err := grn.Parse(bot); err == nil && g.ServiceType == registration.ServiceType && g.Organization == c.org.Identifier {
			named = append(named, g)
		}
	}
	for action, on := range map[string][]grn.GRN{org.ActionGroupRead: teams, org.ActionBotRead: named} {
		readable, err := readableSet(s, r, c, action, on)
		if err != nil {
			return skillPlaces{}, err
		}
		for g := range readable {
			t.readable[g.String()] = true
		}
	}
	return t, nil
}

// botsOf answers the bots the targets of entries name.
func botsOf(entries ...skill.Entry) []string {
	var out []string
	for _, e := range entries {
		out = append(out, e.Target.Bots...)
	}
	return out
}

// view answers a target as the caller sees it: a team deleted is left
// out, and a team or a bot they may not read is said only to be there.
func (t skillPlaces) view(target skill.Target) *apigen.OrgSkillTarget {
	yes := true
	if target.All {
		return &apigen.OrgSkillTarget{All: &yes}
	}
	teams, bots := []string{}, []string{}
	out := &apigen.OrgSkillTarget{Teams: &teams, Bots: &bots}
	for _, team := range target.Teams {
		switch {
		case !t.there[team]:
		case t.readable[team]:
			teams = append(teams, team)
		default:
			out.Others = &yes
		}
	}
	for _, bot := range target.Bots {
		if t.readable[bot] {
			bots = append(bots, bot)
		} else {
			out.Others = &yes
		}
	}
	return out
}

// targetChange reads the target of a body, which says every bot, or
// teams and bots, and not both. held are the bots the skill names now.
// It answers nil where the body holds none.
func (s *Server) targetChange(r *http.Request, c *caller, body *apigen.OrgSkillTarget, held []string) (*skill.TargetChange, error) {
	if body == nil {
		return nil, nil
	}
	listed := body.Teams != nil || body.Bots != nil
	switch {
	case body.All != nil && !listed && *body.All:
		return &skill.TargetChange{All: true}, nil
	case body.All == nil && listed:
		var teams, bots []string
		if body.Teams != nil {
			teams = *body.Teams
		}
		if body.Bots != nil {
			bots = *body.Bots
		}
		places, err := s.skillPlaces(r, c, slices.Concat(bots, held))
		if err != nil {
			return nil, err
		}
		return &skill.TargetChange{Teams: teams, Bots: bots, Readable: places.readable}, nil
	}
	return nil, skill.ErrTarget
}

// skillView answers a skill as a caller sees it. What the page says now,
// that it changed, when and by whom is told only to who reads the page;
// otherwise the name and the first paragraph are those of the version in
// use.
func skillView(e skill.Entry, readable bool, teams skillPlaces) apigen.OrgSkill {
	out := apigen.OrgSkill{Id: e.ID, Page: apigen.OrgSkillPageHere}
	switch e.Place {
	case skill.PageTrashed:
		out.Page = apigen.OrgSkillPageTrash
	case skill.PageGone:
		out.Page = apigen.OrgSkillPageGone
	}
	if v := e.Current; v != nil {
		out.Name, out.Summary, out.On, out.Version = v.Name, v.Summary, e.On, &v.Number
		out.Target = teams.view(e.Target)
		out.Source = sourceView(v.Source)
	} else if readable && e.Page != nil {
		out.Name, out.Summary = e.Page.Text.Name, e.Page.Text.Summary
	}
	if readable && e.Page != nil && e.Current != nil {
		changed := e.Changed()
		out.Changed = &changed
		if changed {
			out.ChangedAt, out.ChangedBy = &e.Page.ChangedAt, &e.Page.Editor
		}
	}
	return out
}

// sourceView answers the public skill a version is from, nil where it
// is from none.
func sourceView(s *skill.Source) *apigen.OrgSkillSource {
	if s == nil {
		return nil
	}
	return &apigen.OrgSkillSource{
		Skill: s.Skill, Version: s.Version, Sha256: s.SHA256, Author: s.Author,
		Repository: s.Repository, Commit: s.Commit, License: s.License, LicenseText: &s.LicenseText,
	}
}

// ListOrgSkills lists the organization's skills, the page made first
// first.
func (s *Server) ListOrgSkills(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListOrgSkillsParams) {
	out, err := s.listSkills(r, orgSlug, params)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) listSkills(r *http.Request, orgSlug apigen.Org, params apigen.ListOrgSkillsParams) (apigen.OrgSkillList, error) {
	var none apigen.OrgSkillList
	c, err := s.skillPerson(r, orgSlug)
	if err != nil {
		return none, err
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, skillPageSize)
	if err != nil {
		return none, err
	}
	mayApply, err := s.mayApply(r, c)
	if err != nil {
		return none, err
	}
	refs, err := s.skills.SkillRefs(r.Context(), c.org)
	if err != nil {
		return none, err
	}
	refs, err = skillsAfter(refs, p.After, mayApply)
	if err != nil {
		return none, err
	}
	refs, next := listfilter.Cut(refs, p, func(ref skill.Ref) listfilter.Cursor { return listfilter.At(ref.Made, ref.ID) })
	ids := make([]string, len(refs))
	for i, ref := range refs {
		ids[i] = ref.ID
	}
	entries, err := s.skills.ReadSkills(r.Context(), c.org, ids...)
	if err != nil {
		return none, err
	}
	readable, err := s.readableSkills(r, c, entries)
	if err != nil {
		return none, err
	}
	teams, err := s.skillPlaces(r, c, botsOf(entries...))
	if err != nil {
		return none, err
	}
	out := apigen.OrgSkillList{MayApply: mayApply, NextPageToken: next, Items: []apigen.OrgSkill{}}
	for _, e := range entries {
		if readable[e.ID] || mayApply && e.Current != nil {
			one := skillView(e, readable[e.ID], teams)
			// A list carries no licence in full.
			if one.Source != nil {
				one.Source.LicenseText = nil
			}
			out.Items = append(out.Items, one)
		}
	}
	home, err := s.skills.SkillsPage(r.Context(), c.org)
	if err != nil || home == "" {
		return out, err
	}
	reads, err := s.allows(r.WithContext(policydecision.AsProbe(r.Context())), c, docOf(c.org, home), org.ActionDocumentRead)
	if reads {
		out.Home = &home
	}
	return out, err
}

// skillsAfter answers the skills the list holds past after: those under
// the skills' page, and every applied one for who may apply them.
func skillsAfter(refs []skill.Ref, after listfilter.Cursor, mayApply bool) ([]skill.Ref, error) {
	out := []skill.Ref{}
	for _, ref := range refs {
		if !ref.Listed && !(mayApply && ref.Applied) {
			continue
		}
		if !after.IsZero() {
			made, err := after.Time()
			if err != nil {
				return nil, err
			}
			if ref.Made.Before(made) || ref.Made.Equal(made) && ref.ID <= after.ID {
				continue
			}
		}
		out = append(out, ref)
	}
	return out, nil
}

// readSkill answers one skill as the caller sees it, ErrUnknown where
// it is not theirs to see: who neither reads its page nor may apply it,
// and who does not read the page of one never applied.
func (s *Server) readSkill(r *http.Request, c *caller, id string, mayApply bool) (skill.Entry, apigen.OrgSkill, bool, error) {
	var none apigen.OrgSkill
	entries, err := s.skills.ReadSkills(r.Context(), c.org, id)
	if err != nil {
		return skill.Entry{}, none, false, err
	}
	if len(entries) == 0 {
		return skill.Entry{}, none, false, skill.ErrUnknown
	}
	e := entries[0]
	readable, err := s.readableSkills(r, c, entries)
	if err != nil {
		return skill.Entry{}, none, false, err
	}
	if !readable[e.ID] && !(mayApply && e.Current != nil) {
		return skill.Entry{}, none, false, skill.ErrUnknown
	}
	teams, err := s.skillPlaces(r, c, botsOf(e))
	if err != nil {
		return skill.Entry{}, none, false, err
	}
	return e, skillView(e, readable[e.ID], teams), readable[e.ID], nil
}

// GetOrgSkill answers one skill, with what applying it now would give
// the bots.
func (s *Server) GetOrgSkill(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, skillID apigen.SkillID) {
	out, err := s.getSkill(r, orgSlug, skillID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) getSkill(r *http.Request, orgSlug apigen.Org, id string) (apigen.OrgSkill, error) {
	var none apigen.OrgSkill
	c, err := s.skillPerson(r, orgSlug)
	if err != nil {
		return none, err
	}
	mayApply, err := s.mayApply(r, c)
	if err != nil {
		return none, err
	}
	e, out, readable, err := s.readSkill(r, c, id, mayApply)
	if err != nil {
		return none, err
	}
	if readable {
		text := e.Page.Text
		out.Draft = &apigen.OrgSkillDraft{
			Name: text.Name, Summary: text.Summary, Body: text.Body, Left: text.Left, PageVersion: e.Page.Version,
		}
	}
	if mayApply {
		versions, err := s.skills.SkillVersions(r.Context(), c.org, e.ID)
		if err != nil {
			return none, err
		}
		applied := make([]apigen.OrgSkillApplied, len(versions))
		for i, v := range versions {
			applied[i] = apigen.OrgSkillApplied{Version: v.Number, AppliedBy: v.By, AppliedAt: v.At}
		}
		out.Versions = &applied
	}
	return out, nil
}

// ApplyOrgSkill copies the page's text into a new version.
func (s *Server) ApplyOrgSkill(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, skillID apigen.SkillID) {
	out, err := s.applySkill(r, orgSlug, skillID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) applySkill(r *http.Request, orgSlug apigen.Org, id string) (apigen.OrgSkill, error) {
	var none apigen.OrgSkill
	c, err := s.skillManager(r, orgSlug, s.managingActor)
	if err != nil {
		return none, err
	}
	if err := s.authorizeSkillWrite(r, c); err != nil {
		return none, err
	}
	var body apigen.OrgSkillApplication
	if err := decodeJSON(r, &body); err != nil {
		return none, err
	}
	if body.PageVersion < 1 || body.Seen < 0 {
		return none, errorx.New(errorx.KindInvalidArgument, "pageVersion is at least 1 and seen at least 0")
	}
	entries, err := s.skills.ReadSkills(r.Context(), c.org, id)
	if err != nil {
		return none, err
	}
	if len(entries) == 0 {
		return none, skill.ErrUnknown
	}
	held := botsOf(entries...)
	target, err := s.targetChange(r, c, body.Target, held)
	if err != nil {
		return none, err
	}
	if err := s.checkSkillEngines(r.Context(), c.org, target, held); err != nil {
		return none, err
	}
	if err := s.restsOnPages(r, entries[0].ID); err != nil {
		return none, err
	}
	readable, err := s.readableSkills(r, c, entries)
	if err != nil {
		return none, err
	}
	if e := entries[0]; !readable[e.ID] {
		if e.Current == nil {
			return none, skill.ErrUnknown
		}
		return none, errorx.New(errorx.KindPermissionDenied, "applying a skill asks iam:document.read on its page")
	}
	err = s.skills.ApplySkill(r.Context(), c.org, skill.Application{
		ID: entries[0].ID, By: c.user.GRN.String(), PageVersion: body.PageVersion, Seen: body.Seen, Target: target,
	})
	if err != nil {
		return none, err
	}
	_, out, _, err := s.readSkill(r, c, id, true)
	return out, err
}

// ChangeOrgSkill switches a skill, chooses who gets it or takes up an
// earlier version.
func (s *Server) ChangeOrgSkill(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, skillID apigen.SkillID) {
	out, err := s.changeSkill(r, orgSlug, skillID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) changeSkill(r *http.Request, orgSlug apigen.Org, id string) (apigen.OrgSkill, error) {
	var none apigen.OrgSkill
	c, err := s.skillManager(r, orgSlug, s.managingActor)
	if err != nil {
		return none, err
	}
	if err := s.authorizeSkillWrite(r, c); err != nil {
		return none, err
	}
	var body apigen.OrgSkillChange
	if err := decodeJSON(r, &body); err != nil {
		return none, err
	}
	change := skill.Change{ID: id, By: c.user.GRN.String(), On: body.On, Version: body.Version}
	var held []string
	if body.Target != nil {
		entries, err := s.skills.ReadSkills(r.Context(), c.org, id)
		if err != nil {
			return none, err
		}
		held = botsOf(entries...)
	}
	if change.Target, err = s.targetChange(r, c, body.Target, held); err != nil {
		return none, err
	}
	if err := s.checkSkillEngines(r.Context(), c.org, change.Target, held); err != nil {
		return none, err
	}
	// Switching off alone names no version, so it is always taken.
	if off := body.On != nil && !*body.On && body.Version == nil && body.Target == nil; !off {
		switch {
		case body.On == nil && body.Version == nil && body.Target == nil:
			return none, errorx.New(errorx.KindInvalidArgument, "a change names on, target or version")
		case body.Seen == nil:
			return none, errorx.New(errorx.KindInvalidArgument, "seen is the version in use the caller saw")
		}
		change.Seen = body.Seen
	}
	if err := s.skills.ChangeSkill(r.Context(), c.org, change); err != nil {
		return none, err
	}
	_, out, _, err := s.readSkill(r, c, id, true)
	return out, err
}

// DeleteOrgSkill removes a skill whose page is deleted for good.
func (s *Server) DeleteOrgSkill(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, skillID apigen.SkillID) {
	c, err := s.skillManager(r, orgSlug, s.managingActor)
	if err == nil {
		err = s.skills.DeleteSkill(r.Context(), c.org, skillID)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusNoContent, nil)
}

// GetOrgSkillVersion answers an applied version, of a page the caller
// may not read too.
func (s *Server) GetOrgSkillVersion(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, skillID apigen.SkillID, number apigen.SkillVersion) {
	c, err := s.skillManager(r, orgSlug, s.actor)
	if err != nil {
		writeError(w, err)
		return
	}
	v, err := s.skills.SkillVersion(r.Context(), c.org, skillID, number)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.OrgSkillVersion{
		Source: sourceView(v.Source), Version: v.Number, Name: v.Name, Summary: v.Summary, Body: v.Body, AppliedBy: v.By, AppliedAt: v.At,
	})
}
