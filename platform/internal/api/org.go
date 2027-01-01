package api

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// CreateOrg creates an organization and makes the caller its owner.
func (s *Server) CreateOrg(w http.ResponseWriter, r *http.Request) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.OrganizationCreate
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if body.Name == "" {
		writeError(w, errorx.New(errorx.KindInvalidArgument, "name is required"))
		return
	}
	id, err := randomHex(8)
	if err != nil {
		writeError(w, err)
		return
	}
	// Organizations are owned by the reserved root owner (ADR-0001).
	g := grn.Org(id)
	o := org.NewOrganization(g, body.Name)
	if err := s.orgs.CreateOrg(r.Context(), o, org.NewMembership(g, u.GRN, org.RoleOwner)); err != nil {
		writeError(w, err)
		return
	}
	// The organization's entities, the owner's role link and the
	// owner's own entity, whose parent the organization now is, are
	// marked by that write, and one wait covers them.
	if err := s.awaitMarks(r.Context(), g.String(),
		policyfeed.Entity{Type: policyfeed.OrgType, ID: g.String()},
		policyfeed.Entity{Type: policyfeed.OrgMembersType, ID: g.String()},
		roleLinkMark(g.String(), u.GRN.String()),
		policyfeed.Entity{Type: policyfeed.UserType, ID: u.GRN.String()}); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, orgToAPI(o))
}

// ListOrgs lists the caller's organizations.
func (s *Server) ListOrgs(w http.ResponseWriter, r *http.Request, params apigen.ListOrgsParams) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, listfilter.MaxPageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	orgs, err := s.orgs.ListOrgsByMember(r.Context(), u.GRN, p.Filter())
	if err != nil {
		writeError(w, err)
		return
	}
	orgs, next := listfilter.Cut(orgs, p, func(o *org.Organization) listfilter.Cursor { return listfilter.Cursor{ID: o.GRN.String()} })
	names := make([]grn.GRN, len(orgs))
	for i, o := range orgs {
		names[i] = o.GRN
	}
	roles, err := s.orgs.RolesByMember(r.Context(), u.GRN, names)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.OrganizationPage{Organizations: make([]apigen.Organization, 0, len(orgs)), NextPageToken: next}
	for _, o := range orgs {
		item := orgToAPI(o)
		// A membership that ended between the two reads has no role.
		if role, ok := roles[o.GRN]; ok {
			named := apigen.Role(role)
			item.Role = &named
		}
		out.Organizations = append(out.Organizations, item)
	}
	writeJSON(w, http.StatusOK, out)
}

// GetOrg returns an organization the caller belongs to.
func (s *Server) GetOrg(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	g := orgGRN(orgSlug)
	if err := s.authorize(r, g, u, org.ActionOrgRead); err != nil {
		writeError(w, err)
		return
	}
	o, err := s.orgs.GetOrg(r.Context(), g)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, orgToAPI(o))
}

// UpdateOrg renames an organization. Requires the admin role.
func (s *Server) UpdateOrg(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	u, err := s.manager(r)
	if err != nil {
		writeError(w, err)
		return
	}
	g := orgGRN(orgSlug)
	if err := s.authorize(r, g, u, org.ActionOrgEdit); err != nil {
		writeError(w, err)
		return
	}
	var body apigen.OrganizationPatch
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if body.Name != nil && *body.Name == "" {
		writeError(w, errorx.New(errorx.KindInvalidArgument, "name must not be empty"))
		return
	}
	patch := org.Patch{Name: body.Name, Errands: body.Errands, BotHosts: body.BotHosts, By: u.GRN}
	if body.BotInternet != nil {
		patch.BotInternet = optional(string(*body.BotInternet))
	}
	if err := org.CheckBotReach(patch.BotInternet, patch.BotHosts); err != nil {
		writeError(w, err)
		return
	}
	if body.CoworkDefaultRole != nil {
		role, err := cowork.ParseDefaultRole(string(*body.CoworkDefaultRole))
		if err != nil || *body.CoworkDefaultRole == "" {
			writeError(w, errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.default_role",
				"the default role is view, comment or edit", nil))
			return
		}
		patch.CoworkDefaultRole = optional(string(role))
	}
	o, err := s.orgs.UpdateOrg(r.Context(), g, patch)
	if err != nil {
		writeError(w, err)
		return
	}
	if patch.CoworkDefaultRole != nil {
		mark := policyfeed.Entity{Type: policyfeed.DocumentAccessType, ID: policyfeed.DocumentDefault + " " + g.String()}
		if err := s.awaitMarks(r.Context(), g.String(), mark); err != nil {
			writeError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, orgToAPI(o))
}

