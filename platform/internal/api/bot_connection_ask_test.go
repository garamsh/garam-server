package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/ca"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam/lib/grn"
)

// askedStore is a connection of a person's work alone, whose one tool
// the bot's value does not allow without asking.
type askedStore struct{ *memConnections }

func (askedStore) Get(_ context.Context, org grn.GRN, name string) (connection.Record, connection.Sealed, error) {
	return connection.Record{Org: org, Name: name, Provider: "mail", Called: true,
		Status: connection.StatusConnected}, connection.Sealed{}, nil
}

func (askedStore) BotConnections(context.Context, grn.GRN, grn.GRN) ([]connection.BotConnection, error) {
	return []connection.BotConnection{{Name: "mail", Provider: "mail", Called: true, Value: connection.ValueAsk,
		Status: connection.StatusConnected}}, nil
}

func (askedStore) ToolList(context.Context, grn.GRN, string) (connection.ToolList, error) {
	return connection.ToolList{ReadAt: time.Now(),
		Tools: []connection.Tool{{Name: "send", InputSchema: json.RawMessage(`{"type":"object"}`)}}}, nil
}

func (askedStore) ValueOf(context.Context, grn.GRN, string, grn.GRN) (connection.Value, error) {
	return connection.ValueAsk, nil
}

// unmadeCalls holds no call, and makes none.
type unmadeCalls struct{ ownedBy }

func (unmadeCalls) Run(_ context.Context, _, _ grn.GRN, run uuid.UUID, _ bool) (connection.CallRun, error) {
	return connection.CallRun{ID: run, ForPerson: true}, nil
}

func (unmadeCalls) ByRequest(context.Context, grn.GRN, grn.GRN, uuid.UUID) (connection.Call, bool, error) {
	return connection.Call{}, false, nil
}

type allowingRules struct{}

func (allowingRules) Allowed(context.Context, grn.GRN, grn.GRN, []string) (bool, error) {
	return true, nil
}

func (allowingRules) Each(_ context.Context, _, _ grn.GRN, targets []string) ([]bool, error) {
	out := make([]bool, len(targets))
	for i := range out {
		out[i] = true
	}
	return out, nil
}

type neverSwitchedOff struct{}

func (neverSwitchedOff) SwitchedOff(context.Context, grn.GRN, grn.GRN) (bool, error) {
	return false, nil
}

// TestBotConnectionCall_ThatAsksNobodyIsRefusedWhereItWouldBeAsked
// holds the two halves a caller that may have nobody asked goes by: the
// list says `refuseAsked` is read, and the call sent with it is refused
// before who answers is looked for.
func TestBotConnectionCall_ThatAsksNobodyIsRefusedWhereItWouldBeAsked(t *testing.T) {
	d := newBotCalling(t)
	sealer, err := ca.NewAESGCMSealer(make([]byte, ca.KeySize))
	require.NoError(t, err)
	store := askedStore{newMemConnections()}
	service := connection.NewService(store, connection.Config{
		Providers: connection.Providers{List: []connection.Provider{
			{ID: "mail", PersonOnly: true, MCP: &connection.MCPServer{}}}},
		Sealer: sealer, Caller: struct{ connection.Caller }{}, Switches: neverSwitchedOff{},
	})
	d.f.server.WithConnections(service).WithConnectionCalls(connection.NewCalls(
		connection.NewAsks(service, unmadeCalls{}, allowingRules{}), d.held))

	listed := d.as(t, byPerson, http.MethodGet, d.route("/connection-tools"), "")
	require.Equal(t, http.StatusOK, listed.Code, listed.Body.String())
	got := decodeBody[apigen.BotConnectionToolList](t, listed)
	require.NotNil(t, got.RefusesAsked)
	assert.True(t, *got.RefusesAsked)
	require.Len(t, got.Tools, 1)
	require.NotNil(t, got.Tools[0].PersonOnly)
	assert.True(t, *got.Tools[0].PersonOnly)

	call := strings.Replace(aCall(""), `"drive","tool":"search"`, `"mail","tool":"send"`, 1)
	call = strings.Replace(call, `{"requestId"`, `{"refuseAsked":true,"requestId"`, 1)
	rec := d.as(t, botrun.Standing{Kind: botrun.KindGiven}, http.MethodPost, d.route("/connection-calls"), call)
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "connection.asked_first")
}
