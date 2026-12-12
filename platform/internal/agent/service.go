package agent

import (
	"context"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/platform/internal/presence"
)

// Service is what an operator does to the agents it runs — it mints
// their tokens and reports what it sees of their pods — and what an
// agent reports about its own runtime state. An agent renews its own certificate through
// ExecutionService instead (ADR-0078).
//
// Every method takes the caller, and an operator's answers are bounded
// by the assignments it holds — the whole of the authorization here,
// with no path around it (ADR-0015). A caller that is not an operator
// acts on the identity it authenticated as and reaches nothing else
// (ADR-0012).
type Service interface {
	// ReportProvisioningState records what the calling operator says
	// about the agent's pod, at the epoch it holds the agent
	// (ADR-0012). It is bounded by the operator's assignment, and a
	// report carrying any epoch but the current one is refused as
	// stale.
	ReportProvisioningState(ctx context.Context, operator, agentGRN grn.GRN, epoch int, state ProvisioningState) error
	// ReportRuntimeState records what an agent says about itself, at
	// the epoch its assignment is on. The caller reports for the
	// identity it authenticated as and for no other, so no assignment
	// is read: the connection is what bounds it, and the epoch is what
	// fences it.
	ReportRuntimeState(ctx context.Context, caller, agentGRN grn.GRN, epoch int, state RuntimeState, fence Fencing) error
	// ReportPresence records that an agent is online, away or offline,
	// at the epoch its assignment is on, under the same bounds as
	// ReportRuntimeState (ADR-0280). The caller reports for the identity
	// it authenticated as and for no other.
	ReportPresence(ctx context.Context, caller, agentGRN grn.GRN, epoch int, status presence.Status, fence Fencing) error
	// MintAccessToken answers a token the agent authenticates with in
	// place of a certificate, for an agent the calling operator or
	// supervisor holds at the current epoch, accepted by garam where
	// audience is nil and by that hosted operator where it names one
	// (ADR-0100). It is admitted inside the lineage of an agent whose
	// lifecycle authority opened one; every other caller and agent is
	// refused as AccessTokenStore says.
	MintAccessToken(ctx context.Context, caller, agentGRN grn.GRN, audience *grn.GRN) (*AccessToken, error)
}

// Config holds what an agent token is minted with.
type Config struct {
	// TokenLifetime is how long an agent token is accepted; zero is
	// DefaultAccessTokenLifetime. NewService refuses one outside the
	// bounds.
	TokenLifetime time.Duration
	// Backdate is how far before now a token's IssuedAt is set, so a
	// token is current at once on a database whose clock trails this
	// process's, as a certificate's NotBefore is backdated. It moves
	// the start alone; ExpiresAt is measured from now.
	Backdate time.Duration
	// ServerRootPEM is the garam server root answered beside every
	// agent token, for its holder to pin garam by (ADR-0040, ADR-0100).
	ServerRootPEM []byte
	// Now supplies the time a token is minted at, so a test can hold it
	// still. Zero takes time.Now.
	Now func() time.Time
}

type service struct {
	store         Store
	tokens        AccessTokenStore
	audiences     RegisteredOperators
	tokenLifetime time.Duration
	backdate      time.Duration
	serverRoot    []byte
	now           func() time.Time
}

