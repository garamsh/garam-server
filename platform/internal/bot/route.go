package bot

import (
	"encoding/json"
	"slices"
	"strings"

	connection "github.com/garamsh/garam/bot/api/cluster-connection/v1alpha1"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ReasonNoModelRoute is the reason of ErrNoModelRoute, which a screen
// shows in its own words.
const ReasonNoModelRoute = "no_model_route"

var (
	// ErrBotRoute is a Bot that reaches its model by a key and names a
	// route the latest report of the instance it is placed on does not
	// carry as a model route, or one that does not serve its harness or
	// allow its model (garam ADR-0341).
	ErrBotRoute = errorx.NewWithCode(errorx.KindInvalidArgument, "model_route.bot",
		"a bot names a model route its cluster reported, for its harness and a model the route allows", nil)
	// ErrNoModelRoute refuses making a Bot that reaches its model by a
	// key and names no route, on an instance whose latest report carries
	// no model route its harness can use: a bot made so would have
	// nothing to reach its model with (garam-bot ADR 0097 decision 4).
	ErrNoModelRoute = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: ReasonNoModelRoute},
		"register a model route and its key on the cluster first")
)

// harnessProviders is the model API of each harness that calls one
// provider alone; another harness may use a route of either.
var harnessProviders = map[string]string{
	"claude-code": "anthropic",
	"codex":       "openai",
}

// companies names the company of each model API.
var companies = map[string]string{"anthropic": "Anthropic", "openai": "OpenAI"}

// AI is which AI runs a declared bot, as its declaration reads. Company
// is empty where it is not known, and Model where the engine chooses.
type AI struct {
	Engine  string
	Company string
	Model   string
}

// DeclaredAI reads the AI of the Bot that object declares on a cluster
// whose latest report is r, nil for none. The company is that of the
// first model route a Bot reaching its model by a key names, else of an
// engine that calls one provider alone. False where object names no
// engine.
func DeclaredAI(object json.RawMessage, r *Report) (AI, bool) {
	var declared struct {
		Spec struct {
			Agent struct {
				Harness  string   `json:"harness"`
				Auth     string   `json:"auth"`
				Accounts []string `json:"accounts"`
				Model    string   `json:"model"`
			} `json:"agent"`
		} `json:"spec"`
	}
	if json.Unmarshal(object, &declared) != nil || declared.Spec.Agent.Harness == "" {
		return AI{}, false
	}
	agent := declared.Spec.Agent
	provider := harnessProviders[agent.Harness]
	if agent.Auth == AgentAuthAPIKey && len(agent.Accounts) > 0 {
		for _, route := range ModelRoutes(r) {
			if route.Name == agent.Accounts[0] {
				provider = route.LLM.Provider
				break
			}
		}
	}
	return AI{Engine: agent.Harness, Company: companies[provider], Model: agent.Model}, true
}

// ModelRoutes are the model routes of r, the routes that reach a model
// API, in its order; none where r is nil or carries no routes.
func ModelRoutes(r *Report) []connection.Route {
	if r == nil {
		return nil
	}
	var routes []connection.Route
	for _, route := range r.Routes {
		if route.LLM != nil {
			routes = append(routes, route)
		}
	}
	return routes
}

// CheckBotRoutes refuses object, a Bot about to be written on place, an
// organization's instance whose latest report is r (nil for none), where it reaches its
// model by a key (`agent.auth: apiKey`) and names a route r does not
// carry as a model route, or whose first route, the one its engine is
// bound to, does not serve its harness or allow its model or worker
// model. A route allows named models alone, so such a Bot names its
// model. Where creating and it names no route, ACCT-1's every route of
// the place, it is refused ErrNoModelRoute unless r carries a model
// route its harness can use. A route of another organization's cluster
// is never in r, so a Bot cannot name one. Any other object is no
// concern of a route's, and so is a person's bot, which runs on its
// owner's PC (ADR-0323).
func CheckBotRoutes(place grn.GRN, r *Report, object json.RawMessage, creating bool) error {
	if strings.HasPrefix(place.Organization, personalOwnerPrefix) {
		return nil
	}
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
	if json.Unmarshal(object, &bot) != nil || bot.Kind != BotKind || bot.Spec.Agent.Auth != AgentAuthAPIKey {
		return nil
	}
	agent := bot.Spec.Agent
	routes := ModelRoutes(r)
	serves := func(route connection.Route) bool {
		provider, ok := harnessProviders[agent.Harness]
		return !ok || provider == route.LLM.Provider
	}
	if len(agent.Accounts) == 0 {
		if creating && !slices.ContainsFunc(routes, serves) {
			return ErrNoModelRoute
		}
		return nil
	}
	for i, account := range agent.Accounts {
		at := slices.IndexFunc(routes, func(route connection.Route) bool { return route.Name == account })
		if at < 0 {
			return errorx.Wrap(ErrBotRoute, "the cluster reported no model route "+account)
		}
		if i > 0 {
			continue
		}
		route := routes[at]
		if !serves(route) {
			return errorx.Wrap(ErrBotRoute, "the model route "+account+" is for "+route.LLM.Provider+
				", which the harness "+agent.Harness+" does not call")
		}
		if agent.Model == "" {
			return errorx.Wrap(ErrBotRoute, "the model route "+account+" allows named models only")
		}
		for _, model := range []string{agent.Model, agent.WorkerModel} {
			if model != "" && !slices.Contains(route.LLM.AllowedModels, model) {
				return errorx.Wrap(ErrBotRoute, "the model route "+account+" does not allow "+model)
			}
		}
	}
	return nil
}
