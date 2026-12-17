package modelkey

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/garamsh/mvmd/lib/machineapi"
	"github.com/garamsh/mvmd/lib/sealed"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

const caller = "garam"

// gateway is a Machine API that holds the caller's secrets as it was
// given them and lists keys.
type gateway struct {
	mu      sync.Mutex
	keys    []machineapi.GatewayKey
	secrets map[string]machineapi.SecretRequest
	deleted []string
}

func (g *gateway) Caller() string { return caller }

func (g *gateway) GatewayKeys(context.Context) ([]machineapi.GatewayKey, error) {
	return g.keys, nil
}

func (g *gateway) PutSecret(_ context.Context, name string, r machineapi.SecretRequest) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.secrets[name] = r
	return nil
}

func (g *gateway) DeleteSecret(_ context.Context, name string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.secrets, name)
	g.deleted = append(g.deleted, name)
	return nil
}

// memory is a Store in memory that keeps what it is given, the sealed
// value included, so a test reads what garam would hold.
type memory struct {
	mu   sync.Mutex
	keys map[string]Stored
}

func (m *memory) id(org grn.GRN, name string) string { return org.String() + "|" + name }

func (m *memory) Put(_ context.Context, k Stored) (Key, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, held := m.keys[m.id(k.Org, k.Name)]
	m.keys[m.id(k.Org, k.Name)] = k
	return k.Key, !held, nil
}

func (m *memory) List(_ context.Context, org grn.GRN) ([]Key, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Key
	for _, k := range m.keys {
		if k.Org == org {
			out = append(out, k.Key)
		}
	}
	return out, nil
}

func (m *memory) Get(_ context.Context, org grn.GRN, name string) (Key, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k, ok := m.keys[m.id(org, name)]
	if !ok {
		return Key{}, ErrNotFound
	}
	return k.Key, nil
}

func (m *memory) Delete(_ context.Context, org grn.GRN, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.keys[m.id(org, name)]; !ok {
		return ErrNotFound
	}
	delete(m.keys, m.id(org, name))
	return nil
}

// fixture is a service of one default cluster whose gateway holds
// priv, and the store and the gateway it writes to.
func fixture(t *testing.T) (*Service, *memory, *gateway, *ecdh.PrivateKey) {
	t.Helper()
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	require.NoError(t, err)
	key := machineapi.NewGatewayKey(priv.PublicKey().Bytes())
	other, err := ecdh.X25519().GenerateKey(rand.Reader)
	require.NoError(t, err)
	g := &gateway{secrets: map[string]machineapi.SecretRequest{},
		keys: []machineapi.GatewayKey{machineapi.NewGatewayKey(other.PublicKey().Bytes()), key}}
	store := &memory{keys: map[string]Stored{}}
	return NewService(store, []Cluster{{Name: DefaultCluster, GatewayKeyID: key.ID, Gateway: g}}), store, g, priv
}

// open is what the gateway holding priv opens of the caller's secret
// name: it opens only for the caller, the name and the fields it was
// sealed with.
func open(priv *ecdh.PrivateKey, name string, r machineapi.SecretRequest) ([]byte, error) {
	info, err := r.Fields(caller, name).Info(sealed.ValueLabel)
	if err != nil {
		return nil, err
	}
	return sealed.Open(priv, info, r.Sealed)
}

var acme, globex = grn.Org("acme"), grn.Org("globex")

const value = "sk-ant-secret-value"