// NewService constructs the service over the store it reads
// assignments from, the store agent tokens are recorded in, and the
// operators a token's audience is checked against.
func NewService(store Store, tokens AccessTokenStore, audiences RegisteredOperators, cfg Config) (Service, error) {
	lifetime, err := ParseAccessTokenLifetime(cfg.TokenLifetime)
	if err != nil {
		return nil, err
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &service{store: store, tokens: tokens, audiences: audiences, tokenLifetime: lifetime,
		backdate: cfg.Backdate, serverRoot: cfg.ServerRootPEM, now: now}, nil
}

func (s *service) MintAccessToken(ctx context.Context, caller, agentGRN grn.GRN, audience *grn.GRN) (*AccessToken, error) {
	// An assignee mints: an operator, or the supervisor a standalone
	// host runs the agent under (ADR-0100). The store answers either for
	// the agent it holds at the current epoch and no other.
	if caller.ServiceType != ServiceTypeSupervisor {
		if err := operates(caller); err != nil {
			return nil, err
		}
	}
	if audience != nil && caller.ServiceType == ServiceTypeSupervisor {
		return nil, ErrSupervisorMintAudience
	}
	if audience != nil {
		if audience.ServiceType != ServiceTypeOperator ||
			audience.Organization != agentGRN.Organization || *audience == caller {
			return nil, ErrAccessTokenAudience
		}
		if err := s.audiences.Registered(ctx, *audience); err != nil {
			if errorx.IsKind(err, errorx.KindNotFound) {
				return nil, ErrAccessTokenAudience
			}
			return nil, errorx.Wrap(err, "token audience", errorx.KindUnavailable)
		}
	}
	value, err := newAccessTokenValue()
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	token := &AccessToken{Value: value, Agent: agentGRN, Audience: audience,
		IssuedAt: now.Add(-s.backdate), ExpiresAt: now.Add(s.tokenLifetime), ServerRootPEM: s.serverRoot}
	if err := s.tokens.MintAccessToken(ctx, caller, token); err != nil {
		return nil, err
	}
	return token, nil
}

// holds refuses an operator the agent is not assigned to. The row
// holds one operator at the epoch it is assigned at, so the comparison
// is the epoch fence as well. An agent that does not exist has no
// assignment and is refused the same way, so a caller learns nothing
// about the agents it does not hold.
func (s *service) holds(ctx context.Context, operator, agentGRN grn.GRN) error {
	assignment, err := s.store.GetAssignment(ctx, agentGRN)
	if err != nil {
		if errorx.IsKind(err, errorx.KindNotFound) {
			return ErrNotAssigned
		}
		return err
	}
	if assignment.Assignee != operator {
		return ErrNotAssigned
	}
	return nil
}

func (s *service) ReportProvisioningState(ctx context.Context, operator, agentGRN grn.GRN, epoch int, state ProvisioningState) error {
	if err := operates(operator); err != nil {
		return err
	}
	if err := s.holds(ctx, operator, agentGRN); err != nil {
		return err
	}
	// The store writes at the current epoch and matches no row at any
	// other, which is what refuses the pod a replaced operator left
	// running. What it answers with is the agent as it now stands, and
	// that carries the runtime state the other party reports, so it is
	// not handed back to this caller.
	_, err := s.store.ReportProvisioningState(ctx, agentGRN, epoch, state)
	return err
}

func (s *service) ReportRuntimeState(ctx context.Context, caller, agentGRN grn.GRN, epoch int, state RuntimeState, fence Fencing) error {
	if caller != agentGRN {
		return ErrNotTheAgent
	}
	if fence.Agent != agentGRN {
		return errorx.New(errorx.KindInternal, "agent: the fence names another agent")
	}
	_, err := s.store.ReportRuntimeState(ctx, agentGRN, epoch, state, fence)
	return err
}

func (s *service) ReportPresence(ctx context.Context, caller, agentGRN grn.GRN, epoch int, status presence.Status, fence Fencing) error {
	if caller != agentGRN {
		return ErrNotTheAgent
	}
	if fence.Agent != agentGRN {
		return errorx.New(errorx.KindInternal, "agent: the fence names another agent")
	}
	return s.store.ReportPresence(ctx, agentGRN, epoch, status, fence)
}

// operates refuses a caller that is not an operator. An agent
// authenticates on the same listener and holds no agent (ADR-0015).
func operates(caller grn.GRN) error {
	if caller.ServiceType != ServiceTypeOperator {
		return ErrNotAnOperator
	}
	return nil
}
