// Internal test package: the double below builds the Bots and
// Assignments it answers with out of this package's own fields.
package bot

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/presence"
	"github.com/garamsh/garam/lib/grn"
)

// memoryStore is a Store in memory. It keeps the assignment rules the
// service depends on — one operator per bot, an epoch that rises with
// every assignment — and fences a state report as Postgres fences it:
// at the epoch the bot is assigned at and at no other.
//
// What the service does not call comes from the nil Store embedded
// here and panics if called.
type memoryStore struct {
	Store

	bots        map[grn.GRN]*Bot
	assignments map[grn.GRN]*Assignment
	presences   map[grn.GRN]presence.Status
}

func newMemoryStore() *memoryStore {
	return &memoryStore{
		bots:        map[grn.GRN]*Bot{},
		assignments: map[grn.GRN]*Assignment{},
		presences:   map[grn.GRN]presence.Status{},
	}
}

func (s *memoryStore) Create(_ context.Context, a *Bot) error {
	if _, held := s.bots[a.GRN]; held {
		return ErrBotAlreadyExists
	}
	s.bots[a.GRN] = a
	return nil
}

func (s *memoryStore) Get(_ context.Context, g grn.GRN) (*Bot, error) {
	a, held := s.bots[g]
	if !held {
		return nil, ErrBotNotFound
	}
	return a, nil
}

func (s *memoryStore) ListByOrg(_ context.Context, orgGRN grn.GRN, _ listfilter.Filter) ([]*Bot, error) {
	bots := make([]*Bot, 0, len(s.bots))
	for _, a := range s.bots {
		if a.Organization == orgGRN {
			bots = append(bots, a)
		}
	}
	return bots, nil
}

func (s *memoryStore) Assign(_ context.Context, botGRN, operatorGRN grn.GRN) (*Assignment, error) {
	if _, held := s.bots[botGRN]; !held {
		return nil, ErrBotNotFound
	}
	epoch := 1
	if prior, held := s.assignments[botGRN]; held {
		epoch = prior.Epoch + 1
	}
	assignment := &Assignment{Bot: botGRN, Assignee: operatorGRN, Epoch: epoch}
	s.assignments[botGRN] = assignment
	return assignment, nil
}

func (s *memoryStore) GetAssignment(_ context.Context, botGRN grn.GRN) (*Assignment, error) {
	assignment, held := s.assignments[botGRN]
	if !held {
		return nil, ErrAssignmentNotFound
	}
	return assignment, nil
}

func (s *memoryStore) ListAssignmentsByOrg(_ context.Context, orgGRN grn.GRN) ([]*Assignment, error) {
	assignments := make([]*Assignment, 0, len(s.assignments))
	for botGRN, assignment := range s.assignments {
		if a, held := s.bots[botGRN]; held && a.Organization == orgGRN {
			assignments = append(assignments, assignment)
		}
	}
	return assignments, nil
}

func (s *memoryStore) ReportProvisioningState(_ context.Context, botGRN grn.GRN, epoch int, state ProvisioningState) (*Bot, error) {
	a, err := s.reportable(botGRN, epoch)
	if err != nil {
		return nil, err
	}
	a.ProvisioningState = state
	return a, nil
}

func (s *memoryStore) ReportRuntimeState(_ context.Context, botGRN grn.GRN, epoch int, state RuntimeState, _ Fencing) (*Bot, error) {
	a, err := s.reportable(botGRN, epoch)
	if err != nil {
		return nil, err
	}
	a.RuntimeState = state
	return a, nil
}

func (s *memoryStore) ReportPresence(_ context.Context, botGRN grn.GRN, epoch int, doing presence.Doing, _ Fencing) error {
	if _, err := s.reportable(botGRN, epoch); err != nil {
		return err
	}
	s.presences[botGRN] = doing.Status
	return nil
}

// reportable is the fence both reports pass: the bot exists, and the
// epoch carried is the one its assignment is on. A bot no operator
// holds has no current epoch, so every report about it is stale.
func (s *memoryStore) reportable(botGRN grn.GRN, epoch int) (*Bot, error) {
	a, held := s.bots[botGRN]
	if !held {
		return nil, ErrBotNotFound
	}
	assignment, assigned := s.assignments[botGRN]
	if !assigned || assignment.Epoch != epoch {
		return nil, ErrStaleEpoch
	}
	return a, nil
}

