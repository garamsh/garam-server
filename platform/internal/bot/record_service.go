package bot

import (
	"context"
	"time"

	"github.com/garamsh/garam-server/platform/internal/presence"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// RecordService is what an operator does to the bots it runs — it mints
// their tokens and reports what it sees of their pods — and what a
// bot reports about its own runtime state. A bot renews its own certificate through
// ExecutionService instead (ADR-0078).
//
// Every method takes the caller, and an operator's answers are bounded
// by the assignments it holds — the whole of the authorization here,
// with no path around it (ADR-0015). A caller that is not an operator
// acts on the identity it authenticated as and reaches nothing else
// (ADR-0012).
type RecordService interface {
	// ReportProvisioningState records what the calling operator says
	// about the bot's pod, at the epoch it holds the bot
	// (ADR-0012). It is bounded by the operator's assignment, and a
	// report carrying any epoch but the current one is refused as
	// stale.
	ReportProvisioningState(ctx context.Context, operator, botGRN grn.GRN, epoch int, state ProvisioningState) error
	// ReportRuntimeState records what a bot says about itself, at
	// the epoch its assignment is on. The caller reports for the
	// identity it authenticated as and for no other, so no assignment
	// is read: the connection is what bounds it, and the epoch is what
	// fences it.
	ReportRuntimeState(ctx context.Context, caller, botGRN grn.GRN, epoch int, state RuntimeState, fence Fencing) error
	// ReportPresence records that a bot is online, away or offline,
	// at the epoch its assignment is on, under the same bounds as
	// ReportRuntimeState (ADR-0280). The caller reports for the identity
	// it authenticated as and for no other.
	ReportPresence(ctx context.Context, caller, botGRN grn.GRN, epoch int, doing presence.Doing, fence Fencing) error
	// ReportPlacedPresence records what a declared bot says it is doing
	// with its bot token, for itself alone: another is ErrBotNotFound.
	ReportPlacedPresence(ctx context.Context, caller, botGRN grn.GRN, doing presence.Doing) error
	// MintAccessToken answers a token the bot authenticates with in
	// place of a certificate, for a bot the calling operator holds at
	// the current epoch, accepted by garam where
	// audience is nil and by that hosted operator where it names one
	// (ADR-0100). It is admitted inside the lineage of a bot whose
	// lifecycle authority opened one; every other caller and bot is
	// refused as AccessTokenStore says.
	MintAccessToken(ctx context.Context, caller, botGRN grn.GRN, audience *grn.GRN) (*AccessToken, error)
}

// RecordConfig holds what a bot access token is minted with.
type RecordConfig struct {
	// TokenLifetime is how long a bot access token is accepted; zero is
	// DefaultAccessTokenLifetime. NewRecordService refuses one outside the
	// bounds.
	TokenLifetime time.Duration
	// Backdate is how far before now a token's IssuedAt is set, so a
	// token is current at once on a database whose clock trails this
	// process's, as a certificate's NotBefore is backdated. It moves
	// the start alone; ExpiresAt is measured from now.
	Backdate time.Duration
	// ServerRootPEM is the garam server root answered beside every
	// bot access token, for its holder to pin garam by (ADR-0040, ADR-0100).
	ServerRootPEM []byte
	// Now supplies the time a token is minted at, so a test can hold it
	// still. Zero takes time.Now.
	Now func() time.Time
}

type recordService struct {
	store         Store
	tokens        AccessTokenStore
	audiences     RegisteredOperators
	tokenLifetime time.Duration
	backdate      time.Duration
	serverRoot    []byte
	now           func() time.Time
}

// NewRecordService constructs the service over the store it reads
// assignments from, the store bot access tokens are recorded in, and the
// operators a token's audience is checked against.
func NewRecordService(store Store, tokens AccessTokenStore, audiences RegisteredOperators, cfg RecordConfig) (RecordService, error) {
	lifetime, err := ParseAccessTokenLifetime(cfg.TokenLifetime)
	if err != nil {
		return nil, err
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &recordService{store: store, tokens: tokens, audiences: audiences, tokenLifetime: lifetime,
		backdate: cfg.Backdate, serverRoot: cfg.ServerRootPEM, now: now}, nil
}

func (s *recordService) MintAccessToken(ctx context.Context, caller, botGRN grn.GRN, audience *grn.GRN) (*AccessToken, error) {
	// An assignee mints: an operator (ADR-0100). The store answers it
	// for the bot it holds at the current epoch and no other.
	if err := operates(caller); err != nil {
		return nil, err
	}
	if audience != nil {
		if audience.ServiceType != ServiceTypeOperator ||
			audience.Organization != botGRN.Organization || *audience == caller {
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
	token := &AccessToken{Value: value, Bot: botGRN, Audience: audience,
		IssuedAt: now.Add(-s.backdate), ExpiresAt: now.Add(s.tokenLifetime), ServerRootPEM: s.serverRoot}
	if err := s.tokens.MintAccessToken(ctx, caller, token); err != nil {
		return nil, err
	}
	return token, nil
}

// holds refuses an operator the bot is not assigned to. The row
// holds one operator at the epoch it is assigned at, so the comparison
// is the epoch fence as well. A bot that does not exist has no
// assignment and is refused the same way, so a caller learns nothing
// about the bots it does not hold.
func (s *recordService) holds(ctx context.Context, operator, botGRN grn.GRN) error {
	assignment, err := s.store.GetAssignment(ctx, botGRN)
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

func (s *recordService) ReportProvisioningState(ctx context.Context, operator, botGRN grn.GRN, epoch int, state ProvisioningState) error {
	if err := operates(operator); err != nil {
		return err
	}
	if err := s.holds(ctx, operator, botGRN); err != nil {
		return err
	}
	// The store writes at the current epoch and matches no row at any
	// other, which is what refuses the pod a replaced operator left
	// running. What it answers with is the bot as it now stands, and
	// that carries the runtime state the other party reports, so it is
	// not handed back to this caller.
	_, err := s.store.ReportProvisioningState(ctx, botGRN, epoch, state)
	return err
}

func (s *recordService) ReportRuntimeState(ctx context.Context, caller, botGRN grn.GRN, epoch int, state RuntimeState, fence Fencing) error {
	if caller != botGRN {
		return ErrNotTheBot
	}
	if fence.Bot != botGRN {
		return errorx.New(errorx.KindInternal, "bot: the fence names another bot")
	}
	_, err := s.store.ReportRuntimeState(ctx, botGRN, epoch, state, fence)
	return err
}

func (s *recordService) ReportPresence(ctx context.Context, caller, botGRN grn.GRN, epoch int, doing presence.Doing, fence Fencing) error {
	if caller != botGRN {
		return ErrNotTheBot
	}
	if fence.Bot != botGRN {
		return errorx.New(errorx.KindInternal, "bot: the fence names another bot")
	}
	return s.store.ReportPresence(ctx, botGRN, epoch, doing, fence)
}

func (s *recordService) ReportPlacedPresence(ctx context.Context, caller, botGRN grn.GRN, doing presence.Doing) error {
	if caller != botGRN {
		return ErrBotNotFound
	}
	return s.store.ReportPlacedPresence(ctx, botGRN, doing)
}

// operates refuses a caller that is not an operator. A bot
// authenticates on the same listener and holds no bot (ADR-0015).
func operates(caller grn.GRN) error {
	if caller.ServiceType != ServiceTypeOperator {
		return ErrNotAnOperator
	}
	return nil
}