// A key is put sealed to the trusted gateway key alone, with its llm
// field, and garam keeps only the sealed value: neither the store nor
// the answer holds the key.
func TestPut_SealsForTheTrustedGatewayKeyAndKeepsNothingThatOpensIt(t *testing.T) {
	s, store, g, priv := fixture(t)
	k, created, err := s.Put(t.Context(), acme, "claude", Write{Cluster: DefaultCluster, Value: value,
		Provider: ProviderAnthropic, AllowedModels: []string{"claude-sonnet-4-5"},
		Limits: Limits{RequestsPerMinute: 30}})
	require.NoError(t, err)
	assert.True(t, created)

	binding, err := grn.ModelKeyBinding(acme.String(), "claude")
	require.NoError(t, err)
	assert.Equal(t, binding, k.Binding)
	sent := g.secrets[binding]
	assert.Empty(t, sent.Value, "no plaintext value is sent")
	assert.Equal(t, g.keys[1].ID, sent.KeyID)
	assert.Equal(t, []string{"api.anthropic.com"}, sent.Hosts)
	assert.Equal(t, machineapi.ProviderLLM, sent.Provider)
	assert.Equal(t, &machineapi.LLM{Provider: machineapi.LLMAnthropic, AllowedModels: []string{"claude-sonnet-4-5"},
		Limits: &machineapi.LLMLimits{RequestsPerMinute: 30}}, sent.LLM)
	require.NoError(t, sent.Check(), "the Machine API takes the secret as sent")
	opened, err := open(priv, binding, sent)
	require.NoError(t, err)
	assert.Equal(t, value, string(opened))

	// The seal binds the llm field: the same value under other models
	// or limits does not open, so no one widens a key without a new seal.
	widened := sent.Clone()
	widened.LLM.AllowedModels = append(widened.LLM.AllowedModels, "claude-opus-4-1")
	_, err = open(priv, binding, widened)
	assert.Error(t, err, "the seal opens under models it was not sealed with")
	unlimited := sent.Clone()
	unlimited.LLM.Limits = nil
	_, err = open(priv, binding, unlimited)
	assert.Error(t, err, "the seal opens without the limits it was sealed with")

	held := store.keys[store.id(acme, "claude")]
	assert.Equal(t, sent.Sealed, held.Sealed)
	raw, err := json.Marshal(held)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), value)
	listed, err := s.List(t.Context(), acme)
	require.NoError(t, err)
	raw, err = json.Marshal(listed)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), value)
	assert.NotContains(t, string(raw), sent.Sealed, "a list answers no sealed value")
}

// Another organization's key of the same name is another secret, and
// what one organization's seal holds opens under no other's binding,
// so another organization's machine, bound to its own, receives
// nothing of it.
func TestPut_AnotherOrganizationsMachineOpensNothingOfIt(t *testing.T) {
	s, _, g, priv := fixture(t)
	a, _, err := s.Put(t.Context(), acme, "claude", Write{Cluster: DefaultCluster, Value: value, Provider: ProviderAnthropic, AllowedModels: sonnet})
	require.NoError(t, err)
	b, _, err := s.Put(t.Context(), globex, "claude", Write{Cluster: DefaultCluster, Value: "sk-globex", Provider: ProviderAnthropic, AllowedModels: sonnet})
	require.NoError(t, err)
	require.NotEqual(t, a.Binding, b.Binding)

	_, err = open(priv, b.Binding, g.secrets[a.Binding])
	assert.Error(t, err, "acme's sealed key opens under globex's binding")
	opened, err := open(priv, b.Binding, g.secrets[b.Binding])
	require.NoError(t, err)
	assert.Equal(t, "sk-globex", string(opened))
}

// A cluster garam is not configured for, and a Machine API that lists
// only another key or the trusted ID with other bytes, are refused
// before anything is sent.
func TestPut_RefusesAClusterOrAGatewayKeyGaramDoesNotTrust(t *testing.T) {
	s, _, g, _ := fixture(t)
	w := Write{Cluster: "elsewhere", Value: value, Provider: ProviderAnthropic, AllowedModels: sonnet}
	_, _, err := s.Put(t.Context(), acme, "claude", w)
	require.ErrorIs(t, err, ErrCluster)

	trusted := g.keys[1]
	g.keys = g.keys[:1]
	w.Cluster = DefaultCluster
	_, _, err = s.Put(t.Context(), acme, "claude", w)
	require.ErrorIs(t, err, ErrGatewayKey)

	forged := trusted
	forged.PublicKey = g.keys[0].PublicKey
	g.keys = []machineapi.GatewayKey{forged}
	_, _, err = s.Put(t.Context(), acme, "claude", w)
	require.ErrorIs(t, err, ErrGatewayKey)
	assert.Empty(t, g.secrets)
}

