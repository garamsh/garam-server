package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// AgentAuthAPIKey is the spec.agent.auth of a Bot that reaches its
// model by a key (interface 1's AUTH-1, release 0.10.0).
const AgentAuthAPIKey = "apiKey"

// agentAuthSubscription is the spec.agent.auth of a Bot that reaches
// its model by a person's subscription (AUTH-1).
const agentAuthSubscription = "subscription"

// ReasonClusterSubscription is the reason of ErrClusterSubscription.
const ReasonClusterSubscription = "cluster_subscription"

// ErrClusterSubscription refuses writing a Bot of an organization, which
// runs on a cluster, whose spec.agent.auth is subscription.
var ErrClusterSubscription = errorx.NewWithReason(errorx.KindInvalidArgument,
	errorx.Reason{Code: ReasonClusterSubscription},
	"a bot that runs on a cluster reaches its model with an API key")

// checkClusterAuth refuses object, about to be written on g, where it
// is a cluster's Bot that names a subscription.
func checkClusterAuth(g grn.GRN, object json.RawMessage) error {
	if strings.HasPrefix(g.Organization, personalOwnerPrefix) {
		return nil
	}
	if !OnSubscription(object) {
		return nil
	}
	return ErrClusterSubscription
}

// OnSubscription reports whether object is a Bot that reaches its model
// by a person's subscription. One written before the API refused it on
// a cluster still does.
func OnSubscription(object json.RawMessage) bool {
	on, err := ReadSubscription(object)
	return err == nil && on
}

// ReadSubscription is OnSubscription that answers an error for an object
// that does not read, where taking it for none would let something
// start.
func ReadSubscription(object json.RawMessage) (bool, error) {
	var bot struct {
		Kind string `json:"kind"`
		Spec struct {
			Agent struct {
				Auth string `json:"auth"`
			} `json:"agent"`
		} `json:"spec"`
	}
	if err := json.Unmarshal(object, &bot); err != nil {
		return false, errorx.Wrap(err, "read how a bot reaches its model", errorx.KindInternal)
	}
	return bot.Kind == BotKind && bot.Spec.Agent.Auth == agentAuthSubscription, nil
}

// IsNewDeclaration reports whether a write under id on g makes a
// declaration rather than the next generation of one: id is empty, so
// one is drawn, or g holds none under it.
func IsNewDeclaration(ctx context.Context, declarations DeclarationStore, g grn.GRN, id string) (bool, error) {
	if id == "" {
		return true, nil
	}
	_, err := declarations.GetDeclaration(ctx, g, id)
	if errors.Is(err, ErrDeclarationNotFound) {
		return true, nil
	}
	return false, err
}

// WithDefaultAgentAuth answers raw, the object of a declaration about
// to be made on g, with spec.agent.auth apiKey where it is a Bot of an
// organization whose agent names none: an organization's bot reaches
// its model through the route and key its cluster holds (garam-bot ADR
// 0097 decision 4). A person's
// bot, a Bot that names an auth or no agent, and any other object are
// answered as they are; the parser says what is wrong with one it
// refuses.
func WithDefaultAgentAuth(g grn.GRN, raw []byte) ([]byte, error) {
	if strings.HasPrefix(g.Organization, personalOwnerPrefix) {
		return raw, nil
	}
	var parsed map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&parsed) != nil || parsed["kind"] != BotKind {
		return raw, nil
	}
	spec, _ := parsed["spec"].(map[string]any)
	agent, ok := spec["agent"].(map[string]any)
	if !ok {
		return raw, nil
	}
	if auth, named := agent["auth"]; named && auth != "" {
		return raw, nil
	}
	agent["auth"] = AgentAuthAPIKey
	out, err := json.Marshal(parsed)
	if err != nil {
		return nil, errorx.Wrap(err, "encode a declared object", errorx.KindInternal)
	}
	return out, nil
}
