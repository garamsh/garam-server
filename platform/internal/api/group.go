package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/naming"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// CreateGroup creates a group in the org, at the top or under another
// the caller may change. Requires the admin role.
func (s *Server) CreateGroup(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	u, err := s.manager(r)
	if err != nil {
		writeError(w, err)
		return
	}
	c, err := s.authorizedCaller(r, orgGRN(orgSlug), orgGRN(orgSlug), u, org.ActionGroupCreate)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.GroupCreate
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if body.Name == "" {
		writeError(w, errorx.New(errorx.KindInvalidArgument, "name is required"))
		return
	}
	if err := naming.Check(body.Name); err != nil {
		writeError(w, err)
		return
	}
	roles, err := scopedRoles(body.Roles)
	if err != nil {
		writeError(w, err)
		return
	}
	if len(roles) > 0 {
		if err := s.authorizeBeside(r, orgGRN(orgSlug), orgGRN(orgSlug), u,
			org.ActionGroupGrant, org.ActionGroupCreate); err != nil {
			writeError(w, err)
			return
		}
		if err := s.authorizeRoles(r, orgGRN(orgSlug), u, roles...); err != nil {
			writeError(w, err)
			return
		}
	}
	parent, err := parentGRN(body.Parent)
	if err != nil {
		writeError(w, err)
		return
	}
	if !parent.IsZero() {
		if err := s.authorizeParent(r, orgSlug, u, parent); err != nil {
			writeError(w, err)
			return
		}
	}
	id, err := randomHex(8)
	if err != nil {
		writeError(w, err)
		return
	}
	gr := org.NewGroup(groupGRN(orgSlug, id), body.Name, orgGRN(orgSlug), roles...)
	gr.Parent = parent
	if err := s.orgs.CreateGroup(r.Context(), gr); err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitMarks(r.Context(), orgGRN(orgSlug).String(),
		policyfeed.Entity{Type: policyfeed.TeamType, ID: gr.GRN.String()},
		scopedLinkMark(gr.GRN.String())); err != nil {
		writeError(w, err)
		return
	}
	views, err := s.groupViews(r, c, []*org.Group{gr}, nil)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, views[0])
}

// ListGroups lists the org's groups, or with member=me those the
// caller belongs to, leaving out each group whose own read the caller
// is denied. Requires the member role.
func (s *Server) ListGroups(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListGroupsParams) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	c, err := s.authorizedCaller(r, orgGRN(orgSlug), orgGRN(orgSlug), u, org.ActionGroupRead)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, listfilter.MaxPageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	var groups []*org.Group
	switch {
	case params.Member == nil:
		groups, err = s.orgs.ListGroups(r.Context(), orgGRN(orgSlug), p.Filter())
	case *params.Member == apigen.GroupMemberMe:
		groups, err = s.orgs.ListMemberGroups(r.Context(), orgGRN(orgSlug), u.GRN, p.Filter())
	default:
		err = errorx.New(errorx.KindInvalidArgument, "member is me or absent")
	}
	if err != nil {
		writeError(w, err)
		return
	}
	groups, next := listfilter.Cut(groups, p, func(gr *org.Group) listfilter.Cursor { return listfilter.Cursor{ID: gr.GRN.String()} })
	groups, err = visible(s, r, c, org.ActionGroupRead, groups, func(gr *org.Group) grn.GRN { return gr.GRN })
	if err != nil {
		writeError(w, err)
		return
	}
	named := make([]grn.GRN, len(groups))
	for i, gr := range groups {
		named[i] = gr.GRN
	}
	grants, err := s.orgs.ListGroupGrants(r.Context(), named...)
	if err != nil {
		writeError(w, err)
		return
	}
	views, err := s.groupViews(r, c, groups, grants)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.GroupPage{Groups: views, NextPageToken: next})
}

