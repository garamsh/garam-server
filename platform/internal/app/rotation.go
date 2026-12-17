package app

import (
	"context"
	"errors"

	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam/lib/grn"
)

// Rotate verifies both JWSs before the store is asked, so the bearer
// token alone reaches no write (ROT-2). Every way they fail to prove
// both keys answers ErrInvalidProof. Each instance's rotations are
// bounded before any signature is verified, since each verifies two.
func (s *service) Rotate(ctx context.Context, caller grn.GRN, jwk []byte, authorization, proof string) (Rotation, error) {
	if len(s.cfg.RotationURLs) == 0 {
		return Rotation{}, ErrRotationUnavailable
	}
	if !IsInstanceGRN(caller) {
		return Rotation{}, ErrInvalidProof
	}
	if err := s.rotations.Check(caller.String()); err != nil {
		return Rotation{}, err
	}
	successor, err := ParsePublicJWK(jwk)
	if err != nil {
		return Rotation{}, err
	}
	authorizing, err := operator.ParseSignedRequest(authorization, TypeKeyRotation)
	if err != nil {
		return Rotation{}, ErrInvalidProof
	}
	current, err := s.credentials.VerificationKey(ctx, caller, authorizing.KID())
	if errors.Is(err, operator.ErrClientInvalid) {
		return Rotation{}, ErrInvalidProof
	}
	if err != nil {
		return Rotation{}, err
	}
	authorized, err := authorizing.VerifyRequest(current.Verifier(), caller, s.cfg.RotationURLs,
		map[string]string{"jkt": successor.KID()})
	if err != nil {
		return Rotation{}, ErrInvalidProof
	}
	proving, err := operator.ParseSignedRequest(proof, TypeKeyProof)
	if err != nil || proving.KID() != successor.KID() {
		return Rotation{}, ErrInvalidProof
	}
	proved, err := proving.VerifyRequest(Key{Instance: caller, KID: successor.KID(), Public: successor.Public()}.Verifier(),
		caller, s.cfg.RotationURLs, nil)
	if err != nil {
		return Rotation{}, ErrInvalidProof
	}
	return s.credentials.Rotate(ctx, caller, current.ID, successor, []operator.VerifiedAssertion{authorized, proved})
}