// removalWithin is how long one deletion waits for the organization's
// clusters to report their bots gone, and removalEvery how often it looks.
const (
	removalWithin = 20 * time.Second
	removalEvery  = 500 * time.Millisecond
)

// DeleteOrg deletes an organization as its owner was shown it. Requires
// the owner role. Its clusters are told to take their bots away first,
// which they can no longer be once it is gone (ADR-0422).
func (s *Server) DeleteOrg(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.DeleteOrgParams) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	g := orgGRN(orgSlug)
	if err := s.authorize(r, g, u, org.ActionOrgDelete); err != nil {
		writeError(w, err)
		return
	}
	erasing, err := s.orgs.Erasing(r.Context(), g)
	if err != nil {
		writeError(w, err)
		return
	}
	// One being erased is not taken back, so nothing is confirmed again.
	var removed []app.Removed
	if !erasing {
		if removed, err = s.beginErasing(r, u, g, params); err != nil {
			writeError(w, err)
			return
		}
	}
	if err := s.askToErase(r.Context(), g); err != nil {
		writeError(w, err)
		return
	}
	var raised *policyfeed.Raised
	if err := s.heldTo(r, g, func(r *http.Request) error {
		if err := s.mayDelete(r, g); err != nil {
			return err
		}
		ctx, collected := s.recording(r.Context())
		raised = collected
		return s.orgs.DeleteOrg(ctx, g)
	}); err != nil {
		// The pass may have finished it meanwhile, which is what was asked.
		if !s.gone(r.Context(), g) {
			writeError(w, err)
			return
		}
		raised = nil
	}
	if err := s.awaitRaised(r.Context(), raised, g.String()); err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitRemoved(r.Context(), removed...); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// beginErasing is what a deletion does before the services are asked: it
// ends what the organization's clusters and apps hold, and closes the
// organization for good. It answers what it removed.
func (s *Server) beginErasing(r *http.Request, u *user.User, g grn.GRN, params apigen.DeleteOrgParams) ([]app.Removed, error) {
	// Left out, nobody was shown anything the deletion reaches beyond the
	// caller.
	confirmed := org.Confirm(org.Reach{Members: []grn.GRN{u.GRN}}, nil)
	if params.Confirmation != nil {
		var err error
		if confirmed, err = org.ParseConfirmation(*params.Confirmation); err != nil {
			return nil, err
		}
	}
	if err := s.emptyOrg(r, g, confirmed); err != nil {
		return nil, err
	}
	// The clusters take their time, in which the caller may cease to be
	// an owner. What each step takes is not given back, so the right is
	// asked again before the next.
	if err := s.authorize(r, g, u, org.ActionOrgDelete); err != nil {
		return nil, err
	}
	// What the organization owns or installed ends through the app
	// lifecycle first, so the permits other organizations wrote for it
	// go with it and not only the rows that cascade (ADR-0192
	// decision 4).
	removed, err := s.endOrgApps(r.Context(), u.GRN, g)
	if err != nil {
		return nil, err
	}
	if s.connections != nil {
		if err := s.connections.DisconnectAll(r.Context(), g, u.GRN); err != nil {
			return nil, err
		}
	}
	return removed, s.heldTo(r, g, func(r *http.Request) error {
		if err := s.mayDelete(r, g); err != nil {
			return err
		}
		return s.orgs.BeginErasing(r.Context(), g, u.GRN)
	})
}

// emptyOrg begins the deletion of an organization where it is still what
// confirmed says, and has its clusters take away what garam declared on
// them. A place confirmed leaves is told too, and not waited for.
func (s *Server) emptyOrg(r *http.Request, orgGRN grn.GRN, confirmed org.Confirmation) error {
	ctx := r.Context()
	places, held := s.removal()
	if held {
		if _, err := places.Check(ctx, orgGRN, confirmed.Leaves); err != nil {
			return err
		}
	}
	if err := s.heldTo(r, orgGRN, func(r *http.Request) error {
		if err := s.mayDelete(r, orgGRN); err != nil {
			return err
		}
		return s.orgs.BeginDeletion(r.Context(), orgGRN, confirmed)
	}); err != nil {
		return err
	}
	if !held {
		return nil
	}
	return places.End(ctx, orgGRN, confirmed.Leaves)
}

// mayDelete asks whether the caller may delete the organization, for a
// write that is held to the answer.
func (s *Server) mayDelete(r *http.Request, orgGRN grn.GRN) error {
	u, err := s.manager(r)
	if err != nil {
		return err
	}
	return s.authorize(r, orgGRN, u, org.ActionOrgDelete)
}

