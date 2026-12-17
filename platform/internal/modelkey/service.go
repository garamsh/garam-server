package modelkey

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/garamsh/mvmd/lib/machineapi"
	"github.com/garamsh/mvmd/lib/sealed"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Service seals, puts and deletes an organization's model keys.
type Service struct {
	store    Store
	clusters map[string]Cluster
	now      func() time.Time
}

// NewService answers a Service keeping keys in store for clusters.
func NewService(store Store, clusters []Cluster) *Service {
	byName := make(map[string]Cluster, len(clusters))
	for _, c := range clusters {
		byName[c.Name] = c
	}
	return &Service{store: store, clusters: byName, now: time.Now}
}

// Put seals w's value for its cluster's gateway, puts it in the
// cluster's Machine API under the key's binding, and keeps the key
// sealed, replacing what the organization held under name. It answers
// the key, never its value, and whether this made it. A Machine API
// that refuses or cannot be reached leaves the key as it was here.
func (s *Service) Put(ctx context.Context, org grn.GRN, name string, w Write) (Key, bool, error) {
	if grn.CheckModelKeyName(name) != nil {
		return Key{}, false, ErrName
	}
	if err := w.check(); err != nil {
		return Key{}, false, err
	}
	cluster, ok := s.clusters[w.Cluster]
	if !ok {
		return Key{}, false, ErrCluster
	}
	binding, err := grn.ModelKeyBinding(org.String(), name)
	if err != nil {
		return Key{}, false, errorx.Wrap(err, "name the model key's binding", errorx.KindInternal)
	}
	key, err := trustedKey(ctx, cluster)
	if err != nil {
		return Key{}, false, err
	}
	models := slices.Clone(w.AllowedModels)
	request := machineapi.SecretRequest{
		Hosts:    []string{w.Provider.Host()},
		Provider: machineapi.ProviderLLM,
		LLM:      &machineapi.LLM{Provider: string(w.Provider), AllowedModels: models},
	}
	if w.Limits != (Limits{}) {
		request.LLM.Limits = &machineapi.LLMLimits{
			RequestsPerMinute: w.Limits.RequestsPerMinute, TokensPerDay: w.Limits.TokensPerDay}
	}
	// The seal binds every field but the value, the llm field with it
	// (mvmd ADR 0104 item 5, ADR 0111 item 1), so the request is whole
	// before it is sealed, and checked as the Machine API checks it.
	r, err := machineapi.SealSecret(key, cluster.Gateway.Caller(), binding, request, []byte(w.Value), nil)
	if err != nil {
		return Key{}, false, errorx.Wrap(ErrRefused, err.Error())
	}
	if err := r.Check(); err != nil {
		return Key{}, false, errorx.Wrap(ErrRefused, err.Error())
	}
	if err := cluster.Gateway.PutSecret(ctx, binding, r); err != nil {
		return Key{}, false, err
	}
	return s.store.Put(ctx, Stored{Key: Key{
		Org: org, Name: name, Cluster: cluster.Name, Provider: w.Provider,
		AllowedModels: models, Limits: w.Limits, Binding: binding, KeyID: r.KeyID,
		CreatedAt: s.now(), UpdatedAt: s.now(),
	}, Sealed: r.Sealed})
}

// trustedKey is the gateway key a value is sealed to: the one whose ID
// garam is configured with for the cluster, and only where the Machine
// API lists it with that ID's bytes and the algorithm the seal uses. A
// key the Machine API lists is never sealed to on its word alone, and
// any other it lists is refused (ADR-0247 decision 4).
func trustedKey(ctx context.Context, cluster Cluster) (machineapi.GatewayKey, error) {
	listed, err := cluster.Gateway.GatewayKeys(ctx)
	if err != nil {
		return machineapi.GatewayKey{}, err
	}
	for _, k := range listed {
		if k.ID != cluster.GatewayKeyID {
			continue
		}
		if sealed.KeyID(k.PublicKey) != k.ID || k.Algorithm != sealed.Algorithm {
			return machineapi.GatewayKey{}, errorx.Wrap(ErrGatewayKey,
				"the Machine API lists the key "+k.ID+" with another public key or algorithm")
		}
		return k, nil
	}
	return machineapi.GatewayKey{}, errorx.Wrap(ErrGatewayKey,
		"the Machine API does not list the key "+cluster.GatewayKeyID)
}

// List answers the organization's keys, never a value.
func (s *Service) List(ctx context.Context, org grn.GRN) ([]Key, error) {
	return s.store.List(ctx, org)
}

