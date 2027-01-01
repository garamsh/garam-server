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

// CreateProject creates a project in the org. Requires the admin role.
func (s *Server) CreateProject(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	u, err := s.manager(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.authorize(r, orgGRN(orgSlug), u, org.ActionProjectCreate); err != nil {
		writeError(w, err)
		return
	}
	var body apigen.ProjectCreate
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
			org.ActionProjectGrant, org.ActionProjectCreate); err != nil {
			writeError(w, err)
			return
		}
		if err := s.authorizeRoles(r, orgGRN(orgSlug), u, roles...); err != nil {
			writeError(w, err)
			return
		}
	}
	id, err := randomHex(8)
	if err != nil {
		writeError(w, err)
		return
	}
	p := org.NewProject(projectGRN(orgSlug, id), body.Name, orgGRN(orgSlug), roles...)
	if err := s.orgs.CreateProject(r.Context(), p); err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitMarks(r.Context(), orgGRN(orgSlug).String(),
		policyfeed.Entity{Type: policyfeed.ProjectType, ID: p.GRN.String()},
		scopedLinkMark(p.GRN.String())); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, projectToAPI(p))
}

// ListProjects lists the org's projects, leaving out each project
// whose own read the caller is denied. Requires the member role.
func (s *Server) ListProjects(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListProjectsParams) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	c, err := s.authorizedCaller(r, orgGRN(orgSlug), orgGRN(orgSlug), u, org.ActionProjectRead)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, listfilter.MaxPageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	projects, err := s.orgs.ListProjects(r.Context(), orgGRN(orgSlug), p.Filter())
	if err != nil {
		writeError(w, err)
		return
	}
	projects, next := listfilter.Cut(projects, p, func(pr *org.Project) listfilter.Cursor { return listfilter.Cursor{ID: pr.GRN.String()} })
	projects, err = visible(s, r, c, org.ActionProjectRead, projects, func(pr *org.Project) grn.GRN { return pr.GRN })
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.ProjectPage{Projects: make([]apigen.Project, 0, len(projects)), NextPageToken: next}
	for _, pr := range projects {
		out.Projects = append(out.Projects, projectToAPI(pr))
	}
	writeJSON(w, http.StatusOK, out)
}

// GetProject returns a project of the org. Requires the member role.
func (s *Server) GetProject(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, projectSlug apigen.ProjectSlug) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.authorizeOn(r, orgGRN(orgSlug), projectGRN(orgSlug, projectSlug), u, org.ActionProjectRead); err != nil {
		writeError(w, err)
		return
	}
	p, err := s.orgs.GetProject(r.Context(), projectGRN(orgSlug, projectSlug))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, projectToAPI(p))
}

// UpdateProject renames a project. Requires the admin role.
func (s *Server) UpdateProject(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, projectSlug apigen.ProjectSlug) {
	u, err := s.manager(r, projectGRN(orgSlug, projectSlug))
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.authorizeOn(r, orgGRN(orgSlug), projectGRN(orgSlug, projectSlug), u, org.ActionProjectUpdate); err != nil {
		writeError(w, err)
		return
	}
	var body apigen.ProjectPatch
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
		if err := s.authorizeBeside(r, orgGRN(orgSlug), projectGRN(orgSlug, projectSlug), u,
			org.ActionProjectGrant, org.ActionProjectUpdate); err != nil {
			writeError(w, err)
			return
		}
		if err := s.authorizeRoles(r, orgGRN(orgSlug), u, roles...); err != nil {
			writeError(w, err)
			return
		}
	}
	p, err := s.orgs.UpdateProject(r.Context(), projectGRN(orgSlug, projectSlug), org.ProjectPatch{Name: body.Name, Roles: roles})
	if err != nil {
		writeError(w, err)
		return
	}
	// Only a body that wrote the roles waits on the scoped link: a
	// rename asks nothing of the policy service, and an older mark of
	// the project that was set aside is not its answer to give.
	if body.Roles != nil {
		if err := s.awaitScoped(r.Context(), orgGRN(orgSlug).String(), p.GRN.String()); err != nil {
			writeError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, projectToAPI(p))
}

