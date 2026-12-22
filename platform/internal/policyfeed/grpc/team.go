package grpc

import (
	"context"

	"google.golang.org/grpc/status"

	policyv1 "github.com/garamsh/garam-server/lib/policy-sdk-go/gen/garam/policy/v1"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// SendTeamLinks writes the policy of the role each team holds on its
// resource and removes the policies of the other roles, one policy of
// the policy service per role (ADR-0363). The policy is named by the
// role, the team and the resource (teamPolicy), so a grant removed is
// found by its name and needs no record of what was written before,
// and a grant written or removed again is no fault, as SendLinks's. A
// grant the service refuses with a code in permanentCodes is set aside
// after every role's policy of it is removed, as a member's is.
func (s *Sender) SendTeamLinks(
	ctx context.Context, links []policyfeed.TeamLink,
) ([]policyfeed.TeamLinkRefusal, error) {
	var refused []policyfeed.TeamLinkRefusal
	for _, l := range links {
		err := s.sendTeamLink(ctx, l)
		switch {
		case err == nil:
		case permanent(err):
			if err := s.denyTeamLink(ctx, l); err != nil {
				return nil, err
			}
			refused = append(refused, policyfeed.TeamLinkRefusal{
				Link: l, Code: status.Code(err).String(), Reason: err.Error(),
			})
		default:
			return nil, err
		}
	}
	return refused, nil
}

func (s *Sender) sendTeamLink(ctx context.Context, l policyfeed.TeamLink) error {
	var held org.Role
	if l.Role != "" {
		role, err := org.ParseGrantRole(l.Role)
		if err != nil {
			return errorx.Wrap(err, "team grant role", errorx.KindInternal)
		}
		held = role
	}
	resourceType, scope, err := teamGrantResource(l.Resource)
	if err != nil {
		return err
	}
	if held != "" {
		orgGRN, policy, err := teamPolicy(l, held)
		if err != nil {
			return err
		}
		err = s.writePolicy(ctx, orgGRN, policy, "team grant "+string(held), &policyv1.RoleLink{
			Role:      protoRole(held),
			Scope:     scope,
			Principal: &policyv1.EntityRef{Type: "Iam::Team", Id: l.Team},
			Resource:  &policyv1.EntityRef{Type: resourceType, Id: l.Resource},
		})
		if err != nil {
			return err
		}
	}
	for _, role := range roles {
		if role == held {
			continue
		}
		orgGRN, policy, err := teamPolicy(l, role)
		if err != nil {
			return err
		}
		if err := s.removePolicy(ctx, orgGRN, policy); err != nil {
			return err
		}
	}
	return nil
}

// denyTeamLink removes every role's policy of the grant, as denyLink
// does a member's.
func (s *Sender) denyTeamLink(ctx context.Context, l policyfeed.TeamLink) error {
	for _, role := range roles {
		orgGRN, policy, err := teamPolicy(l, role)
		if err != nil {
			return err
		}
		if err := s.removePolicy(ctx, orgGRN, policy); err != nil && !permanent(err) {
			return err
		}
	}
	return nil
}

// teamGrantResource is the entity type of a grant's resource and the
// scope the grant is linked in: an organization's, or a project's
// alone.
func teamGrantResource(resource string) (string, policyv1.RoleScope, error) {
	g, err := grn.Parse(resource)
	if err != nil {
		return "", 0, errorx.Wrap(err, "team grant resource", errorx.KindInternal)
	}
	switch g.ServiceType {
	case "org":
		return "Iam::Org", policyv1.RoleScope_ROLE_SCOPE_ORGANIZATION, nil
	case "project":
		return "Iam::Project", policyv1.RoleScope_ROLE_SCOPE_TEAM_OR_PROJECT, nil
	}
	return "", 0, errorx.New(errorx.KindInternal, "team grant resource is no organization or project")
}

// teamPolicy names the policy that holds a team's role on the grant's
// resource, and the organization it is written in: the team's.
func teamPolicy(l policyfeed.TeamLink, role org.Role) (grn.GRN, string, error) {
	team, err := grn.Parse(l.Team)
	if err != nil {
		return grn.GRN{}, "", errorx.Wrap(err, "team grant team", errorx.KindInternal)
	}
	resourceType, _, err := teamGrantResource(l.Resource)
	if err != nil {
		return grn.GRN{}, "", err
	}
	id := fieldedPolicyID("team", string(role), "Iam::Team", l.Team, resourceType, l.Resource)
	return grn.Org(team.Organization), grn.New(team.Organization, "policy", id).String(), nil
}