func TestPut_RefusesWhatTheGatewayWouldNotTake(t *testing.T) {
	s, _, g, _ := fixture(t)
	for name, w := range map[string]Write{
		"value":     {Provider: ProviderAnthropic, AllowedModels: sonnet},
		"long":      {Value: strings.Repeat("k", MaxValueBytes+1), Provider: ProviderAnthropic, AllowedModels: sonnet},
		"provider":  {Value: value, Provider: "gemini", AllowedModels: sonnet},
		"no models": {Value: value, Provider: ProviderOpenAI},
		"twice":     {Value: value, Provider: ProviderOpenAI, AllowedModels: []string{"gpt", "gpt"}},
		"quote":     {Value: value, Provider: ProviderOpenAI, AllowedModels: []string{`gpt"5`}},
		"too many":  {Value: value, Provider: ProviderOpenAI, AllowedModels: manyModels(machineapi.MaxAllowedModels + 1)},
		"limits":    {Value: value, Provider: ProviderOpenAI, AllowedModels: sonnet, Limits: Limits{TokensPerDay: -1}},
	} {
		w.Cluster = DefaultCluster
		_, _, err := s.Put(t.Context(), acme, "claude", w)
		assert.Error(t, err, name)
		assert.NotContains(t, err.Error(), value, name)
		if len(w.AllowedModels) != 1 {
			assert.ErrorIs(t, err, ErrModels, "%s is refused before anything is sealed", name)
		}
	}
	_, _, err := s.Put(t.Context(), acme, "Not A Label", Write{Cluster: DefaultCluster, Value: value, Provider: ProviderOpenAI, AllowedModels: sonnet})
	assert.ErrorIs(t, err, ErrName)
	assert.Empty(t, g.secrets)
}

// Deleting takes the secret out of the Machine API and then out of
// garam.
func TestDelete_TakesTheSecretOutOfTheClusterFirst(t *testing.T) {
	s, store, g, _ := fixture(t)
	k, _, err := s.Put(t.Context(), acme, "claude", Write{Cluster: DefaultCluster, Value: value, Provider: ProviderAnthropic, AllowedModels: sonnet})
	require.NoError(t, err)
	require.ErrorIs(t, s.Delete(t.Context(), globex, "claude"), ErrNotFound)
	require.NoError(t, s.Delete(t.Context(), acme, "claude"))
	assert.Equal(t, []string{k.Binding}, g.deleted)
	assert.Empty(t, store.keys)
}

var sonnet = []string{"claude-sonnet-4-5"}

// manyModels is n distinct model names.
func manyModels(n int) []string {
	models := make([]string, n)
	for i := range models {
		models[i] = fmt.Sprintf("model-%d", i)
	}
	return models
}

func bot(auth string, accounts []string, model string) json.RawMessage {
	return botOf("claude-code", auth, accounts, model)
}

func botOf(harness, auth string, accounts []string, model string) json.RawMessage {
	b, _ := json.Marshal(map[string]any{"kind": "Bot", "spec": map[string]any{"agent": map[string]any{
		"harness": harness, "auth": auth, "accounts": accounts, "model": model}}})
	return b
}

// A Bot on the default cluster may use only its own organization's
// key, and only for a model the key allows; a model outside them
// receives nothing, since the bot is not placed.
func TestCheckBot_RefusesAnotherOrganizationsKeyAndAModelOutsideAllowedModels(t *testing.T) {
	s, _, _, _ := fixture(t)
	_, _, err := s.Put(t.Context(), acme, "claude", Write{Cluster: DefaultCluster, Value: value,
		Provider: ProviderAnthropic, AllowedModels: []string{"claude-sonnet-4-5"}})
	require.NoError(t, err)

	assert.NoError(t, s.CheckBot(t.Context(), acme, bot("apiKey", []string{"claude"}, "claude-sonnet-4-5")))
	assert.ErrorIs(t, s.CheckBot(t.Context(), globex, bot("apiKey", []string{"claude"}, "claude-sonnet-4-5")), ErrBotKey)
	assert.ErrorIs(t, s.CheckBot(t.Context(), acme, bot("apiKey", []string{"claude"}, "claude-opus-4-1")), ErrBotKey)
	assert.ErrorIs(t, s.CheckBot(t.Context(), acme, bot("apiKey", []string{"claude"}, "")), ErrBotKey)
	assert.ErrorIs(t, s.CheckBot(t.Context(), acme, botOf("codex", "apiKey", []string{"claude"}, "claude-sonnet-4-5")),
		ErrBotKey, "an anthropic key is no key of the harness that calls openai")
	assert.ErrorIs(t, s.CheckBot(t.Context(), acme, botOf("opencode", "apiKey", []string{"claude"}, "claude-sonnet-4-5")),
		ErrBotKey, "a harness that takes no key through the gateway")
	assert.NoError(t, s.CheckBot(t.Context(), acme, bot("subscription", []string{"claude"}, "x")),
		"a bot that reaches its model by a login uses no key")
	assert.NoError(t, s.CheckBot(t.Context(), globex, json.RawMessage(`{"kind":"WorkspaceClass"}`)))
}