// place creates a bot in operator's organization and assigns it to
// operator at the first epoch, as a creation does.
func place(t *testing.T, store *memoryStore, operator grn.GRN) *Assignment {
	t.Helper()
	orgGRN := grn.Org(operator.Organization)
	g, err := NewGRN(orgGRN)
	require.NoError(t, err)
	a, err := New(g, orgGRN)
	require.NoError(t, err)
	require.NoError(t, store.Create(context.Background(), a))
	assignment, err := store.Assign(context.Background(), g, operator)
	require.NoError(t, err)
	return assignment
}

func operatorGRN(org, id string) grn.GRN {
	return grn.New(org, ServiceTypeOperator, id)
}

// TestService_ReportProvisioningStateIsAcceptedFromTheHolderAtTheCurrentEpoch
// is the operator's half of the two facts ADR-0012 keeps. Every
// refusal sits beside the report that lands, because a refusal on its
// own holds equally for a service that records nothing, and the stored
// bot is what says whether a call moved anything.
//
// The epoch fence is exercised on its own: the holder is reassigned to
// itself, which raises the epoch without changing who holds the bot,
// so what refuses the earlier epoch is the epoch and not the operator.
func TestService_ReportProvisioningStateIsAcceptedFromTheHolderAtTheCurrentEpoch(t *testing.T) {
	ctx := context.Background()
	store := newMemoryStore()
	svc := mustService(t, store)

	holder := operatorGRN("acme", "one")
	sibling := operatorGRN("acme", "two")
	stranger := operatorGRN("globex", "one")

	held := place(t, store, holder)

	require.NoError(t, svc.ReportProvisioningState(ctx, holder, held.Bot, 1, ProvisioningStateReady))
	stored, err := store.Get(ctx, held.Bot)
	require.NoError(t, err)
	assert.Equal(t, ProvisioningStateReady, stored.ProvisioningState)
	assert.Equal(t, RuntimeStateUnknown, stored.RuntimeState,
		"the operator's report moved the fact the bot reports about itself")

	refused := map[string]struct {
		caller grn.GRN
		bot    grn.GRN
		err    error
	}{
		"another operator of the same organization": {sibling, held.Bot, ErrNotAssigned},
		"an operator of another organization":       {stranger, held.Bot, ErrNotAssigned},
		"a bot that does not exist":                 {holder, grn.New("acme", ServiceType, "0f0f0f0f0f0f0f0f"), ErrNotAssigned},
		"the bot reporting on its own pod":          {held.Bot, held.Bot, ErrNotAnOperator},
	}
	for name, tt := range refused {
		t.Run(name, func(t *testing.T) {
			assert.ErrorIs(t, svc.ReportProvisioningState(ctx, tt.caller, tt.bot, 1, ProvisioningStateFailed), tt.err)
		})
	}
	stored, err = store.Get(ctx, held.Bot)
	require.NoError(t, err)
	assert.Equal(t, ProvisioningStateReady, stored.ProvisioningState, "a refused report was recorded")

	// Reassigning the bot to the operator already holding it raises
	// the epoch and changes nothing else, so the earlier epoch is
	// refused by the fence rather than by the operator comparison.
	reassigned, err := store.Assign(ctx, held.Bot, holder)
	require.NoError(t, err)
	require.Equal(t, 2, reassigned.Epoch)
	assert.ErrorIs(t, svc.ReportProvisioningState(ctx, holder, held.Bot, 1, ProvisioningStateFailed), ErrStaleEpoch)
	require.NoError(t, svc.ReportProvisioningState(ctx, holder, held.Bot, 2, ProvisioningStateFailed),
		"the same call at the current epoch")
	stored, err = store.Get(ctx, held.Bot)
	require.NoError(t, err)
	assert.Equal(t, ProvisioningStateFailed, stored.ProvisioningState)
}

