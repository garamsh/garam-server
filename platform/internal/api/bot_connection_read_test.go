package api_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam/lib/grn"
)

// readStore is a bot that was given connections.
type readStore struct {
	*memConnections
	had []connection.BotConnection
}

func (readStore) Holds(context.Context, grn.GRN, grn.GRN) (bool, error) { return true, nil }

func (s readStore) BotConnections(context.Context, grn.GRN, grn.GRN) ([]connection.BotConnection, error) {
	return append([]connection.BotConnection(nil), s.had...), nil
}

func (readStore) Answerer(context.Context, grn.GRN, grn.GRN) (connection.Answerer, error) {
	return connection.Answerer{Settable: true}, nil
}

// ownedBy is a store of calls that knows no bot's owner but the zero one.
type ownedBy struct{ connection.CallStore }

func (ownedBy) Owner(context.Context, grn.GRN, grn.GRN) (grn.GRN, error) { return grn.GRN{}, nil }

// forbids keeps a bot from the targets named.
type forbids struct {
	connection.Rules
	target string
}

func (f forbids) Each(_ context.Context, _, _ grn.GRN, targets []string) ([]bool, error) {
	out := make([]bool, len(targets))
	for i, t := range targets {
		out[i] = t != f.target
	}
	return out, nil
}

type botReadingFixture struct {
	*registrationFixture
	base string
	bot  grn.GRN
}

// newBotReading is a registered bot member-sub owns, with a connection
// that works for a person alone and one a rule keeps it from.
func newBotReading(t *testing.T) botReadingFixture {
	t.Helper()
	r := newRegistrationFixture(t)
	bot := grn.New(r.slug, "bot", "b1")
	r.store.bots = append(r.store.bots, registration.Bot{GRN: bot, Organization: orgGRNOf(r.slug),
		Owner: userGRNOf("member-sub"), Name: "B1", State: registration.StateActive})
	store := readStore{memConnections: newMemConnections(), had: []connection.BotConnection{
		{Name: "mail", Provider: "mail", Account: "a@mail.example", Called: true, Value: connection.ValueAsk,
			Status: connection.StatusConnected},
		{Name: "shut", Provider: "drive", Account: "a@drive.example", Called: true,
			Status: connection.StatusReconnectNeeded},
	}}
	providers := connection.Providers{List: []connection.Provider{
		{ID: "mail", PersonOnly: true, Attribution: &connection.Attribution{
			Name: "Mail", URL: "https://mail.example", Mark: "mail"}}, {ID: "drive"}}}
	service := connection.NewService(store, connection.Config{Providers: providers})
	r.server.WithConnections(service)
	r.server.WithConnectionCalls(connection.NewCalls(
		connection.NewAsks(service, ownedBy{}, forbids{target: "shut"}), brokenMarker{}))
	return botReadingFixture{registrationFixture: r, base: "/orgs/" + r.slug + "/bots/b1", bot: bot}
}

func (f botReadingFixture) connections(t *testing.T, who *http.Cookie) apigen.BotConnectionList {
	t.Helper()
	rec := f.do(t, http.MethodGet, f.base+"/connections", "", who)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	return decodeBody[apigen.BotConnectionList](t, rec)
}

func TestBotConnections_AreAnsweredWithWhatKeepsABotFromThem(t *testing.T) {
	f := newBotReading(t)
	f.allowed[permission{userGRNOf("admin-sub"), org.ActionBotConfigure}] = true

	got := f.connections(t, f.admin)

	require.Len(t, got.Connections, 2)
	assert.True(t, *got.MayChange)
	require.NotNil(t, got.Connections[0].PersonOnly)
	assert.True(t, *got.Connections[0].PersonOnly)
	assert.Nil(t, got.Connections[0].Unusable)
	assert.Equal(t, "a@mail.example", *got.Connections[0].Account)
	assert.Equal(t, &apigen.Attribution{Name: "Mail", Url: "https://mail.example", Mark: "mail"},
		got.Connections[0].Attribution)
	assert.Nil(t, got.Connections[1].Attribution)
	assert.Nil(t, got.Connections[1].PersonOnly)
	require.NotNil(t, got.Connections[1].Unusable)
	assert.Equal(t, "blocked", *got.Connections[1].Unusable, "before that it needs connecting again")
}

// TestBotConnections_TheOwnerOfARegisteredBotReadsAndChangesNothing
// holds who reads what a bot is given beside who configures it.
func TestBotConnections_TheOwnerOfARegisteredBotReadsAndChangesNothing(t *testing.T) {
	f := newBotReading(t)

	got := f.connections(t, f.member)
	require.Len(t, got.Connections, 2)
	require.NotNil(t, got.MayChange)
	assert.False(t, *got.MayChange)
	for _, c := range got.Connections {
		assert.Nil(t, c.Account, "an account is the administrator's to read")
	}
	rec := f.do(t, http.MethodGet, f.base+"/answerer", "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	answerer := decodeBody[apigen.BotAnswerer](t, rec)
	require.NotNil(t, answerer.MayChange)
	assert.False(t, *answerer.MayChange)

	for _, route := range []struct{ method, path, body string }{
		{http.MethodPut, "/connections/mail", `{"value":"allow"}`},
		{http.MethodDelete, "/connections/mail", ""},
		{http.MethodPut, "/answerer", `{"answerer":"grn:root/iam/user/member-sub"}`},
	} {
		rec := f.do(t, route.method, f.base+route.path, route.body, f.member)
		assert.Equal(t, http.StatusForbidden, rec.Code, "%s %s: %s", route.method, route.path, rec.Body)
	}

	f.allowed[permission{userGRNOf("member-sub"), org.ActionOrgUpdate}] = true
	assert.Equal(t, "a@mail.example", *f.connections(t, f.member).Connections[0].Account)

	for _, path := range []string{"/connections", "/answerer"} {
		assert.Equal(t, http.StatusForbidden, f.do(t, http.MethodGet, f.base+path, "", f.reader).Code,
			"%s by a member who owns no such bot", path)
		other := "/orgs/" + f.slug + "/bots/" + uuid.NewString() + path
		assert.Equal(t, http.StatusForbidden, f.do(t, http.MethodGet, other, "", f.member).Code,
			"%s of another bot", path)
	}
	f.store.bots[len(f.store.bots)-1].State = registration.StateEnded
	assert.Equal(t, http.StatusForbidden, f.do(t, http.MethodGet, f.base+"/connections", "", f.member).Code,
		"a registration that no longer stands")
}

// TestBotConnections_ASuspendedOwnerReadsNothing holds the owner's way in
// to their membership, which no policy is asked of.
func TestBotConnections_ASuspendedOwnerReadsNothing(t *testing.T) {
	f := newBotReading(t)
	_, err := f.orgs.SuspendMember(testCtx(t), orgGRNOf(f.slug), userGRNOf("member-sub"), "")
	require.NoError(t, err)

	for _, path := range []string{"/connections", "/answerer"} {
		rec := f.do(t, http.MethodGet, f.base+path, "", f.member)
		assert.Equal(t, http.StatusForbidden, rec.Code, "%s %s", path, rec.Body.String())
	}
}
