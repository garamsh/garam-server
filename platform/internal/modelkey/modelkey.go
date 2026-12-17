// Package modelkey keeps an organization's model API keys for the
// clusters garam runs (ADR-0247 decision 4, ADR-0307). A key is sealed
// with the public key of the cluster's gateway the moment it is
// entered, put in the cluster's Machine API as garam's caller secret,
// and kept here only sealed: nothing garam holds opens it, and no
// answer ever carries it.
package modelkey

import (
	"context"
	"slices"
	"time"

	"github.com/garamsh/mvmd/lib/machineapi"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// DefaultCluster is the name of the cluster every organization's
// default-cluster instance runs on (ADR-0246), in the clusters file.
const DefaultCluster = "default"

// MaxValueBytes is the most bytes a key holds, as the Machine API takes
// a secret's value.
const MaxValueBytes = machineapi.MaxSecretBytes

// Provider is the provider of a model key.
type Provider string

// The providers of a model key, each with the one host its key goes to,
// the model APIs of an llm secret (mvmd ADR 0111).
const (
	ProviderAnthropic Provider = machineapi.LLMAnthropic
	ProviderOpenAI    Provider = machineapi.LLMOpenAI
)

// Host is the one host the provider's key is put in a request to.
func (p Provider) Host() string {
	if p == ProviderOpenAI {
		return "api.openai.com"
	}
	return "api.anthropic.com"
}

func (p Provider) valid() bool { return p == ProviderAnthropic || p == ProviderOpenAI }

// Limits are what the organization lets its bots use of a key, which
// the gateway keeps. Zero is no limit. They are the organization's own
// and never a plan limit.
type Limits struct {
	RequestsPerMinute int64 `json:"requestsPerMinute"`
	TokensPerDay      int64 `json:"tokensPerDay"`
}

// Key is a model key as garam answers it: never its value, sealed or
// not.
type Key struct {
	Org  grn.GRN
	Name string
	// Cluster is the garam-run cluster the key is sealed for.
	Cluster  string
	Provider Provider
	// AllowedModels are the 1 to machineapi.MaxAllowedModels models the
	// key may be used for: the gateway refuses a request for any other,
	// and one that names none (mvmd ADR 0111 item 5).
	AllowedModels []string
	Limits        Limits
	// Binding is the name of the caller's secret in the cluster, and
	// of the LLM gateway's path, grn.ModelKeyBinding.
	Binding string
	// KeyID is the gateway key the value is sealed to.
	KeyID     string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Stored is a Key with its sealed value, as the store writes it.
type Stored struct {
	Key
	Sealed string
}

// Write is what the organization enters for a key. Value is read once,
// sealed and dropped.
type Write struct {
	Cluster       string
	Value         string
	Provider      Provider
	AllowedModels []string
	Limits        Limits
}

// Store keeps the sealed keys.
type Store interface {
	// Put writes or replaces the key, answering it as stored and
	// whether this made it.
	Put(ctx context.Context, k Stored) (Key, bool, error)
	// List answers the organization's keys by name.
	List(ctx context.Context, org grn.GRN) ([]Key, error)
	// Get answers one key, ErrNotFound where the organization holds
	// none of that name.
	Get(ctx context.Context, org grn.GRN, name string) (Key, error)
	// Delete removes one key, ErrNotFound where there was none.
	Delete(ctx context.Context, org grn.GRN, name string) error
}

// ReasonNoModelRoute is the reason of ErrNoModelRoute.
const ReasonNoModelRoute = "no_model_route"

// The refusals of a model key.
var (
	ErrName = errorx.NewWithCode(errorx.KindInvalidArgument, "model_key.name",
		"a model key's name is a DNS label of at most 63 characters", nil)
	ErrValue = errorx.NewWithCode(errorx.KindInvalidArgument, "model_key.value",
		"a model key needs a value of at most 8 KiB", nil)
	ErrProvider = errorx.NewWithCode(errorx.KindInvalidArgument, "model_key.provider",
		"a model key's provider is anthropic or openai", nil)
	ErrModels = errorx.NewWithCode(errorx.KindInvalidArgument, "model_key.models",
		"a model key allows 1 to 64 models, each named once by 1 to 128 visible ASCII characters with no quote or backslash", nil)
	ErrLimits = errorx.NewWithCode(errorx.KindInvalidArgument, "model_key.limits",
		"a limit is zero for none, or above", nil)
	ErrCluster = errorx.NewWithCode(errorx.KindInvalidArgument, "model_key.cluster",
		"garam seals a model key only for a cluster it runs", nil)
	ErrNotFound = errorx.NewWithCode(errorx.KindNotFound, "model_key.not_found",
		"no such model key", nil)
	// ErrBotKey is a Bot on the default cluster that names an account
	// the organization holds no model key of for that cluster, or a
	// model the key does not allow.
	ErrBotKey = errorx.NewWithCode(errorx.KindInvalidArgument, "model_key.bot",
		"a bot on the default cluster uses a model key of its organization, and a model it allows", nil)
	// ErrNoModelRoute refuses making a Bot on the default cluster that
	// reaches its model by a key and names none, for an organization
	// that holds no model key for that cluster: a bot made so would have
	// nothing to reach its model with (garam-bot ADR 0097 decision 4).
	// Its reason lets a screen show the guidance in its own words.
	ErrNoModelRoute = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: ReasonNoModelRoute},
		"register a model route and its key on the cluster first")
	// ErrGatewayKey is a cluster whose Machine API does not list the
	// gateway key garam is configured to trust, or lists it otherwise.
	ErrGatewayKey = errorx.NewWithCode(errorx.KindFailedPrecondition, "model_key.gateway_key",
		"the cluster's Machine API does not list the gateway key garam trusts for it", nil)
	// ErrRefused is a Machine API that refused the secret; what it
	// said never quotes a value.
	ErrRefused = errorx.NewWithCode(errorx.KindFailedPrecondition, "model_key.refused",
		"the cluster's Machine API refused the model key", nil)
	// ErrUnreachable is a Machine API that could not be reached.
	ErrUnreachable = errorx.NewWithCode(errorx.KindUnavailable, "model_key.unreachable",
		"the cluster's Machine API could not be reached", nil)
)

// check refuses a write the gateway would not take, before anything is
// sealed. No refusal quotes the value.
func (w Write) check() error {
	if w.Value == "" || len(w.Value) > MaxValueBytes {
		return ErrValue
	}
	if !w.Provider.valid() {
		return ErrProvider
	}
	if len(w.AllowedModels) == 0 || len(w.AllowedModels) > machineapi.MaxAllowedModels {
		return ErrModels
	}
	for i, m := range w.AllowedModels {
		if !machineapi.IsModel(m) || slices.Contains(w.AllowedModels[:i], m) {
			return ErrModels
		}
	}
	if w.Limits.RequestsPerMinute < 0 || w.Limits.TokensPerDay < 0 {
		return ErrLimits
	}
	return nil
}

// Allows reports whether the key may be used for model.
func (k Key) Allows(model string) bool {
	return slices.Contains(k.AllowedModels, model)
}