// removal is the removal of what garam declared, and whether this server
// holds declarations at all.
func (s *Server) removal() (bot.Removal, bool) {
	if s.apps == nil || s.apps.declarations == nil {
		return bot.Removal{}, false
	}
	return bot.Removal{Store: s.apps.declarations, Within: removalWithin, Every: removalEvery}, true
}

// endOrgApps ends the apps and installations of the organization about
// to be deleted, and answers what it removed. A server without apps has
// none to end; one with apps and no policy service refuses, since the
// permits could not be taken.
func (s *Server) endOrgApps(ctx context.Context, actor, orgGRN grn.GRN) ([]app.Removed, error) {
	if s.apps == nil {
		return nil, nil
	}
	if s.policyRelay == nil {
		return nil, errorx.New(errorx.KindUnavailable, "policy service is not configured")
	}
	return s.lifecycle(s.apps).EndOrg(ctx, actor, orgGRN)
}

// GetOrgDeletionPreview answers what deleting the organization would
// destroy. Requires the owner role, which is the role DeleteOrg
// requires: the preview is authorized as the act it describes, so it
// tells nobody the size of an organization they could not delete.
//
// It reads and changes nothing. Each domain counts what it owns, and
// this handler composes the answers because the cascade crosses
// boundaries no one of them may reach across (ADR-0047). The counts
// are separate reads, so an organization written to while they run can
// answer from either side of that write; what the answer must not be
// is the length of a page, which is what a caller assembling this from
// its own lists would get.
func (s *Server) GetOrgDeletionPreview(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	g := orgGRN(orgSlug)
	if err := s.authorize(r, g, u, org.ActionOrgDelete); err != nil {
		writeError(w, err)
		return
	}
	// Membership is authorize's precondition and a membership row goes
	// with the organization, so reaching here is already proof the
	// organization existed: an organization that does not exist has no
	// members and is refused above, which is the same answer a
	// non-member gets (ADR-0011). Nothing below can answer a page of
	// zeros for an organization that is not there.
	ctx := r.Context()
	contents, err := s.orgs.CountOrgContents(ctx, g)
	if err != nil {
		writeError(w, err)
		return
	}
	bots, err := s.bots.CountByOrg(ctx, g)
	if err != nil {
		writeError(w, err)
		return
	}
	operators, err := s.operators.CountByOrg(ctx, g)
	if err != nil {
		writeError(w, err)
		return
	}
	// The policy service owns policies and the relay returns the
	// organization's whole list rather than a page, so its length is
	// the count.
	if s.policyRelay == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "policy service is not configured"))
		return
	}
	policies, err := s.policyRelay.List(ctx, u.GRN, g)
	if err != nil {
		writeError(w, err)
		return
	}
	beyond, err := s.deletionBeyond(ctx, g)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.OrgDeletionPreview{
		Apps: beyond.Apps, Clusters: beyond.Clusters, OrdersKept: beyond.OrdersKept, Confirmation: beyond.Confirmation,
		Counts: apigen.OrgDeletionCounts{
			Groups:      contents.Groups,
			Projects:    contents.Projects,
			Members:     contents.Members,
			Invitations: contents.Invitations,
			Policies:    len(policies),
			Bots:        bots.Bots,
			Operators:   operators,
			Documents:   contents.Documents,
			Files:       contents.Files,
		},
	})
}

// deletionBeyond reads what a deletion reaches outside the organization:
// where its apps are installed, the clusters that run its bots and the
// orders others keep, and the confirmation that stands for them.
func (s *Server) deletionBeyond(ctx context.Context, orgGRN grn.GRN) (apigen.OrgDeletionPreview, error) {
	out := apigen.OrgDeletionPreview{Apps: []apigen.OrgDeletionApp{}, Clusters: []apigen.OrgDeletionCluster{}}
	reach, err := s.orgs.DeletionReach(ctx, orgGRN)
	if err != nil {
		return out, err
	}
	at := map[grn.GRN]int{}
	for _, i := range reach.Installed {
		n, seen := at[i.App]
		if !seen {
			n = len(out.Apps)
			at[i.App] = n
			out.Apps = append(out.Apps, apigen.OrgDeletionApp{Name: i.Name})
		}
		out.Apps[n].Organizations++
		out.Apps[n].BotsLeft += i.Bots
	}
	var silent []grn.GRN
	if places, held := s.removal(); held {
		running, err := places.Store.PlacesRunning(ctx, orgGRN)
		if err != nil {
			return out, err
		}
		for _, p := range running {
			out.Clusters = append(out.Clusters, apigen.OrgDeletionCluster{Name: p.Name, Bots: p.Bots, Reachable: p.Reachable})
			if !p.Reachable {
				silent = append(silent, p.Instance)
			}
		}
	}
	if s.market != nil {
		if out.OrdersKept, err = s.market.OrdersOfOthers(ctx, orgGRN); err != nil {
			return out, err
		}
	}
	out.Confirmation = org.Confirm(reach, silent).String()
	return out, nil
}

