package api

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// PutGroupGrant gives a team a role on its organization or a project of
// it, or replaces the role it holds there (ADR-0363). Requires
// iam:policy.attach on the organization, the action that activates a
// role link.
func (s *Server) PutGroupGrant(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, groupSlug apigen.GroupSlug) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.authorize(r, orgGRN(orgSlug), u, org.ActionPolicyAttach); err != nil {
		writeError(w, err)
		return
	}
	var body apigen.GroupGrantPut
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	role, err := org.ParseGrantRole(string(body.Role))
	if err != nil {
		writeError(w, err)
		return
	}
	resource, err := grn.Parse(body.ResourceGrn)
	if err != nil {
		writeError(w, err)
		return
	}
	g := groupGRN(orgSlug, groupSlug)
	// A missing team must 404 rather than read as a bad resource.
	gr, err := s.orgs.GetGroup(r.Context(), g)
	if err != nil {
		writeError(w, err)
		return
	}
	err = s.orgs.PutGroupGrant(r.Context(), &org.GroupGrant{
		Group: g, Resource: resource, Role: role, GrantedBy: u.GRN, GrantedAt: time.Now().UTC(),
	})
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitMarks(r.Context(), orgGRN(orgSlug).String(), teamLinkMark(g, resource)); err != nil {
		writeError(w, err)
		return
	}
	out, err := s.groupWithGrants(r.Context(), gr)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// DeleteGroupGrant takes a team's role on a resource away. Requires
// iam:policy.attach on the organization.
func (s *Server) DeleteGroupGrant(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, groupSlug apigen.GroupSlug, resourceGRN apigen.GrantResourceGrn) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.authorize(r, orgGRN(orgSlug), u, org.ActionPolicyAttach); err != nil {
		writeError(w, err)
		return
	}
	resource, err := grn.Parse(resourceGRN)
	if err != nil {
		writeError(w, err)
		return
	}
	g := groupGRN(orgSlug, groupSlug)
	if err := s.orgs.DeleteGroupGrant(r.Context(), g, resource); err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitMarks(r.Context(), orgGRN(orgSlug).String(), teamLinkMark(g, resource)); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GetMemberAccess answers every role a person or a bot holds in the
// organization and where it comes from (ADR-0363). Requires
// iam:org.member-list, which lists the members with their roles.
func (s *Server) GetMemberAccess(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, memberGRN apigen.MemberGrn) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	o := orgGRN(orgSlug)
	c, err := s.authorizedCaller(r, o, o, u, org.ActionOrgMemberList)
	if err != nil {
		writeError(w, err)
		return
	}
	member, err := grn.Parse(memberGRN)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.memberOf(r.Context(), o, member); err != nil {
		writeError(w, err)
		return
	}
	entries, err := s.orgs.ListMemberAccess(r.Context(), o, member)
	if err != nil {
		writeError(w, err)
		return
	}
	entries, err = s.readableEntries(r, c, entries)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.MemberAccess{MemberGrn: member.String(), Entries: make([]apigen.AccessEntry, 0, len(entries))}
	for _, e := range entries {
		entry, err := accessEntryToAPI(e)
		if err != nil {
			writeError(w, err)
			return
		}
		out.Entries = append(out.Entries, entry)
	}
	writeJSON(w, http.StatusOK, out)
}

// readableEntries drops the entries that name a team or a project c may
// not read, asked as the lists ask (visible), so the answer names
// none c could not otherwise see. An entry names the team or project
// it comes through and, for a team's grant, the project it is on.
func (s *Server) readableEntries(r *http.Request, c *caller, entries []org.AccessEntry) ([]org.AccessEntry, error) {
	var teams, projects []grn.GRN
	for _, e := range entries {
		if e.Source == org.AccessFromGroup {
			teams = append(teams, e.SourceGRN)
		}
		if e.Source == org.AccessFromProject {
			projects = append(projects, e.SourceGRN)
		}
		if e.Resource.ServiceType == org.ServiceTypeProject {
			projects = append(projects, e.Resource)
		}
	}
	readTeams, err := readableSet(s, r, c, org.ActionGroupRead, teams)
	if err != nil {
		return nil, err
	}
	readProjects, err := readableSet(s, r, c, org.ActionProjectRead, projects)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(entries, func(e org.AccessEntry) bool {
		switch {
		case e.Source == org.AccessFromGroup && !readTeams[e.SourceGRN]:
			return true
		case e.Source == org.AccessFromProject && !readProjects[e.SourceGRN]:
			return true
		case e.Resource.ServiceType == org.ServiceTypeProject && !readProjects[e.Resource]:
			return true
		}
		return false
	}), nil
}

