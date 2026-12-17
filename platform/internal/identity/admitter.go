package identity

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ErrOrganizationUnknown is what a verified, timely assertion of an
// installation is refused with where garam holds no organization of
// the id its client_id names. It is given only by [Admitter], after
// the signature verified, so a caller without the app's key never
// reads it; the machine API answers it `unauthorized_client`. An
// installation gone from an organization that exists is not this
// case.
var ErrOrganizationUnknown = errorx.New(errorx.KindPermissionDenied, "identity: no such organization")

// Admitter is what [Principals] admits a verified assertion through.
type Admitter interface {
	// AdmitInstallation admits a, an assertion of an installation that
	// verified, in one transaction on the database's clock: the
	// installation's record must be live and not revoked, the assertion
	// timely, and its jti unspent. It spends the jti where every
	// replica reads it, so a second replica refuses a replay. Where the
	// record is gone and no organization of the installation's id
	// exists, a timely assertion is [ErrOrganizationUnknown] and spends
	// nothing. An installation whose app does not list audience is
	// [ErrAudienceNotListed], and spends nothing. Anything else is
	// [operator.ErrClientInvalid]; an error of another kind is a store
	// that could not be read.
	AdmitInstallation(ctx context.Context, installation grn.GRN, audience string, a operator.VerifiedAssertion) error
	// AdmitIntrospector admits a as AdmitInstallation does for the
	// introspection of the tokens of the installation's own audience.
	// An installation whose app does not introspect them is
	// [ErrIntrospectionNotHeld], and spends nothing.
	AdmitIntrospector(ctx context.Context, installation grn.GRN, a operator.VerifiedAssertion) error
}

// ErrIntrospectionNotHeld refuses an installation's introspection where
// its app's record does not introspect the tokens of its own audience
// (ADR-0192 decision 7). It is given only after the signature
// verified, as [ErrAudienceNotListed] is.
var ErrIntrospectionNotHeld = errorx.New(errorx.KindInvalidArgument, "identity: the installation's app introspects no tokens")

// ErrAudienceNotListed refuses an installation's exchange for an
// audience its app's record does not list (ADR-0192 decision 7). It is
// given only after the signature verified, as [ErrOrganizationUnknown]
// is.
var ErrAudienceNotListed = errorx.New(errorx.KindInvalidArgument, "identity: the installation's app lists no such audience")