// GetGroup returns a group of the org. Requires the member role.
func (s *Server) GetGroup(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, groupSlug apigen.GroupSlug) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	c, err := s.authorizedCaller(r, orgGRN(orgSlug), groupGRN(orgSlug, groupSlug), u, org.ActionGroupRead)
	if err != nil {
		writeError(w, err)
		return
	}
	gr, err := s.orgs.GetGroup(r.Context(), groupGRN(orgSlug, groupSlug))
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := s.groupWithGrants(r, c, gr)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// UpdateGroup renames a group, introduces it, sets its roles or its
// contact, or moves it, the last where the caller may change the group
// it goes under too. Requires the admin role.
func (s *Server) UpdateGroup(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, groupSlug apigen.GroupSlug) {
	u, err := s.manager(r, groupGRN(orgSlug, groupSlug))
	if err != nil {
		writeError(w, err)
		return
	}
	c, err := s.authorizedCaller(r, orgGRN(orgSlug), groupGRN(orgSlug, groupSlug), u, org.ActionGroupUpdate)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.GroupPatch
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if body.Name != nil && *body.Name == "" {
		writeError(w, errorx.New(errorx.KindInvalidArgument, "name must not be empty"))
		return
	}
	if body.Name != nil {
		if err := naming.Check(*body.Name); err != nil {
			writeError(w, err)
			return
		}
	}
	roles, err := scopedRoles(body.Roles)
	if err != nil {
		writeError(w, err)
		return
	}
	if body.Roles != nil {
		if err := s.authorizeBeside(r, orgGRN(orgSlug), groupGRN(orgSlug, groupSlug), u,
			org.ActionGroupGrant, org.ActionGroupUpdate); err != nil {
			writeError(w, err)
			return
		}
		if err := s.authorizeRoles(r, orgGRN(orgSlug), u, roles...); err != nil {
			writeError(w, err)
			return
		}
	}
	parent, err := parentPatch(body)
	if err != nil {
		writeError(w, err)
		return
	}
	if parent != nil && !parent.IsZero() {
		if err := s.authorizeParent(r, orgSlug, u, *parent); err != nil {
			writeError(w, err)
			return
		}
	}
	about, err := introPatch(body.About)
	if err != nil {
		writeError(w, err)
		return
	}
	named, err := s.contactPatch(r, c, body)
	if err != nil {
		writeError(w, err)
		return
	}
	patch := org.GroupPatch{Name: body.Name, Parent: parent, Roles: roles, About: about, Contact: named, By: u.GRN}
	if parent != nil || named != nil {
		// Whoever reads what others wrote to the group is decided as its
		// members are (ADR-0412 decision 1). The store says whether this
		// changes it.
		err := s.authorizeOn(r, orgGRN(orgSlug), groupGRN(orgSlug, groupSlug), u, org.ActionGroupMemberAdd)
		if err != nil && !errorx.IsKind(err, errorx.KindPermissionDenied) {
			writeError(w, err)
			return
		}
		patch.Readers = err
	}
	gr, err := s.orgs.UpdateGroup(r.Context(), groupGRN(orgSlug, groupSlug), patch)
	if err != nil {
		writeError(w, err)
		return
	}
	// Only a body that wrote the roles waits on the scoped link: a
	// rename asks nothing of the policy service, and an older mark of
	// the group that was set aside is not its answer to give.
	if body.Roles != nil {
		if err := s.awaitScoped(r.Context(), orgGRN(orgSlug).String(), gr.GRN.String()); err != nil {
			writeError(w, err)
			return
		}
	}
	out, err := s.groupWithGrants(r, c, gr)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// DeleteGroup removes a group and puts those directly under it where it
// stood. Requires the admin role.
func (s *Server) DeleteGroup(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, groupSlug apigen.GroupSlug) {
	u, err := s.manager(r, groupGRN(orgSlug, groupSlug))
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.authorizeOn(r, orgGRN(orgSlug), groupGRN(orgSlug, groupSlug), u, org.ActionGroupDelete); err != nil {
		writeError(w, err)
		return
	}
	if err := s.keepsGuardrails(r, orgSlug, u, policyfeed.Membership{In: teamOf(groupGRN(orgSlug, groupSlug))}); err != nil {
		writeError(w, err)
		return
	}
	ctx, raised := s.recording(r.Context())
	if err := s.orgs.DeleteGroup(ctx, groupGRN(orgSlug, groupSlug)); err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitRaised(r.Context(), raised, orgGRN(orgSlug).String()); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListGroupMembers lists a group's members. Requires the member role.
func (s *Server) ListGroupMembers(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, groupSlug apigen.GroupSlug) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.authorizeOn(r, orgGRN(orgSlug), groupGRN(orgSlug, groupSlug), u, org.ActionGroupMemberList); err != nil {
		writeError(w, err)
		return
	}
	g := groupGRN(orgSlug, groupSlug)
	// A missing group must 404 rather than list as empty.
	if _, err := s.orgs.GetGroup(r.Context(), g); err != nil {
		writeError(w, err)
		return
	}
	members, err := s.orgs.ListGroupMembers(r.Context(), g)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, memberRefs(members))
}

