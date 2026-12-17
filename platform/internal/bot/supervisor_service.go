package bot

import (
	"context"
	"time"
)

// SupervisorService is how a supervisor exchanges its credential for
// a short-lived token (ADR-0100): garam keeps only the credential's
// hash.
type SupervisorService interface {
	// Exchange answers an hour-long token for the supervisor credential
	// belongs to. It refuses a credential no current registration holds
	// with ErrSupervisorCredentialInvalid, before any read where the
	// value is not a credential's shape.
	Exchange(ctx context.Context, credential string) (*SupervisorToken, error)
}

type supervisorService struct {
	tokens SupervisorTokenStore
	now    func() time.Time
}

// NewSupervisorService constructs the service over the store a
// supervisor's credential and tokens are kept in. A nil now takes
// time.Now.
func NewSupervisorService(tokens SupervisorTokenStore, now func() time.Time) SupervisorService {
	if now == nil {
		now = time.Now
	}
	return &supervisorService{tokens: tokens, now: now}
}

func (s *supervisorService) Exchange(ctx context.Context, credential string) (*SupervisorToken, error) {
	// A value no spending could have produced reads nothing.
	if !WellFormedSupervisorSecret(credential, SupervisorCredentialPrefix) {
		return nil, ErrSupervisorCredentialInvalid
	}
	holder, err := s.tokens.SupervisorCredentialHolder(ctx, HashSupervisorSecret(credential))
	if err != nil {
		return nil, err
	}
	value, err := newSecret(SupervisorTokenPrefix)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	token := &SupervisorToken{Value: value, Supervisor: holder.Supervisor, IssuedAt: now, ExpiresAt: now.Add(SupervisorTokenTTL)}
	if err := s.tokens.RecordSupervisorToken(ctx, holder, token); err != nil {
		return nil, err
	}
	return token, nil
}
