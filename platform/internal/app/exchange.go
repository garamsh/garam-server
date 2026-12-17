package app

import (
	"context"
	"errors"

	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ReasonClientRevoked is the reason an instance exchange's
// `invalid_client` carries where the assertion verified against a key
// garam withdrew, on a record it still holds (api/machine.yaml
// `OAuthError.reason`). It tells a registration a connector must
// replace from one it may retry: an untimely or replayed assertion, a
// key garam does not hold, a key past its rollover, and a record garam
// holds none of are `invalid_client` with no reason.
const ReasonClientRevoked = "client_revoked"

// ErrClientRevoked refuses an assertion whose signature verified
// against a key garam withdrew on a record it still holds: the key
// authenticates nothing, and re-connecting is the repair.
var ErrClientRevoked = errorx.NewWithReason(errorx.KindUnauthenticated,
	errorx.Reason{Code: ReasonClientRevoked}, "client authentication failed")

// ExchangeAssertion runs the operator's private_key_jwt profile over an
// instance's keys (ADR-0184 decision 5): the same parse, the same
// verification and the same bounds, against the record's own store.
func (s *service) ExchangeAssertion(ctx context.Context, source string, client grn.GRN, assertion string) (*Token, error) {
	if !s.cfg.TokenEndpoint.Configured() {
		return nil, operator.ErrAssertionProfileUnavailable
	}
	if err := s.perSource.Check(source); err != nil {
		return nil, err
	}
	if !IsInstanceGRN(client) {
		return nil, operator.ErrClientInvalid
	}
	parsed, err := operator.ParseClientAssertion(assertion)
	if err != nil {
		return nil, err
	}
	key, err := s.credentials.VerificationKey(ctx, client, parsed.KID())
	if errors.Is(err, operator.ErrClientInvalid) {
		// The live read found no key. The record may still hold
		// one withdrawn or past its rollover, so read every key it
		// held and let the verified signature tell which.
		key, err = s.assertionKey(ctx, client, parsed.KID())
	}
	if err != nil {
		return nil, err
	}
	verified, err := parsed.Verify(key.Verifier(), client, s.cfg.TokenEndpoint)
	if err != nil {
		return nil, err
	}
	// The signature verified, so the assertion is this record's. A key
	// garam withdrew is told apart as a registration to replace, which
	// re-connecting repairs and a retry does not; a key past its
	// rollover, which no withdrawal set, authenticates nothing and is
	// `invalid_client` like any other (machine.yaml).
	if key.State == KeyStateRevoked {
		if key.RevokedAt != nil {
			return nil, ErrClientRevoked
		}
		return nil, operator.ErrClientInvalid
	}
	// Counted once the key verified, so a stranger knowing the GRN
	// cannot spend the instance's budget.
	if err := s.perClient.Check(client.String()); err != nil {
		return nil, err
	}
	value, err := NewSecret(TokenPrefix)
	if err != nil {
		return nil, err
	}
	token := &Token{Value: value, Instance: client}
	if err := s.credentials.RecordAssertionToken(ctx, verified, token); err != nil {
		return nil, err
	}
	return token, nil
}

// assertionKey answers the key client held under kid, live or
// withdrawn, or operator.ErrClientInvalid where it holds none. A
// record garam no longer holds is indistinguishable from one it never
// held, so both answer operator.ErrClientInvalid: only a key the
// record still holds, which the signature verified against, can be
// told apart as withdrawn.
func (s *service) assertionKey(ctx context.Context, client grn.GRN, kid string) (Key, error) {
	keys, err := s.credentials.ListKeys(ctx, client)
	if errors.Is(err, ErrInstanceNotFound) {
		return Key{}, operator.ErrClientInvalid
	}
	if err != nil {
		return Key{}, err
	}
	for _, key := range keys {
		if key.KID == kid {
			return key, nil
		}
	}
	return Key{}, operator.ErrClientInvalid
}