// ListOrgMembers lists an organization's members. Requires the member
// role.
func (s *Server) ListOrgMembers(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	g := orgGRN(orgSlug)
	if err := s.authorize(r, g, u, org.ActionOrgMemberList); err != nil {
		writeError(w, err)
		return
	}
	members, err := s.orgs.ListMembers(r.Context(), g)
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := s.membersToAPI(r.Context(), members)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// nicknamesOf resolves the members' display names in one query, keyed
// by user GRN. A user deleted between the two reads is absent from the
// map: the reads are not atomic, and the delete cascades the
// membership away by the next request.
func (s *Server) nicknamesOf(ctx context.Context, members []*org.Membership) (map[string]*string, error) {
	grns := make([]grn.GRN, 0, len(members))
	for _, m := range members {
		grns = append(grns, m.User)
	}
	users, err := s.users.ListByGRNs(ctx, grns)
	if err != nil {
		return nil, err
	}
	byGRN := make(map[string]*string, len(users))
	for _, u := range users {
		nickname := u.Nickname
		byGRN[u.GRN.String()] = &nickname
	}
	return byGRN, nil
}

// authorize enforces the action on the org itself.
func (s *Server) authorize(r *http.Request, orgGRN grn.GRN, u *user.User, action string) error {
	return s.authorizeOn(r, orgGRN, orgGRN, u, action)
}

// authorizeOn enforces the action on target, a resource of orgGRN.
// Org membership is the precondition; non-members and denied actions
// both yield 403. Role grants: authz.md §Role-derived statements.
//
// Both GRNs are validated first: the target's here, the org's in
// callerIn.
func (s *Server) authorizeOn(r *http.Request, orgGRN, target grn.GRN, u *user.User, action string) error {
	_, err := s.authorizedCaller(r, orgGRN, target, u, action)
	return err
}

// authorizedCaller enforces action on target as authorizeOn does and
// answers the caller it resolved, so a list can ask about each of its
// objects for the same caller without resolving it again.
func (s *Server) authorizedCaller(r *http.Request, orgGRN, target grn.GRN, u *user.User, action string) (*caller, error) {
	return s.admitted(r, orgGRN, target, u, action, "")
}

// authorizeBeside is authorizeOn for a part asked beside the action the
// operation already asked: before is that action, which a policy
// version stored before the division is asked by (ADR-0473 decision
// 18).
func (s *Server) authorizeBeside(
	r *http.Request, orgGRN, target grn.GRN, u *user.User, action, before string,
) error {
	_, err := s.admitted(r, orgGRN, target, u, action, before)
	return err
}

func (s *Server) admitted(
	r *http.Request, orgGRN, target grn.GRN, u *user.User, action, before string,
) (*caller, error) {
	if err := target.Validate(); err != nil {
		return nil, err
	}
	if u.Errand != nil {
		// An errand is for its pages, which mayAsked decides, and for
		// nothing else of the organization.
		return nil, identity.ErrInsufficientScope
	}
	c, err := s.callerIn(r, orgGRN, u)
	if err != nil {
		return nil, err
	}
	if !u.OnBehalfOf.IsZero() {
		// A bot's delegated token is held to what it was asked for
		// (ADR-0374 decision 2).
		if err := identity.RequireScope(u.Scope, action); err != nil {
			return nil, err
		}
	}
	q := questionOf(r, c, target, action, nil)
	q.AskedBefore = before
	decision, err := s.evaluate(r, q)
	if err != nil {
		return nil, err
	}
	if !decision.Allowed {
		return nil, s.denial(r, c, orgGRN, target, action)
	}
	return c, nil
}

// authorizeOverMember is what granting or touching a role above member
// takes, asked of a caller authorize has already admitted:
// iam:org.update, with the organization's permits left out, so only a
// role answers it and a permit of an invitation or member action
// reaches members alone.
func (s *Server) authorizeOverMember(r *http.Request, orgGRN grn.GRN, u *user.User) error {
	c, err := s.callerIn(r, orgGRN, u)
	if err != nil {
		return err
	}
	if !u.OnBehalfOf.IsZero() {
		if err := identity.RequireScope(u.Scope, org.ActionOrgUpdate); err != nil {
			return err
		}
	}
	q := partiesOf(c.user)
	q.Action, q.Resource, q.WithoutPermits = org.ActionOrgUpdate, orgGRN, true
	allowed, err := s.decides(r, q)
	if err != nil {
		return err
	}
	if !allowed {
		return errorx.New(errorx.KindPermissionDenied, "insufficient role")
	}
	return nil
}

// denial is the error a denied question answers. A resource of the
// organization that does not exist answers not found when the service
// allows the caller the action on the organization, and permission
// denied otherwise, so a caller who may act on every resource of its
// organization is told a missing one is missing and not refused; a
// resource that exists keeps the service's refusal (ADR-0171 item 8).
// Whether the resource exists is read only after a denial.
func (s *Server) denial(r *http.Request, c *caller, orgGRN, target grn.GRN, action string) error {
	denied := errorx.New(errorx.KindPermissionDenied, "insufficient role")
	if target.ServiceType == serviceTypeDocument && target != orgGRN {
		return s.pageDenial(r, c, orgGRN, target, action, denied)
	}
	found, err := s.resourceExists(r.Context(), orgGRN, target)
	if err != nil {
		return err
	}
	if found {
		return denied
	}
	onOrg, err := s.allows(r, c, orgGRN, action)
	if err != nil {
		return err
	}
	if !onOrg {
		return denied
	}
	return errorx.New(errorx.KindNotFound, "resource not found")
}

// pageDenial is the error a denied question on a page answers. A page
// the caller may not read answers not found, as a page that is not there
// does, so a refusal does not tell a caller that a page exists; one they
// may read but not act on is refused (ADR-0373).
func (s *Server) pageDenial(r *http.Request, c *caller, orgGRN, target grn.GRN, action string, denied error) error {
	missing := errorx.New(errorx.KindNotFound, "resource not found")
	found, err := s.resourceExists(r.Context(), orgGRN, target)
	if err != nil {
		return err
	}
	if action == org.ActionDocumentRead {
		return missing
	}
	// The question is asked whether or not the page is there, so a page
	// the caller may not read and an ID that names none cost the same
	// number of questions to the policy service, and its latency does
	// not tell them apart.
	readable, err := s.allows(r.WithContext(policydecision.AsProbe(r.Context())), c, target, org.ActionDocumentRead)
	if err != nil {
		return err
	}
	if !found {
		return missing
	}
	if !readable {
		return missing
	}
	return denied
}

// resourceExists reports whether target, a resource of orgGRN, is
// stored. It is the one place that names how each kind of resource an
// enforcement call site asks about is looked up. The organization
// itself is held by the caller's membership; a policy is asked on its
// organization (askedOn), so its denial is the organization's and a
// missing policy is not told apart here.
func (s *Server) resourceExists(ctx context.Context, orgGRN, target grn.GRN) (bool, error) {
	if target == orgGRN {
		return true, nil
	}
	var err error
	switch target.ServiceType {
	case org.ServiceTypeGroup:
		_, err = s.orgs.GetGroup(ctx, target)
	case org.ServiceTypeProject:
		_, err = s.orgs.GetProject(ctx, target)
	case bot.ServiceType:
		_, err = s.bots.Get(ctx, target)
	case serviceTypePolicy:
		return true, nil
	case serviceTypeDocument:
		if s.cowork == nil {
			return false, nil
		}
		_, err = s.cowork.Node(ctx, orgGRN, target.Identifier)
	case app.InstallationType:
		if s.apps == nil {
			return false, nil
		}
		_, err = s.apps.records.GetInstallation(ctx, target)
	case app.InstanceType:
		if s.apps == nil {
			return false, nil
		}
		_, err = s.apps.records.GetInstance(ctx, target)
	default:
		return false, errorx.New(errorx.KindInternal, "no lookup for resource kind "+target.ServiceType)
	}
	if errorx.IsKind(err, errorx.KindNotFound) {
		return false, nil
	}
	return err == nil, err
}

// caller is what every check of one user inside one org shares: the
// membership every check requires.
type caller struct {
	org  grn.GRN
	user *user.User
}

// callerIn is who u is in the organization. Every route of an
// organization's Cowork comes through here, and is refused while the
// organization has Cowork off (garam ADR-0475 decision 16); whoever is
// not of the organization is not told whether it is.
func (s *Server) callerIn(r *http.Request, orgGRN grn.GRN, u *user.User) (*caller, error) {
	c, err := s.memberIn(r, orgGRN, u)
	if err != nil || !ofCowork(r.Pattern) {
		return c, err
	}
	err = s.requireCowork(r.Context(), orgGRN)
	if errors.Is(err, orgservice.ErrOff) {
		memory, failed := s.ofBotMemory(r, orgGRN)
		switch {
		case failed != nil:
			err = failed
		case memory:
			err = nil
		}
	}
	return c, err
}

// memberIn resolves u inside orgGRN. A non-member is refused, since
// membership is the precondition of every check.
func (s *Server) memberIn(r *http.Request, orgGRN grn.GRN, u *user.User) (*caller, error) {
	if err := orgGRN.Validate(); err != nil {
		return nil, err
	}
	if !u.OnBehalfOf.IsZero() && u.GRN.Organization != orgGRN.Identifier {
		// A bot's delegated token is for the bot's own organization's
		// routes alone, whichever organization its owner is in
		// (ADR-0374 decision 2).
		return nil, errorx.New(errorx.KindPermissionDenied, "not a member of this org")
	}
	if u.Errand != nil && u.Errand.Org != orgGRN {
		return nil, identity.ErrInsufficientScope
	}
	if isRegisteredBot(u) {
		// A registered bot belongs to the one organization that holds
		// it, and holds no membership: the policy service decides what
		// it does there (ADR-0275).
		if u.GRN.Organization != orgGRN.Identifier {
			return nil, errorx.New(errorx.KindPermissionDenied, "not a member of this org")
		}
		return &caller{org: orgGRN, user: u}, nil
	}
	_, err := s.orgs.GetMember(r.Context(), orgGRN, u.GRN)
	if errorx.IsKind(err, errorx.KindNotFound) {
		return nil, errorx.New(errorx.KindPermissionDenied, "not a member of this org")
	}
	if err != nil {
		return nil, err
	}
	return &caller{org: orgGRN, user: u}, nil
}

// allows asks the policy service whether c may take action on target,
// a validated resource of c's org. The question is a probe where the
// request's context was marked by policydecision.AsProbe: a denial
// nobody acts on is not recorded as an attempt (ADR-0148 item 2). An
// error of the service is unavailable, never an allow (ADR-0168
// item 7).
func (s *Server) allows(r *http.Request, c *caller, target grn.GRN, action string) (bool, error) {
	d, err := s.asks(r, c, target, action)
	return d.Allowed, err
}

// asks is allows with the service's whole decision, the reasons it
// names included. The explanation reads them, and a pair's decision is
// the one question allows asks.
func (s *Server) asks(r *http.Request, c *caller, target grn.GRN, action string) (policydecision.Decision, error) {
	return s.asksIn(r, c, target, action, nil)
}

// asksIn is asks of a question that carries a context.
func (s *Server) asksIn(r *http.Request, c *caller, target grn.GRN, action string, context map[string]string) (policydecision.Decision, error) {
	return s.evaluate(r, questionOf(r, c, target, action, context))
}

// questionOf is the question enforcement puts about c's action on
// target.
func questionOf(r *http.Request, c *caller, target grn.GRN, action string, context map[string]string) policydecision.Question {
	q := partiesOf(c.user)
	q.Action, q.Resource, q.Probe, q.Context = action, askedOn(target), policydecision.IsProbe(r.Context()), context
	q.WithoutPermits = actionRules[action].withoutPermits
	return q
}

// partiesOf is who a question about u is asked of: u itself, or, for a
// bot acting by a delegated token, the owner it acts for as the
// subject with the bot as the actor, which the policy service allows
// only where it allows both (ADR-0374 decision 4).
// A personal bot with its own credential on a Cowork route is asked of
// the same way, by [user.User.Owner].
func partiesOf(u *user.User) policydecision.Question {
	owner := cmp.Or(u.OnBehalfOf, u.Owner)
	if owner.IsZero() {
		return policydecision.Question{Subject: u.GRN}
	}
	return policydecision.Question{Subject: owner, Actor: u.GRN}
}

// askedOn is the resource the policy service is asked about for a
// question on target. The service holds no entity for a policy, so it
// decides a write to one, and a read of it, as the action on the
// policy's organization (policy_write.rs); a question whose resource
// is a policy is asked there too, which is what every route, check and
// explanation that names a policy takes (ADR-0171 item 7).
func askedOn(target grn.GRN) grn.GRN {
	if target.ServiceType == serviceTypePolicy {
		return grn.Org(target.Organization)
	}
	return target
}

// decides asks the policy service one question and answers whether it
// allows it.
func (s *Server) decides(r *http.Request, q policydecision.Question) (bool, error) {
	d, err := s.evaluate(r, q)
	return d.Allowed, err
}

// evaluate asks the policy service one question, and asks it again where
// it was allowed before the service knew of what a request that manages
// an organization names (orgfence.Fence.Allowed). An error of the
// service is unavailable, never a decision, but for its refusal of a
// bot that garam does not hold as the one's it acts for either.
func (s *Server) evaluate(r *http.Request, q policydecision.Question) (policydecision.Decision, error) {
	d, err := s.decisions.Evaluate(r.Context(), q)
	if err != nil {
		return policydecision.Decision{}, s.issuer.Undecided(r.Context(), q, err)
	}
	if d.Allowed && s.fence != nil {
		again, err := s.fence.Allowed(r.Context())
		if err != nil {
			return policydecision.Decision{}, err
		}
		if again {
			return s.evaluate(r, q)
		}
	}
	return d, nil
}

// orgGRN builds the GRN for an org identifier from an API path.
func orgGRN(slug string) grn.GRN {
	return grn.Org(slug)
}

func orgToAPI(o *org.Organization) apigen.Organization {
	out := apigen.Organization{
		Grn:       o.GRN.String(),
		Name:      o.Name,
		CreatedAt: o.CreatedAt,
		Errands:   &o.Errands,
	}
	if o.BotInternet != "" {
		internet := apigen.BotInternet(o.BotInternet)
		hosts := apigen.BotHosts(append([]string{}, o.BotHosts...))
		out.BotInternet, out.BotHosts = &internet, &hosts
	}
	if o.CoworkDefaultRole != "" {
		role := apigen.CoworkDefaultRole(o.CoworkDefaultRole)
		out.CoworkDefaultRole = &role
	}
	return out
}

// memberToAPI renders a Membership. nickname is nil when the member's
// user row could not be resolved.
func memberToAPI(m *org.Membership, nickname *string) apigen.Member {
	out := apigen.Member{
		UserGrn:     m.User.String(),
		Nickname:    nickname,
		Role:        apigen.Role(m.Role),
		Since:       m.CreatedAt,
		SuspendedAt: m.SuspendedAt,
	}
	if m.InvitedBy != nil {
		by := m.InvitedBy.String()
		out.InvitedBy = &by
	}
	return out
}

// UpdateOrgMember changes a member's role. Requires
// iam:org.member-role; an administrator's evidence where the member
// holds or is given a role above member; and iam:org.delete where the
// change grants ownership or takes it from an owner, so an
// administrator cannot reach an owner (ADR-0241).
func (s *Server) UpdateOrgMember(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, memberGRN apigen.MemberGrn) {
	u, err := s.manager(r)
	if err != nil {
		writeError(w, err)
		return
	}
	g := orgGRN(orgSlug)
	if err := s.authorize(r, g, u, org.ActionOrgMemberRole); err != nil {
		writeError(w, err)
		return
	}
	target, err := grn.Parse(memberGRN)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.restsOn(r, target); err != nil {
		writeError(w, err)
		return
	}
	var body apigen.MemberUpdate
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	role, err := org.ParseRole(string(body.Role))
	if err != nil {
		writeError(w, err)
		return
	}
	cur, err := s.orgs.GetMember(r.Context(), g, target)
	if err != nil {
		writeError(w, err)
		return
	}
	if cur.Role != org.RoleMember || role != org.RoleMember {
		if err := s.authorizeOverMember(r, g, u); err != nil {
			writeError(w, err)
			return
		}
	}
	if cur.Role == org.RoleOwner || role == org.RoleOwner {
		if err := s.authorize(r, g, u, org.ActionOwnerManage); err != nil {
			writeError(w, err)
			return
		}
	}
	m, err := s.orgs.SetMemberRole(r.Context(), g, target, role, cur.Role)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitMarks(r.Context(), g.String(), roleLinkMark(g.String(), target.String())); err != nil {
		writeError(w, err)
		return
	}
	out, err := s.membersToAPI(r.Context(), []*org.Membership{m})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out[0])
}