// Delete takes the key out of its cluster's Machine API and then out
// of garam. A running bot that used it is refused by the gateway from
// then on.
func (s *Service) Delete(ctx context.Context, org grn.GRN, name string) error {
	k, err := s.store.Get(ctx, org, name)
	if err != nil {
		return err
	}
	if cluster, ok := s.clusters[k.Cluster]; ok {
		if err := cluster.Gateway.DeleteSecret(ctx, k.Binding); err != nil {
			return err
		}
	}
	return s.store.Delete(ctx, org, name)
}

// harnessProviders is the model API of each harness that takes a model
// key through the LLM gateway, whose base URL and key variables the
// default cluster's connector sets (connector defaultcluster).
var harnessProviders = map[string]Provider{
	"claude-code": ProviderAnthropic,
	"codex":       ProviderOpenAI,
}

// CheckNewBot refuses making, on org's default-cluster instance, a Bot
// that reaches its model by a key (`agent.auth: apiKey`) and names no
// account: ErrNoModelRoute where org holds no model key for the default
// cluster, so the person registers one first, and ErrBotKey where it
// holds one the Bot could name. A bot is never made with nothing to
// reach its model with (garam-bot ADR 0097 decision 4). A next
// generation is CheckBot's alone, so a bot made before is not refused
// a change for it.
func (s *Service) CheckNewBot(ctx context.Context, org grn.GRN, object json.RawMessage) error {
	var bot struct {
		Kind string `json:"kind"`
		Spec struct {
			Agent struct {
				Auth     string   `json:"auth"`
				Accounts []string `json:"accounts"`
			} `json:"agent"`
		} `json:"spec"`
	}
	if json.Unmarshal(object, &bot) != nil || bot.Kind != "Bot" ||
		bot.Spec.Agent.Auth != "apiKey" || len(bot.Spec.Agent.Accounts) > 0 {
		return nil
	}
	keys, err := s.store.List(ctx, org)
	if err != nil {
		return err
	}
	for _, k := range keys {
		if k.Cluster == DefaultCluster {
			return errorx.Wrap(ErrBotKey, "name one of the organization's model keys in spec.agent.accounts")
		}
	}
	return ErrNoModelRoute
}

// CheckBot refuses a declaration placed on org's default-cluster
// instance whose Bot reaches its model by a key (`agent.auth: apiKey`)
// and names an account that is no model key of org sealed for the
// default cluster; or whose first account, the one its engine is bound
// to, is the key of another model API than its harness calls, or does
// not allow its model or worker model. A key allows named models alone
// (mvmd ADR 0111 item 5), so such a Bot names its model. Any other
// object, and a Bot that names no account, is no concern of a model
// key's.
func (s *Service) CheckBot(ctx context.Context, org grn.GRN, object json.RawMessage) error {
	var bot struct {
		Kind string `json:"kind"`
		Spec struct {
			Agent struct {
				Harness     string   `json:"harness"`
				Auth        string   `json:"auth"`
				Accounts    []string `json:"accounts"`
				Model       string   `json:"model"`
				WorkerModel string   `json:"workerModel"`
			} `json:"agent"`
		} `json:"spec"`
	}
	if json.Unmarshal(object, &bot) != nil || bot.Kind != "Bot" {
		return nil
	}
	agent := bot.Spec.Agent
	if agent.Auth != "apiKey" || len(agent.Accounts) == 0 {
		return nil
	}
	for i, account := range agent.Accounts {
		k, err := s.store.Get(ctx, org, account)
		switch {
		case errors.Is(err, ErrNotFound):
			return errorx.Wrap(ErrBotKey, "the organization holds no model key "+account)
		case err != nil:
			return err
		case k.Cluster != DefaultCluster:
			return errorx.Wrap(ErrBotKey, "the model key "+account+" is sealed for the cluster "+k.Cluster)
		case i > 0:
			continue
		}
		// The harness's own default is a model no one named, and the
		// gateway refuses a request for a model the key does not name;
		// an empty worker model runs on the bot's model.
		if provider, ok := harnessProviders[agent.Harness]; !ok || provider != k.Provider {
			return errorx.Wrap(ErrBotKey, "the model key "+account+" is for "+string(k.Provider)+
				", which the harness "+agent.Harness+" does not call through the gateway")
		}
		if agent.Model == "" {
			return errorx.Wrap(ErrBotKey, "the model key "+account+" allows named models only")
		}
		for _, model := range []string{agent.Model, agent.WorkerModel} {
			if model != "" && !k.Allows(model) {
				return errorx.Wrap(ErrBotKey, "the model key "+account+" does not allow "+model)
			}
		}
	}
	return nil
}
