package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/garamsh/garam/lib/grn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/asking"
	"github.com/garamsh/garam-server/platform/internal/botrecord"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/orgfence"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/user"
)

type oneAsker struct{ who grn.GRN }

func (o oneAsker) Asked(context.Context, string, grn.GRN, grn.GRN) ([]botrun.Asker, error) {
	return []botrun.Asker{{Who: o.who.String(), Subject: o.who.String()}}, nil
}

// readOf keeps whose changes a fence was asked about.
type readOf struct {
	orgfence.Store
	who []grn.GRN
}

func (s *readOf) Read(_ context.Context, _ grn.GRN, of []grn.GRN) (orgfence.Standing, error) {
	s.who = append(s.who, of...)
	return orgfence.Standing{}, nil
}

// A request that manages an organization in a chat turn is asked about
// with who asked in the turn, whose token is accepted while it is asked
// who the caller is.
func TestManagedBy_NamesWhoAskedInAChatTurn(t *testing.T) {
	store := &readOf{}
	s := &Server{fence: orgfence.New(store, time.Second)}
	theBot, asker := grn.New("acme", "bot", "parcels"), grn.New(grn.RootOwner, "user", "bob")
	acme := grn.Org("acme")
	r := httptest.NewRequestWithContext(asking.With(t.Context()), http.MethodPost, "/", nil)
	require.NoError(t, s.fence.Run(r.Context(), acme, false, func(ctx context.Context, _ *orgfence.Change) {
		_, err := s.managedBy(r.WithContext(ctx), func(r *http.Request) (*user.User, error) {
			turn := botrun.Standing{ID: "r", Kind: botrun.KindChat}
			return &user.User{GRN: theBot}, asking.Resolver{Runs: oneAsker{asker}}.Enter(r.Context(), theBot, turn)
		})
		require.NoError(t, err)
	}))
	assert.Contains(t, store.who, asker)
}

type personalBot struct {
	botrecord.Store
	held botrecord.PersonalBot
}

func (p personalBot) GetPersonal(context.Context, grn.GRN) (botrecord.PersonalBot, error) {
	return p.held, nil
}

type askedQuestions struct {
	policydecision.Service
	asked []policydecision.Question
}

func (a *askedQuestions) Evaluations(_ context.Context, qs []policydecision.Question) ([]policydecision.Decision, error) {
	a.asked = append(a.asked, qs...)
	out := make([]policydecision.Decision, len(qs))
	for i := range out {
		out[i].Allowed = true
	}
	return out, nil
}

// A personal bot that asked is asked about as its owner, and one switched
// off starts nothing.
func TestTaskStarts_AsksOfAPersonalBotsOwner(t *testing.T) {
	mine, owner := grn.New(grn.RootOwner, "bot", "pb-1"), grn.New(grn.RootOwner, "user", "ada")
	theirs := grn.New("acme", "bot", "parcels")
	off := time.Now()
	for _, c := range []struct {
		switched *time.Time
		want     bool
	}{{nil, true}, {&off, false}} {
		asked := &askedQuestions{}
		s := &Server{decisions: asked, botRecords: personalBot{held: botrecord.PersonalBot{Owner: owner, SwitchedOffAt: c.switched}}}
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", nil)
		starts := s.taskStarts(r, &caller{user: &user.User{GRN: owner}, org: grn.Org("acme")})

		got, err := starts(t.Context(), theirs.String(), []string{mine.String()})

		require.NoError(t, err)
		assert.Equal(t, c.want, got)
		for _, q := range asked.asked {
			assert.Equal(t, owner, q.Subject)
			assert.True(t, q.Actor.IsZero())
		}
		assert.Equal(t, c.want, len(asked.asked) == 1)
	}
}
