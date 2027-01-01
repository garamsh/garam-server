package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// authorizeIdentity is what giving a machine's identity takes, asked of
// a caller authorize has already admitted (ADR-0473 decision 4): where
// the caller may not already do what the identity holds here, the right
// to write permits too. It holds given, and what a permit that names
// one of identities gives.
func (s *Server) authorizeIdentity(
	r *http.Request, orgGRN grn.GRN, u *user.User, given []policyrelay.Given, identities ...grn.GRN,
) error {
	if err := s.restsOn(r, identities...); err != nil {
		return err
	}
	if s.policyRelay == nil {
		return errorx.New(errorx.KindUnavailable, "policy service is not configured")
	}
	c, err := s.callerIn(r, orgGRN, u)
	if err != nil {
		return err
	}
	asker := partiesOf(c.user)
	var at namedAt
	if len(given) > 0 {
		at.permits = append(at.permits, policyrelay.Named{Gives: given})
	}
	for _, identity := range identities {
		naming, guarded, err := s.policyRelay.Naming(r.Context(), orgGRN, identity, partyGRNs(asker)...)
		if err != nil {
			return err
		}
		at.guarded = at.guarded || guarded
		for _, p := range naming {
			if p.Body.Kind == policyrelay.KindPermit {
				at.permits = append(at.permits, p)
			}
		}
	}
	holds, err := s.holdsGiven(r.Context(), asker, orgGRN, at)
	if err != nil || holds {
		return err
	}
	return s.authorizeByRole(r, orgGRN, u, org.ActionPermitWrite)
}

// onOrganization are actions an identity holds on the organization
// itself rather than by a permit somebody wrote.
func onOrganization[A ~string](orgGRN grn.GRN, actions []A) []policyrelay.Given {
	given := make([]policyrelay.Given, len(actions))
	for i, action := range actions {
		given[i] = policyrelay.Given{Action: string(action), Resource: orgGRN}
	}
	return given
}

// authorizeInstallation is authorizeIdentity for what signs in as the
// installation or inside it: it holds the actions its owner accepted.
func (s *Server) authorizeInstallation(
	r *http.Request, orgGRN grn.GRN, u *user.User, installation *app.Installation, others ...grn.GRN,
) error {
	return s.authorizeIdentity(r, orgGRN, u, onOrganization(orgGRN, installation.AcceptedActions),
		append([]grn.GRN{installation.GRN}, others...)...)
}

// authorizeAppKey is authorizeIdentity for a key of the app: it holds
// what the app holds in this organization, by itself and by its
// installation here.
func (s *Server) authorizeAppKey(
	r *http.Request, orgGRN grn.GRN, u *user.User, stores *appStores, a *app.App,
) error {
	g, err := app.InstallationGRN(orgGRN, a.Slug)
	if err != nil {
		return err
	}
	installation, err := stores.records.GetInstallation(r.Context(), g)
	if errors.Is(err, app.ErrInstallationNotFound) {
		return s.authorizeIdentity(r, orgGRN, u, nil, a.GRN)
	}
	if err != nil {
		return err
	}
	return s.authorizeInstallation(r, orgGRN, u, installation, a.GRN)
}

// authorizeOperatorKey is authorizeIdentity for a key of the hosted
// operator: it holds what its current delegation grants.
func (s *Server) authorizeOperatorKey(r *http.Request, orgGRN grn.GRN, u *user.User, hosted grn.GRN) error {
	var held []operator.Operation
	if s.authority != nil {
		grant, err := s.authority.CurrentGrant(r.Context(), orgGRN, hosted)
		switch {
		case errors.Is(err, operator.ErrGrantNotFound):
		case err != nil:
			return err
		case grant.ExpiresAt.After(time.Now()):
			held = grant.Operations
		}
	}
	return s.authorizeIdentity(r, orgGRN, u, onOrganization(orgGRN, held), hosted)
}