// TestService_ReportRuntimeStateIsAcceptedOnlyFromTheBotItself is the
// bot's half of the same two facts. What bounds it is the identity
// the connection proved, so the refusals beside the report that lands
// are callers this route would answer if the caller were not compared
// to the subject at all — and the epoch fence is shown on its own, by
// an epoch the assignment has moved past.
func TestService_ReportRuntimeStateIsAcceptedOnlyFromTheBotItself(t *testing.T) {
	ctx := context.Background()
	store := newMemoryStore()
	svc := mustService(t, store)

	operator := operatorGRN("acme", "one")
	held := place(t, store, operator)
	sibling := place(t, store, operator)

	require.NoError(t, svc.ReportRuntimeState(ctx, held.Bot, held.Bot, 1, RuntimeStateConnected, Fencing{Bot: held.Bot}))
	stored, err := store.Get(ctx, held.Bot)
	require.NoError(t, err)
	assert.Equal(t, RuntimeStateConnected, stored.RuntimeState)
	assert.Equal(t, ProvisioningStatePending, stored.ProvisioningState,
		"the bot's report moved the fact its operator reports")

	refused := map[string]struct {
		caller grn.GRN
		bot    grn.GRN
		err    error
	}{
		"a bot of the same organization":  {sibling.Bot, held.Bot, ErrNotTheBot},
		"the operator that holds the bot": {operator, held.Bot, ErrNotTheBot},
		"a bot garam has no record of":    {grn.New("acme", ServiceType, "0f0f0f0f0f0f0f0f"), grn.New("acme", ServiceType, "0f0f0f0f0f0f0f0f"), ErrBotNotFound},
	}
	for name, tt := range refused {
		t.Run(name, func(t *testing.T) {
			assert.ErrorIs(t, svc.ReportRuntimeState(ctx, tt.caller, tt.bot, 1, RuntimeStateDisconnected, Fencing{Bot: tt.bot}), tt.err)
		})
	}
	stored, err = store.Get(ctx, held.Bot)
	require.NoError(t, err)
	assert.Equal(t, RuntimeStateConnected, stored.RuntimeState, "a refused report was recorded")

	// The epoch the bot carries is its assignment's, and a
	// reassignment moves it: the bot is still the only caller this
	// route answers, and it is answered at the current epoch alone.
	reassigned, err := store.Assign(ctx, held.Bot, operator)
	require.NoError(t, err)
	require.Equal(t, 2, reassigned.Epoch)
	assert.ErrorIs(t, svc.ReportRuntimeState(ctx, held.Bot, held.Bot, 1, RuntimeStateDisconnected, Fencing{Bot: held.Bot}), ErrStaleEpoch)
	require.NoError(t, svc.ReportRuntimeState(ctx, held.Bot, held.Bot, 2, RuntimeStateDisconnected, Fencing{Bot: held.Bot}),
		"the same call at the current epoch")
	stored, err = store.Get(ctx, held.Bot)
	require.NoError(t, err)
	assert.Equal(t, RuntimeStateDisconnected, stored.RuntimeState)
}

// mustService is the service over store with the default
// configuration and no token store.
func mustService(t *testing.T, store Store) RecordService {
	t.Helper()
	svc, err := NewRecordService(store, nil, nil, RecordConfig{})
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

// TestService_ReportPresenceIsAcceptedOnlyFromTheBotItself holds the
// presence report to the same two facts as the runtime report: only
// the bot speaks for itself, and only at the epoch it holds.
func TestService_ReportPresenceIsAcceptedOnlyFromTheBotItself(t *testing.T) {
	ctx := context.Background()
	store := newMemoryStore()
	svc := mustService(t, store)

	operator := operatorGRN("acme", "one")
	held := place(t, store, operator)
	sibling := place(t, store, operator)

	require.NoError(t, svc.ReportPresence(ctx, held.Bot, held.Bot, 1, presence.Doing{Status: presence.Online}, Fencing{Bot: held.Bot}))
	assert.Equal(t, presence.Online, store.presences[held.Bot])

	assert.ErrorIs(t, svc.ReportPresence(ctx, sibling.Bot, held.Bot, 1, presence.Doing{Status: presence.Away}, Fencing{Bot: held.Bot}), ErrNotTheBot)
	assert.ErrorIs(t, svc.ReportPresence(ctx, operator, held.Bot, 1, presence.Doing{Status: presence.Away}, Fencing{Bot: held.Bot}), ErrNotTheBot)
	assert.Equal(t, presence.Online, store.presences[held.Bot], "a refused report was recorded")

	reassigned, err := store.Assign(ctx, held.Bot, operator)
	require.NoError(t, err)
	require.Equal(t, 2, reassigned.Epoch)
	assert.ErrorIs(t, svc.ReportPresence(ctx, held.Bot, held.Bot, 1, presence.Doing{Status: presence.Away}, Fencing{Bot: held.Bot}), ErrStaleEpoch)
	require.NoError(t, svc.ReportPresence(ctx, held.Bot, held.Bot, 2, presence.Doing{Status: presence.Away}, Fencing{Bot: held.Bot}))
	assert.Equal(t, presence.Away, store.presences[held.Bot])
}
