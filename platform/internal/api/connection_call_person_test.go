package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// TestCallsAsked_AreListedForAPersonInPersonAlone: the Inbox and the
// cards say nothing of a call to anybody but a person in person. The
// store is nil, so a read of it would fail the test.
func TestCallsAsked_AreListedForAPersonInPersonAlone(t *testing.T) {
	s := (&Server{}).WithConnectionAsks(connection.NewAsks(nil, nil, nil))
	person := grn.New(grn.RootOwner, user.ServiceType, "ada")
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	acme := grn.Org("acme")
	for name, u := range map[string]*user.User{
		"a bot":            {GRN: grn.New("acme", "bot", "b")},
		"one on an errand": {GRN: person, Errand: &user.Errand{}},
		"one acting for":   {GRN: person, OnBehalfOf: grn.New(grn.RootOwner, user.ServiceType, "bob")},
	} {
		t.Run(name, func(t *testing.T) {
			c := &caller{org: acme, user: u}
			calls, err := s.listedCalls(r, c, inboxAsk{}, nil)
			require.NoError(t, err)
			assert.Empty(t, calls)
			n, err := s.yourCalls(r, c)
			require.NoError(t, err)
			assert.Zero(t, n)
			cards, err := s.callCards(r.Context(), acme, u, "", false, listfilter.Cursor{}, 1)
			require.NoError(t, err)
			assert.Empty(t, cards)
		})
	}
}
