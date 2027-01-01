package connection_test

import (
	"context"
	"testing"

	"github.com/garamsh/garam/lib/grn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/connection"
)

// placedStore places every bot and holds no connection.
type placedStore struct {
	connection.Store
	recorded []connection.IssueEvent
}

func (s *placedStore) Placement(context.Context, grn.GRN, string) (grn.GRN, bool, error) {
	return grn.Org("acme"), true, nil
}

func (s *placedStore) RecordIssue(_ context.Context, e connection.IssueEvent) error {
	s.recorded = append(s.recorded, e)
	return nil
}

func (s *placedStore) Get(context.Context, grn.GRN, string) (connection.Record, connection.Sealed, error) {
	return connection.Record{}, connection.Sealed{}, connection.ErrNotFound
}

type switches struct{ off bool }

func (s *switches) SwitchedOff(context.Context, grn.GRN, grn.GRN) (bool, error) { return s.off, nil }

// TestIssue_HandsAClusterNoTokenForABotSwitchedOff holds ADR-0368 here:
// the refusal is recorded and the connection is not read, and switching
// the bot on takes the request on to the connection.
func TestIssue_HandsAClusterNoTokenForABotSwitchedOff(t *testing.T) {
	store, held := &placedStore{}, &switches{off: true}
	svc := connection.NewService(store, connection.Config{Switches: held})
	bot := grn.New("acme", "bot", "decl-a")
	iss := connection.Issuance{Cluster: grn.New("acme", "installation", "cluster-a"), Bot: bot, Connection: "github", Principal: bot.String()}

	_, err := svc.Issue(context.Background(), iss)
	assert.ErrorIs(t, err, connection.ErrNotAllowed)
	require.Len(t, store.recorded, 1)
	assert.Equal(t, connection.OutcomeNotAllowed, store.recorded[0].Outcome)

	held.off = false
	_, err = svc.Issue(context.Background(), iss)
	assert.ErrorIs(t, err, connection.ErrNotFound)
	require.Len(t, store.recorded, 2)
	assert.Equal(t, connection.OutcomeNotFound, store.recorded[1].Outcome)
}

// TestAccessTokenFor_HandsNoneForABotSwitchedOff holds it for a gateway
// too (ADR-0477 decision 9).
func TestAccessTokenFor_HandsNoneForABotSwitchedOff(t *testing.T) {
	bot := grn.New("acme", "bot", "decl-a")
	svc := connection.NewService(givenStore{}, connection.Config{Switches: &switches{off: true}})

	_, err := svc.AccessTokenFor(context.Background(), grn.Org("acme"), "github", bot)

	assert.ErrorIs(t, err, connection.ErrNotAllowed)
}

// givenStore holds one gateway's connection, which every bot was given.
type givenStore struct{ connection.Store }

func (givenStore) Get(context.Context, grn.GRN, string) (connection.Record, connection.Sealed, error) {
	return connection.Record{Org: grn.Org("acme"), AllowList: connection.AllowList{All: true}}, connection.Sealed{}, nil
}

func (givenStore) Given(context.Context, grn.GRN, string, grn.GRN) (bool, error) { return true, nil }
