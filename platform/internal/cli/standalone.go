package cli

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/grn"
)

// NewStandaloneService composes how an administrator approves,
// withdraws and revokes a standalone host (ADR-0082) over the database
// and the policy service, which decides the administrator's authority
// from current state. The browser-facing listener serves it, and it
// signs nothing.
func NewStandaloneService(pool *pgxpool.Pool, decisions policydecision.Service) bot.StandaloneService {
	return bot.NewStandaloneService(botpg.NewExecutionStore(pool), currentDecision{decisions: decisions}, nil)
}

// newSupervisorService composes how a standalone host's supervisor
// enrolls and exchanges its credential over the database and the policy
// service, which decides the approving administrator's authority again;
// serverRoot is answered beside the credential.
func newSupervisorService(pool *pgxpool.Pool, decisions policydecision.Service, serverRoot []byte, now func() time.Time) bot.SupervisorService {
	store := botpg.NewExecutionStore(pool)
	return bot.NewSupervisorService(store, store, currentDecision{decisions: decisions}, serverRoot, now)
}

// identityRegistrations reads whether an organization still holds the
// record an identity authenticates on (machine.Registration): an
// operator's record (ADR-0070), or a supervisor's current
// registration, which a revocation or a replacement ends (ADR-0082).
// A bot is admitted by the assignment its holder made and is
// answered without a read.
type identityRegistrations struct {
	operators   operator.Store
	supervisors bot.StandaloneStore
	instances   app.Store
}

func (r identityRegistrations) Holds(ctx context.Context, subject grn.GRN) error {
	switch subject.ServiceType {
	case operator.ServiceType:
		// Store.Get answers the record's presence and joins the two
		// tables the enrollment state is derived from, which this has
		// no question about. It is read through rather than narrowed
		// because a second way to ask whether an organization holds an
		// operator is a second answer to keep agreeing with the first.
		_, err := r.operators.Get(ctx, subject)
		return err
	case bot.ServiceTypeSupervisor:
		_, err := r.supervisors.GetSupervisor(ctx, subject)
		return err
	case app.InstanceType:
		_, err := r.instances.GetInstance(ctx, subject)
		return err
	}
	return nil
}