// DeleteProject removes a project. Requires the admin role.
func (s *Server) DeleteProject(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, projectSlug apigen.ProjectSlug) {
	u, err := s.manager(r, projectGRN(orgSlug, projectSlug))
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.authorizeOn(r, orgGRN(orgSlug), projectGRN(orgSlug, projectSlug), u, org.ActionProjectDelete); err != nil {
		writeError(w, err)
		return
	}
	if err := s.keepsGuardrails(r, orgSlug, u, policyfeed.Membership{In: projectOf(projectGRN(orgSlug, projectSlug))}); err != nil {
		writeError(w, err)
		return
	}
	ctx, raised := s.recording(r.Context())
	if err := s.orgs.DeleteProject(ctx, projectGRN(orgSlug, projectSlug)); err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitRaised(r.Context(), raised, orgGRN(orgSlug).String()); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListProjectMembers lists a project's members. Requires the member
// role.
func (s *Server) ListProjectMembers(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, projectSlug apigen.ProjectSlug) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.authorizeOn(r, orgGRN(orgSlug), projectGRN(orgSlug, projectSlug), u, org.ActionProjectMemberList); err != nil {
		writeError(w, err)
		return
	}
	g := projectGRN(orgSlug, projectSlug)
	// A missing project must 404 rather than list as empty.
	if _, err := s.orgs.GetProject(r.Context(), g); err != nil {
		writeError(w, err)
		return
	}
	members, err := s.orgs.ListProjectMembers(r.Context(), g)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, memberRefs(members))
}

// AddProjectMember adds a member to a project. Requires the admin
// role.
func (s *Server) AddProjectMember(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, projectSlug apigen.ProjectSlug) {
	u, err := s.manager(r, projectGRN(orgSlug, projectSlug))
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.authorizeOn(r, orgGRN(orgSlug), projectGRN(orgSlug, projectSlug), u, org.ActionProjectMemberAdd); err != nil {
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
	if err := s.authorizePlace(r, orgGRN(orgSlug), u, projectGRN(orgSlug, projectSlug)); err != nil {
		writeError(w, err)
		return
	}
	if err := s.keepsGuardrails(r, orgSlug, u, policyfeed.Membership{
		In: projectOf(projectGRN(orgSlug, projectSlug)), Member: member.String(), Adds: true,
	}); err != nil {
		writeError(w, err)
		return
	}
	if err := s.orgs.AddProjectMember(r.Context(), projectGRN(orgSlug, projectSlug), member); err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitMarks(r.Context(), orgGRN(orgSlug).String(), memberMark(member)...); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// RemoveProjectMember removes a member from a project. Requires the
// admin role.
func (s *Server) RemoveProjectMember(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, projectSlug apigen.ProjectSlug, memberGRN apigen.MemberGrn) {
	u, err := s.manager(r, projectGRN(orgSlug, projectSlug))
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.authorizeOn(r, orgGRN(orgSlug), projectGRN(orgSlug, projectSlug), u, org.ActionProjectMemberRemove); err != nil {
		writeError(w, err)
		return
	}
	member, err := grn.Parse(memberGRN)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.keepsGuardrails(r, orgSlug, u, policyfeed.Membership{In: projectOf(projectGRN(orgSlug, projectSlug)), Member: member.String()}); err != nil {
		writeError(w, err)
		return
	}
	if err := s.orgs.RemoveProjectMember(r.Context(), projectGRN(orgSlug, projectSlug), member); err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitMarks(r.Context(), orgGRN(orgSlug).String(), memberMark(member)...); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// projectGRN builds the GRN of a project owned by the org. The org
// segment scopes the identifier, so a project of another org is not
// addressable through that org's paths.
func projectGRN(orgSlug, projectSlug string) grn.GRN {
	return grn.New(orgSlug, org.ServiceTypeProject, projectSlug)
}

func projectToAPI(p *org.Project) apigen.Project {
	return apigen.Project{
		Grn:    p.GRN.String(),
		Name:   p.Name,
		OrgGrn: p.Organization.String(),
		Roles:  rolesToAPI(p.Roles),
	}
}