// A new Bot on the default cluster that reaches its model by a key and
// names none is not made: an organization with no key is told to
// register a route and its key first, and one with a key to name it.
// A login, a named key and another kind are not this check's.
func TestCheckNewBot_RefusesABotWithNoKeyToReachItsModelWith(t *testing.T) {
	s, _, _, _ := fixture(t)

	err := s.CheckNewBot(t.Context(), acme, bot("apiKey", nil, "claude-sonnet-4-5"))
	assert.ErrorIs(t, err, ErrNoModelRoute, "an organization with no route on the cluster")
	reason, ok := errorx.ReasonOf(err)
	require.True(t, ok)
	assert.Equal(t, ReasonNoModelRoute, reason.Code)
	assert.Equal(t, errorx.KindFailedPrecondition, errorx.KindOf(err))

	_, _, err = s.Put(t.Context(), acme, "claude", Write{Cluster: DefaultCluster, Value: value,
		Provider: ProviderAnthropic, AllowedModels: []string{"claude-sonnet-4-5"}})
	require.NoError(t, err)
	assert.ErrorIs(t, s.CheckNewBot(t.Context(), acme, bot("apiKey", nil, "claude-sonnet-4-5")), ErrBotKey,
		"a key the bot could name, and does not")
	assert.ErrorIs(t, s.CheckNewBot(t.Context(), globex, bot("apiKey", nil, "claude-sonnet-4-5")), ErrNoModelRoute,
		"another organization's key is no route of this one's")
	assert.NoError(t, s.CheckNewBot(t.Context(), acme, bot("apiKey", []string{"claude"}, "claude-sonnet-4-5")))
	assert.NoError(t, s.CheckNewBot(t.Context(), globex, bot("subscription", nil, "")),
		"a bot that signs in from its workspace needs no route")
	assert.NoError(t, s.CheckNewBot(t.Context(), globex, json.RawMessage(`{"kind":"WorkspaceClass"}`)))
}

// The Machine API is sent the sealed value with its llm field on the
// secret's path, and its refusal says what it said without a value.
func TestMachineAPI_PutsTheSealedSecretWithItsLLMField(t *testing.T) {
	var path string
	var body map[string]any
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.Method + " " + r.URL.Path
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		if strings.HasSuffix(r.URL.Path, "/refused") {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"error":"keyId names no gateway key","code":"invalid"}`))
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	base, err := url.Parse(srv.URL)
	require.NoError(t, err)
	m := &machineAPI{base: base, http: srv.Client(), caller: caller}

	r := machineapi.SecretRequest{Sealed: "c2VhbGVk", KeyID: "k", Hosts: []string{"api.openai.com"},
		Provider: machineapi.ProviderLLM, LLM: &machineapi.LLM{Provider: machineapi.LLMOpenAI,
			AllowedModels: []string{"gpt-5"}, Limits: &machineapi.LLMLimits{TokensPerDay: 9}}}
	require.NoError(t, m.PutSecret(t.Context(), "mk-1", r))
	assert.Equal(t, "PUT /machines/v1alpha1/secrets/mk-1", path)
	assert.Equal(t, "c2VhbGVk", body["sealed"])
	assert.Equal(t, "k", body["keyId"])
	assert.NotContains(t, body, "value")
	assert.Equal(t, "llm", body["provider"])
	assert.Equal(t, map[string]any{"provider": "openai", "allowedModels": []any{"gpt-5"},
		"limits": map[string]any{"tokensPerDay": float64(9)}}, body["llm"])

	err = m.PutSecret(t.Context(), "refused", r)
	require.ErrorIs(t, err, ErrRefused)
	assert.Contains(t, err.Error(), "keyId names no gateway key")
}