// SuspendOrgMember sets a member's access aside while they keep their
// role, teams and projects. Requires iam:org.member-suspend,
// an administrator's evidence where the member is above the member
// role, and iam:org.delete where they are an owner, as removing one
// does (ADR-0366). A caller cannot suspend themselves, and the last
// owner who is not suspended cannot be suspended.
func (s *Server) SuspendOrgMember(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, memberGRN apigen.MemberGrn) {
	s.changeSuspension(w, r, orgSlug, memberGRN, true)
}

// ResumeOrgMember gives a suspended member their access back, asking
// what suspending one asks.
func (s *Server) ResumeOrgMember(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, memberGRN apigen.MemberGrn) {
	s.changeSuspension(w, r, orgSlug, memberGRN, false)
}

// changeSuspension suspends or resumes a member and answers the
// membership as it now stands, once the policy service holds the
// change: the role link, the member's place under the organization's
// members and its teams, and the bots they registered.
func (s *Server) changeSuspension(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, memberGRN apigen.MemberGrn, suspend bool) {
	u, err := s.manager(r)
	if err != nil {
		writeError(w, err)
		return
	}
	g := orgGRN(orgSlug)
	if err := s.authorize(r, g, u, org.ActionOrgMemberSuspend); err != nil {
		writeError(w, err)
		return
	}
	target, err := grn.Parse(memberGRN)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.restsOn(r, target); err != nil {
		writeError(w, err)
		return
	}
	if suspend && target == u.GRN {
		writeError(w, org.ErrSuspendSelf)
		return
	}
	cur, err := s.orgs.GetMember(r.Context(), g, target)
	if err != nil {
		writeError(w, err)
		return
	}
	if cur.Role != org.RoleMember {
		if err := s.authorizeOverMember(r, g, u); err != nil {
			writeError(w, err)
			return
		}
	}
	if cur.Role == org.RoleOwner {
		if err := s.authorize(r, g, u, org.ActionOwnerManage); err != nil {
			writeError(w, err)
			return
		}
	}
	ctx, raised := s.recording(r.Context())
	change := s.orgs.ResumeMember
	if suspend {
		change = s.orgs.SuspendMember
	}
	m, err := change(ctx, g, target, cur.Role)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitRaised(r.Context(), raised, g.String()); err != nil {
		writeError(w, err)
		return
	}
	out, err := s.membersToAPI(r.Context(), []*org.Membership{m})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out[0])
}

