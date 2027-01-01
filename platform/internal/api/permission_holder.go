package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// maxHolderCandidates bounds one page of listPermissionHolders: each
// candidate costs the service one check, as one pair of
// checkPermissions does, and the bound is the same.
const maxHolderCandidates = maxPermissionChecks

// ListPermissionHolders answers which members and bots of the org
// the policy service allows the action on the resource, a page of
// candidates at a time, each asked as enforcement asks it, as a probe.
// Requires iam:org.member-list; bots are asked only where the caller
// also holds iam:bot.read.
func (s *Server) ListPermissionHolders(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListPermissionHoldersParams) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	check, err := permissionPair(params.Action, params.ResourceType, params.ResourceId)
	if err != nil {
		writeError(w, err)
		return
	}
	target, err := permissionTarget(orgSlug, check)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, maxHolderCandidates)
	if err != nil {
		writeError(w, err)
		return
	}
	g := orgGRN(orgSlug)
	c, err := s.callerIn(r, g, u)
	if err != nil {
		writeError(w, err)
		return
	}
	// The check authorize makes for listOrgMembers, on the caller
	// already resolved.
	lists, err := s.allows(r, c, g, org.ActionOrgMemberList)
	if err != nil {
		writeError(w, err)
		return
	}
	if !lists {
		writeError(w, errorx.New(errorx.KindPermissionDenied, "insufficient role"))
		return
	}
	if org.IsAction(check.Action) && !byCheckAlone(check.Action, check.Resource) {
		writeError(w, errorx.New(errorx.KindInvalidArgument, check.Action+" is decided at its operation, not by the engine alone"))
		return
	}
	// The page lists the candidates the caller may see and nobody acts
	// on an answer, so each question after the list check is a probe
	// (ADR-0148 item 2).
	r = r.WithContext(policydecision.AsProbe(r.Context()))
	candidates, err := s.holderCandidates(r, c)
	if err != nil {
		writeError(w, err)
		return
	}
	candidates, err = candidatesAfter(candidates, p.After)
	if err != nil {
		writeError(w, err)
		return
	}
	answer := apigen.PermissionHolders{Holders: []apigen.PermissionHolder{}}
	// An action garam does not define is held by no one, as
	// checkPermissions denies it to everyone.
	if !org.IsAction(check.Action) {
		writeJSON(w, http.StatusOK, answer)
		return
	}
	candidates, answer.NextPageToken = listfilter.Cut(candidates, p, holderCandidate.cursor)
	if answer.Holders, err = s.holdersAmong(r, candidates, target, partsAsked(check.Action, check.Resource)); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, answer)
}

// The kinds a candidate's cursor names, in the order the candidates
// come.
const (
	holderKindMember = "member"
	holderKindBot    = "bot"
)

// cursor names a candidate by its kind, which orders the members
// before the bots, and its GRN, which orders each kind.
func (c holderCandidate) cursor() listfilter.Cursor {
	if c.member != nil {
		return listfilter.Cursor{Key: holderKindMember, ID: c.grn.String()}
	}
	return listfilter.Cursor{Key: holderKindBot, ID: c.grn.String()}
}

// candidatesAfter answers the candidates that come after the one after
// names, refusing a cursor that names no kind with ErrToken. The named
// candidate is found where it still is; one gone since its page is
// passed by comparing GRNs.
func candidatesAfter(candidates []holderCandidate, after listfilter.Cursor) ([]holderCandidate, error) {
	if after.IsZero() {
		return candidates, nil
	}
	rank := map[string]int{holderKindMember: 0, holderKindBot: 1}
	at, ok := rank[after.Key]
	if !ok {
		return nil, listfilter.ErrToken
	}
	for i, c := range candidates {
		if c.cursor() == after {
			return candidates[i+1:], nil
		}
	}
	for i, c := range candidates {
		cur := c.cursor()
		if rank[cur.Key] > at || (rank[cur.Key] == at && cur.ID > after.ID) {
			return candidates[i:], nil
		}
	}
	return nil, nil
}

// holderCandidate is one principal a page may ask about: a member, or
// a bot where member is nil.
type holderCandidate struct {
	grn    grn.GRN
	member *org.Membership
}

// holderCandidates is the org's members in ascending GRN order, then,
// where c may read bots, its bots in the same order.
func (s *Server) holderCandidates(r *http.Request, c *caller) ([]holderCandidate, error) {
	members, err := s.orgs.ListMembers(r.Context(), c.org)
	if err != nil {
		return nil, err
	}
	candidates := make([]holderCandidate, 0, len(members))
	for _, m := range members {
		candidates = append(candidates, holderCandidate{grn: m.User, member: m})
	}
	readsBots, err := s.allows(r, c, c.org, org.ActionBotRead)
	if err != nil || !readsBots {
		return candidates, err
	}
	bots, err := s.bots.ListByOrg(r.Context(), c.org, listfilter.Filter{})
	if err != nil {
		return nil, err
	}
	for _, a := range bots {
		candidates = append(candidates, holderCandidate{grn: a.GRN})
	}
	return candidates, nil
}

// holdersAmong asks the policy service about each candidate and
// answers those it allows. A member whose user row is gone by now holds
// nothing: the delete cascades the membership away.
func (s *Server) holdersAmong(r *http.Request, candidates []holderCandidate, target grn.GRN, actions []string) ([]apigen.PermissionHolder, error) {
	var userGRNs []grn.GRN
	for _, cand := range candidates {
		if cand.member != nil {
			userGRNs = append(userGRNs, cand.grn)
		}
	}
	users, err := s.users.ListByGRNs(r.Context(), userGRNs)
	if err != nil {
		return nil, err
	}
	byGRN := make(map[grn.GRN]*user.User, len(users))
	for _, u := range users {
		byGRN[u.GRN] = u
	}
	holders := []apigen.PermissionHolder{}
	for _, cand := range candidates {
		holder := apigen.PermissionHolder{Type: apigen.HolderBot, Grn: cand.grn.String()}
		if cand.member != nil {
			u, ok := byGRN[cand.grn]
			if !ok {
				continue
			}
			nickname := u.Nickname
			holder.Type, holder.Nickname = apigen.HolderUser, &nickname
		}
		allowed := true
		for _, action := range actions {
			var err error
			if allowed, err = s.decides(r, policydecision.Question{
				Subject: cand.grn, Action: action, Resource: target, Probe: true,
				WithoutPermits: actionRules[action].withoutPermits,
			}); err != nil {
				return nil, err
			}
			if !allowed {
				break
			}
		}
		if allowed {
			holders = append(holders, holder)
		}
	}
	return holders, nil
}
