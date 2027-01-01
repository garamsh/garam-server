package api

import (
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/naming"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/staffaccess"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// WithStaffGrants serves what owners allow garam's staff to read
// (ADR-0479 decision 10). Without it each of its routes answers 404, as a
// garam of before them does, and no screen speaks of it.
func (s *Server) WithStaffGrants(grants staffaccess.Grants) *Server {
	s.staffGrants = grants
	return s
}

// maxGrantThings is how many teams, projects or tasks one grant names of
// each.
const maxGrantThings = 100

var (
	errGrantOpens  = errorx.New(errorx.KindInvalidArgument, "opens names documents, bots or both")
	errGrantThings = errorx.New(errorx.KindInvalidArgument, "a grant names at most 100 teams, 100 projects and 100 tasks")
)

// ofStaffGrants says whether pattern is a route of a grant, which answers
// 404 in an organization that is being deleted.
func ofStaffGrants(pattern string) bool {
	return strings.Contains(pattern, "/v1/orgs/{org}/staff-grants")
}

// grantsOwner answers an owner of orgSlug in any session of theirs, for
// what every owner may do with every grant.
func (s *Server) grantsOwner(r *http.Request, orgSlug apigen.Org) (*caller, error) {
	if s.staffGrants == nil {
		return nil, staffaccess.ErrNotFound
	}
	u, err := s.currentUser(r)
	if err != nil {
		return nil, err
	}
	return s.ownerIn(r, orgGRN(orgSlug), u)
}

// grantAsked answers an owner in person, freshly signed in, and what they
// ask to allow.
func (s *Server) grantAsked(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) (*caller, staffaccess.Request, error) {
	if s.staffGrants == nil {
		return nil, staffaccess.Request{}, staffaccess.ErrNotFound
	}
	current, c, err := s.ownersSession(r, orgGRN(orgSlug))
	if err == nil {
		err = freshlySignedIn(current)
	}
	if err != nil {
		return nil, staffaccess.Request{}, err
	}
	var body apigen.StaffGrantRequest
	if err := decodeJSON(r, &body); err != nil {
		return nil, staffaccess.Request{}, err
	}
	asked, err := grantRequestOf(c.org, body)
	if err == nil {
		err = asked.Check()
	}
	return c, asked, err
}

func grantRequestOf(orgGRN grn.GRN, body apigen.StaffGrantRequest) (staffaccess.Request, error) {
	out := staffaccess.Request{Reason: body.Reason, Days: int(body.Days)}
	var groups []apigen.StaffGrantGroup
	var projects []apigen.StaffGrantProject
	var tasks []string
	if body.Groups != nil {
		groups = *body.Groups
	}
	if body.Projects != nil {
		projects = *body.Projects
	}
	if body.Tasks != nil {
		tasks = *body.Tasks
	}
	if max(len(groups), len(projects), len(tasks)) > maxGrantThings {
		return out, errGrantThings
	}
	add := func(serviceType, id string, opens []apigen.StaffGrantOpens) error {
		if len(opens) == 0 {
			return errGrantOpens
		}
		for _, o := range opens {
			if !o.Valid() {
				return errGrantOpens
			}
			out.Scopes = append(out.Scopes, staffaccess.Scope{Thing: grn.New(orgGRN.Identifier, serviceType, id), Opens: staffaccess.Opens(o)})
		}
		return nil
	}
	for _, g := range groups {
		if err := add(org.ServiceTypeGroup, g.Group, g.Opens); err != nil {
			return out, err
		}
	}
	for _, p := range projects {
		if err := add(org.ServiceTypeProject, p.Project, p.Opens); err != nil {
			return out, err
		}
	}
	for _, named := range tasks {
		id, err := uuid.Parse(named)
		if err != nil {
			return out, staffaccess.ErrNoThing
		}
		out.Scopes = append(out.Scopes, staffaccess.Scope{Thing: grn.New(orgGRN.Identifier, "task", id.String()), Opens: staffaccess.Task})
	}
	return out, nil
}

// AllowStaffAccess allows garam's staff to read what is chosen.
func (s *Server) AllowStaffAccess(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, asked, err := s.grantAsked(w, r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	g, err := s.staffGrants.Allow(r.Context(), c.org, c.user.GRN, asked)
	s.writeGrant(w, r, c, http.StatusCreated, g, err)
}

// ChangeStaffAccess ends a grant and makes another.
func (s *Server) ChangeStaffAccess(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.StaffGrantId) {
	c, asked, err := s.grantAsked(w, r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	g, err := s.staffGrants.Change(r.Context(), c.org, c.user.GRN, id, asked)
	s.writeGrant(w, r, c, http.StatusOK, g, err)
}

func (s *Server) writeGrant(w http.ResponseWriter, r *http.Request, c *caller, status int, g staffaccess.Grant, err error) {
	if err != nil {
		writeError(w, err)
		return
	}
	// The grant is made, so a name that cannot be read now is left out.
	out := s.grantsToAPI(r, c, []staffaccess.Grant{g})
	writeJSON(w, status, out[0])
}

// EndStaffAccess ends a grant at once.
func (s *Server) EndStaffAccess(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.StaffGrantId) {
	c, err := s.grantsOwner(r, orgSlug)
	if err == nil {
		err = s.staffGrants.End(r.Context(), c.org, c.user.GRN, id)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListStaffGrants lists what garam's staff were allowed, newest first.
func (s *Server) ListStaffGrants(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListStaffGrantsParams) {
	c, err := s.grantsOwner(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, listfilter.MaxPageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	grants, err := s.staffGrants.List(r.Context(), c.org, p.Filter())
	if err != nil {
		writeError(w, err)
		return
	}
	grants, next := listfilter.Cut(grants, p, func(g staffaccess.Grant) listfilter.Cursor { return listfilter.At(g.StartedAt, g.ID) })
	writeJSON(w, http.StatusOK, apigen.StaffGrantPage{Grants: s.grantsToAPI(r, c, grants), NextPageToken: next})
}

// grantGroup and grantProject are a team and a project of a
// [apigen.StaffGrant], whose types the contract gives no name.
type (
	grantGroup = struct {
		Group string                   `json:"group"`
		Name  *string                  `json:"name,omitempty"`
		Opens []apigen.StaffGrantOpens `json:"opens"`
	}
	grantProject = struct {
		Name    *string                  `json:"name,omitempty"`
		Opens   []apigen.StaffGrantOpens `json:"opens"`
		Project string                   `json:"project"`
	}
)

// grantNames are the names of what grants mention, as the caller may be
// told them. One that cannot be read is left out, as one that is gone is.
type grantNames struct {
	people, tasks map[string]string
	things        *accessNames
}

func (s *Server) namesOfGrants(r *http.Request, c *caller, grants []staffaccess.Grant) grantNames {
	out := grantNames{people: map[string]string{}, tasks: map[string]string{}, things: newAccessNames(s, r, c)}
	var people, things []grn.GRN
	var tasks []string
	for _, g := range grants {
		people = append(people, g.AllowedBy)
		if !g.EndedBy.IsZero() {
			people = append(people, g.EndedBy)
		}
		for _, sc := range g.Scopes {
			if sc.Opens == staffaccess.Task {
				tasks = append(tasks, sc.Thing.Identifier)
			} else {
				things = append(things, sc.Thing)
			}
		}
	}
	slices.SortFunc(people, func(a, b grn.GRN) int { return strings.Compare(a.String(), b.String()) })
	if users, err := s.users.ListByGRNs(r.Context(), slices.Compact(people)); err == nil {
		for _, u := range users {
			out.people[u.GRN.String()] = naming.OfPerson(u.Nickname)
		}
	}
	_ = out.things.read(things)
	s.taskTitles(r, c, once(tasks), out.tasks)
	return out
}

func (n grantNames) person(g grn.GRN) *apigen.OrgPerson {
	if g.IsZero() {
		return nil
	}
	return &apigen.OrgPerson{Grn: g.String(), Name: optional(n.people[g.String()])}
}

func (n grantNames) thing(g grn.GRN) *string {
	if t := n.things.of(g); t.readable {
		return optional(t.name)
	}
	return nil
}

func (s *Server) grantsToAPI(r *http.Request, c *caller, grants []staffaccess.Grant) []apigen.StaffGrant {
	names := s.namesOfGrants(r, c, grants)
	out := make([]apigen.StaffGrant, len(grants))
	for i, g := range grants {
		out[i] = staffGrantToAPI(g, names)
	}
	return out
}

func staffGrantToAPI(g staffaccess.Grant, names grantNames) apigen.StaffGrant {
	started := g.StartedAt.UTC()
	out := apigen.StaffGrant{
		Id: g.ID, State: apigen.StaffGrantEnded, AllowedBy: names.person(g.AllowedBy), Reason: optional(g.Reason),
		StartedAt: &started, EndsAt: g.EndsAt.UTC(), EndedAt: utc(g.EndedAt), EndedBy: names.person(g.EndedBy),
	}
	if g.Active {
		out.State = apigen.StaffGrantActive
	}
	var (
		groups, projects []grn.GRN
		opens            = map[grn.GRN][]apigen.StaffGrantOpens{}
		tasks            []apigen.StaffGrantTask
	)
	for _, sc := range g.Scopes {
		if sc.Opens == staffaccess.Task {
			tasks = append(tasks, apigen.StaffGrantTask{Id: sc.Thing.Identifier, Title: optional(names.tasks[sc.Thing.String()])})
			continue
		}
		if opens[sc.Thing] == nil {
			if sc.Thing.ServiceType == org.ServiceTypeProject {
				projects = append(projects, sc.Thing)
			} else {
				groups = append(groups, sc.Thing)
			}
		}
		opens[sc.Thing] = append(opens[sc.Thing], apigen.StaffGrantOpens(sc.Opens))
	}
	for _, g := range groups {
		out.Groups = appended(out.Groups, grantGroup{Group: g.Identifier, Name: names.thing(g), Opens: opens[g]})
	}
	for _, p := range projects {
		out.Projects = appended(out.Projects, grantProject{Project: p.Identifier, Name: names.thing(p), Opens: opens[p]})
	}
	if len(tasks) > 0 {
		out.Tasks = &tasks
	}
	return out
}

// appended is list with one more at its end.
func appended[T any](list *[]T, one T) *[]T {
	if list == nil {
		list = &[]T{}
	}
	*list = append(*list, one)
	return list
}