// RemoveOrgMember removes a member from the organization. Requires
// iam:org.member-remove, an administrator's evidence where the member
// is above the member role, and iam:org.delete where they are an owner.
func (s *Server) RemoveOrgMember(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, memberGRN apigen.MemberGrn) {
	u, err := s.manager(r)
	if err != nil {
		writeError(w, err)
		return
	}
	g := orgGRN(orgSlug)
	if err := s.authorize(r, g, u, org.ActionOrgMemberRemove); err != nil {
		writeError(w, err)
		return
	}
	target, err := grn.Parse(memberGRN)
	if err != nil {
		writeError(w, err)
		return
	}
	cur, err := s.orgs.GetMember(r.Context(), g, target)
	if err != nil {
		writeError(w, err)
		return
	}
	if cur.Role != org.RoleMember {
		if err := s.authorizeOverMember(r, g, u); err != nil {
			writeError(w, err)
			return
		}
	}
	if cur.Role == org.RoleOwner {
		if err := s.authorize(r, g, u, org.ActionOwnerManage); err != nil {
			writeError(w, err)
			return
		}
	}
	s.removeMember(w, r, g, target, cur.Role)
}

// LeaveOrg removes the caller from the organization. It asks for
// membership alone: every role holds iam:org.read.
func (s *Server) LeaveOrg(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	u, err := s.manager(r)
	if err != nil {
		writeError(w, err)
		return
	}
	g := orgGRN(orgSlug)
	if err := s.authorize(r, g, u, org.ActionOrgRead); err != nil {
		writeError(w, err)
		return
	}
	s.removeMember(w, r, g, u.GRN, "")
}