// AddGroupMember adds a member to a group. Requires iam:group.member-add
// on the group, and iam:group.grant on the organization where the group
// holds grants. Where one of them is admin it also asks what granting a
// role above member takes.
func (s *Server) AddGroupMember(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, groupSlug apigen.GroupSlug) {
	u, err := s.manager(r, groupGRN(orgSlug, groupSlug))
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.authorizeOn(r, orgGRN(orgSlug), groupGRN(orgSlug, groupSlug), u, org.ActionGroupMemberAdd); err != nil {
		writeError(w, err)
		return
	}
	var body apigen.MemberRef
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	member, err := memberNamed(body.MemberGrn)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.restsOn(r, member); err != nil {
		writeError(w, err)
		return
	}
	// A member holds every grant the team holds, so adding one to a
	// team that holds a grant gives those grants: it asks the action
	// that gives a grant, for the caller adding themself too
	// (ADR-0363 item 4).
	grants, err := s.orgs.ListGroupGrants(r.Context(), groupGRN(orgSlug, groupSlug))
	if err != nil {
		writeError(w, err)
		return
	}
	if len(grants) > 0 {
		if err := s.authorize(r, orgGRN(orgSlug), u, org.ActionGroupGrant); err != nil {
			writeError(w, err)
			return
		}
	}
	if err := s.authorizePlace(r, orgGRN(orgSlug), u, groupGRN(orgSlug, groupSlug)); err != nil {
		writeError(w, err)
		return
	}
	if err := s.keepsGuardrails(r, orgSlug, u, policyfeed.Membership{
		In: teamOf(groupGRN(orgSlug, groupSlug)), Member: member.String(), Adds: true,
	}); err != nil {
		writeError(w, err)
		return
	}
	if err := s.orgs.AddGroupMember(r.Context(), groupGRN(orgSlug, groupSlug), member); err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitMarks(r.Context(), orgGRN(orgSlug).String(), memberMark(member)...); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// RemoveGroupMember removes a member from a group. Requires the admin
// role.
func (s *Server) RemoveGroupMember(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, groupSlug apigen.GroupSlug, memberGRN apigen.MemberGrn) {
	u, err := s.manager(r, groupGRN(orgSlug, groupSlug))
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.authorizeOn(r, orgGRN(orgSlug), groupGRN(orgSlug, groupSlug), u, org.ActionGroupMemberRemove); err != nil {
		writeError(w, err)
		return
	}
	member, err := grn.Parse(memberGRN)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.keepsGuardrails(r, orgSlug, u, policyfeed.Membership{In: teamOf(groupGRN(orgSlug, groupSlug)), Member: member.String()}); err != nil {
		writeError(w, err)
		return
	}
	if err := s.orgs.RemoveGroupMember(r.Context(), groupGRN(orgSlug, groupSlug), member); err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitMarks(r.Context(), orgGRN(orgSlug).String(), memberMark(member)...); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// groupGRN builds the GRN of a group owned by the org. The org
// segment scopes the identifier, so a group of another org is not
// addressable through that org's paths.
func groupGRN(orgSlug, groupSlug string) grn.GRN {
	return grn.New(orgSlug, org.ServiceTypeGroup, groupSlug)
}

// groupToAPI renders a group with those of grants that are its own.
func groupToAPI(g *org.Group, grants []*org.GroupGrant) apigen.Group {
	out := apigen.Group{
		Grn:    g.GRN.String(),
		Name:   g.Name,
		OrgGrn: g.Organization.String(),
		Roles:  rolesToAPI(g.Roles),
		Path:   []string{},
		Grants: []apigen.GroupGrant{},
	}
	for _, gg := range grants {
		if gg.Group == g.GRN {
			out.Grants = append(out.Grants, grantToAPI(gg))
		}
	}
	return out
}

// scopedRoles validates the roles a group or project grants its own
// members and renders them for the domain. A nil field leaves the
// roles unchanged; an empty array clears them.
func scopedRoles(roles *apigen.ScopedRoles) ([]string, error) {
	if roles == nil {
		return nil, nil
	}
	out := make([]string, 0, len(*roles))
	for _, r := range *roles {
		role, err := org.ParseRole(string(r))
		if err != nil {
			return nil, err
		}
		out = append(out, string(role))
	}
	return out, nil
}

// rolesToAPI renders group or project roles for the wire.
func rolesToAPI(roles []string) apigen.ScopedRoles {
	out := make(apigen.ScopedRoles, 0, len(roles))
	for _, r := range roles {
		out = append(out, apigen.Role(r))
	}
	return out
}

// memberRefs renders group or project member GRNs for the wire.
func memberRefs(members []grn.GRN) []apigen.MemberRef {
	out := make([]apigen.MemberRef, 0, len(members))
	for _, m := range members {
		out = append(out, apigen.MemberRef{MemberGrn: m.String()})
	}
	return out
}