// readableSet answers which of the GRNs c may take action on.
func readableSet(s *Server, r *http.Request, c *caller, action string, grns []grn.GRN) (map[grn.GRN]bool, error) {
	slices.SortFunc(grns, func(a, b grn.GRN) int { return strings.Compare(a.String(), b.String()) })
	grns = slices.Compact(grns)
	allowed, err := visible(s, r, c, action, grns, func(g grn.GRN) grn.GRN { return g })
	if err != nil {
		return nil, err
	}
	set := make(map[grn.GRN]bool, len(allowed))
	for _, g := range allowed {
		set[g] = true
	}
	return set, nil
}

// memberOf answers ErrMemberNotFound unless member is a person who is a
// member of the organization or a bot it names in its own GRN.
func (s *Server) memberOf(ctx context.Context, orgGRN, member grn.GRN) error {
	if member.Service == "iam" {
		switch member.ServiceType {
		case user.ServiceType:
			_, err := s.orgs.GetMember(ctx, orgGRN, member)
			return err
		case bot.ServiceType:
			if member.Organization == orgGRN.Identifier {
				return nil
			}
		}
	}
	return org.ErrMemberNotFound
}

// teamLinkMark is the mark of a team's grant on a resource, whose id
// is the two GRNs (ADR-0363 decision 3).
func teamLinkMark(group, resource grn.GRN) policyfeed.Entity {
	return policyfeed.Entity{Type: policyfeed.TeamLinkType, ID: group.String() + " " + resource.String()}
}

// groupWithGrants renders a group with the grants it holds.
func (s *Server) groupWithGrants(ctx context.Context, g *org.Group) (apigen.Group, error) {
	grants, err := s.orgs.ListGroupGrants(ctx, g.GRN)
	if err != nil {
		return apigen.Group{}, err
	}
	return groupToAPI(g, grants), nil
}

func grantToAPI(g *org.GroupGrant) apigen.GroupGrant {
	return apigen.GroupGrant{
		ResourceGrn:  g.Resource.String(),
		ResourceName: g.ResourceName,
		Role:         apigen.GrantRole(g.Role),
		GrantedBy:    g.GrantedBy.String(),
		GrantedAt:    g.GrantedAt,
	}
}

// accessEntryToAPI renders an entry for the wire, failing on a source
// or a standing the wire does not name.
func accessEntryToAPI(e org.AccessEntry) (apigen.AccessEntry, error) {
	var kind apigen.AccessSourceKind
	switch e.Source {
	case org.AccessFromMembership:
		kind = apigen.AccessFromMembership
	case org.AccessFromGroup:
		kind = apigen.AccessFromGroup
	case org.AccessFromProject:
		kind = apigen.AccessFromProject
	default:
		return apigen.AccessEntry{}, errorx.New(errorx.KindInternal, "access entry source is unknown")
	}
	var standing apigen.AccessEntryStanding
	switch e.Standing {
	case org.AccessHeld:
		standing = apigen.AccessHeld
	case org.AccessOwnerNotInTeam:
		standing = apigen.AccessOwnerNotInTeam
	case org.AccessOwnerNotInProject:
		// The pinned spec's enum does not name it yet; the pin that
		// carries it replaces the conversion with its constant.
		standing = apigen.AccessEntryStanding("ownerNotInProject")
	default:
		return apigen.AccessEntry{}, errorx.New(errorx.KindInternal, "access entry standing is unknown")
	}
	return apigen.AccessEntry{
		ResourceGrn:  e.Resource.String(),
		ResourceName: e.ResourceName,
		Role:         apigen.Role(e.Role),
		Source:       apigen.AccessSource{Kind: kind, Grn: e.SourceGRN.String(), Name: e.SourceName},
		Standing:     standing,
	}, nil
}