// removeMember ends the membership and waits for the policy service to
// drop the member's role link and group memberships, and the bots they
// registered, which the membership takes with it (ADR-0309).
func (s *Server) removeMember(w http.ResponseWriter, r *http.Request, g, target grn.GRN, authorizedAs org.Role) {
	ctx, raised := s.recording(r.Context())
	if err := s.orgs.RemoveMember(ctx, g, target, authorizedAs); err != nil {
		writeError(w, err)
		return
	}
	marks := append([]policyfeed.Entity{roleLinkMark(g.String(), target.String())}, memberMark(target)...)
	if err := s.awaitMarks(r.Context(), g.String(), marks...); err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitRaised(r.Context(), raised, g.String()); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// TransferOrgOwnership swaps the caller's ownership with another
// member's role. Requires iam:org.delete.
func (s *Server) TransferOrgOwnership(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	u, err := s.manager(r)
	if err != nil {
		writeError(w, err)
		return
	}
	g := orgGRN(orgSlug)
	if err := s.authorize(r, g, u, org.ActionOwnerManage); err != nil {
		writeError(w, err)
		return
	}
	var body apigen.OwnershipTransfer
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	to, err := grn.Parse(body.To)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.restsOn(r, to); err != nil {
		writeError(w, err)
		return
	}
	if to == u.GRN {
		writeError(w, errorx.New(errorx.KindInvalidArgument, "ownership is handed to another member"))
		return
	}
	if err := s.orgs.TransferOwnership(r.Context(), g, u.GRN, to); err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitMarks(r.Context(), g.String(),
		roleLinkMark(g.String(), u.GRN.String()), roleLinkMark(g.String(), to.String())); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
