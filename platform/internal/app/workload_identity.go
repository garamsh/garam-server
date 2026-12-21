package app

import (
	"context"
	"errors"

	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/workload"
	connection "github.com/garamsh/garam/bot/api/cluster-connection/v1alpha1"
	"github.com/garamsh/garam/lib/grn"
)

// SetWorkloadIdentity verifies authorization before the store is
// asked, so the bearer token alone reaches no write (WID-2). Every way
// the JWS fails to prove a live key of caller's answers
// ErrWorkloadIdentityUnproved; an authorization over its bound, or an
// identity that does not read as WID-1, ErrWorkloadIdentityInvalid.
// The bound is counted before any signature is verified.
func (s *service) SetWorkloadIdentity(ctx context.Context, caller grn.GRN, authorization string) (workload.Identity, error) {
	if len(s.cfg.WorkloadIdentityURLs) == 0 {
		return workload.Identity{}, ErrWorkloadIdentityUnavailable
	}
	if !IsInstanceGRN(caller) {
		return workload.Identity{}, ErrWorkloadIdentityUnproved
	}
	if err := s.rotations.Check(caller.String()); err != nil {
		return workload.Identity{}, err
	}
	if len(authorization) > connection.MaxWorkloadIdentityAuthorization {
		return workload.Identity{}, ErrWorkloadIdentityInvalid
	}
	signed, err := operator.ParseSignedRequestWithin(authorization, connection.WorkloadIdentityType,
		connection.MaxWorkloadIdentityAuthorization)
	if err != nil {
		return workload.Identity{}, ErrWorkloadIdentityUnproved
	}
	key, err := s.credentials.VerificationKey(ctx, caller, signed.KID())
	if errors.Is(err, operator.ErrClientInvalid) {
		return workload.Identity{}, ErrWorkloadIdentityUnproved
	}
	if err != nil {
		return workload.Identity{}, err
	}
	verified, err := signed.VerifyRequest(key.Verifier(), caller, s.cfg.WorkloadIdentityURLs, nil)
	if err != nil {
		return workload.Identity{}, ErrWorkloadIdentityUnproved
	}
	// The claim is read only once the signature covered it.
	id, err := workload.ParseIdentity(signed.Claim("workloadIdentity"))
	if err != nil {
		return workload.Identity{}, ErrWorkloadIdentityInvalid
	}
	if err := s.credentials.SetWorkloadIdentity(ctx, caller, id, verified); err != nil {
		return workload.Identity{}, err
	}
	return id, nil
}
