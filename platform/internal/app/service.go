package app

import (
	"context"
	"time"

	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/workload"
	"github.com/garamsh/garam/lib/grn"
)

// The typ values of a rotation's two JWSs (ROT-1).
const (
	TypeKeyRotation = "key-rotation+jwt"
	TypeKeyProof    = "key-proof+jwt"
)

// RegistrationsPerSource is the default bound on the registrations one
// client address sends per operator.ExchangeWindow, counted before the
// token is read (ADR-0184 decision 3, REG-8). Config.RegistrationLimit
// replaces it.
const RegistrationsPerSource = 10

// RotationsPerInstance bounds the rotation requests one instance sends
// per operator.ExchangeWindow, counted before a signature is verified.
// An instance rotates once a key's life and repeats only a lost answer
// (ROT-5), so the bound is far past what one needs.
const RotationsPerInstance = 10

// Config holds the clock and the two absolute URLs an instance's
// signed requests name as their audience.
type Config struct {
	// Now supplies the current time; zero takes time.Now.
	Now func() time.Time
	// TokenEndpoint is the private_key_jwt exchange, whose
	// [operator.TokenEndpoint.Registration] a registration answers as
	// tokenUrl and which an assertion's aud names.
	TokenEndpoint operator.TokenEndpoint
	// RotationURLs are the key rotation route's absolute URLs, one of
	// which each of a rotation's JWSs names as aud (ROT-1). None serves
	// no rotation.
	RotationURLs []string
	// WorkloadIdentityURLs are the workload identity route's absolute
	// URLs, one of which its authorization names as aud (WID-2). None
	// serves no such route.
	WorkloadIdentityURLs []string
	// RegistrationLimit bounds the registrations one client address
	// sends per operator.ExchangeWindow; zero takes
	// RegistrationsPerSource. A deployment always has a bound.
	RegistrationLimit int
}

// Service is how an instance registers, exchanges its key for tokens
// and rotates it (ADR-0184 decisions 3 to 6, read for every instance by
// ADR-0192 decision 5). A member's half is [IssueRegistrationToken].
type Service interface {
	// Register spends token and binds jwk to its instance, with
	// workloadIdentity, interface 4's WorkloadIdentity, as what its
	// workload proves itself by, or none where it is empty (REG-9),
	// answering the instance. source is the client's address: past
	// RegistrationsPerSource it answers *operator.Exceeded before the
	// token is read, so a throttled request spends nothing.
	Register(ctx context.Context, source, token string, jwk, workloadIdentity []byte) (grn.GRN, error)
	// ExchangeAssertion answers a token for the instance client whose
	// live key signed assertion, under machine-token.v2's profile.
	ExchangeAssertion(ctx context.Context, source string, client grn.GRN, assertion string) (*Token, error)
	// Rotate adds jwk as caller's successor key, proved by
	// authorization, signed by a live key and naming jwk's thumbprint,
	// and proof, signed by jwk (ROT-1 to ROT-4).
	Rotate(ctx context.Context, caller grn.GRN, jwk []byte, authorization, proof string) (Rotation, error)
	// SetWorkloadIdentity replaces what caller's workload proves itself
	// by with the identity authorization, signed by a live key of
	// caller's, carries, and answers it (WID-1 to WID-3). Each
	// instance's requests share RotationsPerInstance's bound with its
	// rotations.
	SetWorkloadIdentity(ctx context.Context, caller grn.GRN, authorization string) (workload.Identity, error)
}

type service struct {
	credentials CredentialStore
	cfg         Config
	// perSource bounds registrations and exchanges per address before
	// anything is read; perClient each instance's verified exchanges.
	registrations *operator.Limiter
	perSource     *operator.Limiter
	perClient     *operator.Limiter
	// rotations bounds each instance's rotation requests.
	rotations *operator.Limiter
}

// NewService constructs the service over an instance's credentials.
func NewService(credentials CredentialStore, cfg Config) Service {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.RegistrationLimit == 0 {
		cfg.RegistrationLimit = RegistrationsPerSource
	}
	limiter := func(limit int) *operator.Limiter {
		return operator.NewLimiter(operator.LimiterConfig{Limit: limit, Window: operator.ExchangeWindow,
			MaxKeys: operator.TrackedClients, Now: cfg.Now})
	}
	return &service{credentials: credentials, cfg: cfg,
		registrations: limiter(cfg.RegistrationLimit),
		perSource:     limiter(operator.ExchangesPerSource),
		perClient:     limiter(operator.ExchangesPerClient),
		rotations:     limiter(RotationsPerInstance),
	}
}
