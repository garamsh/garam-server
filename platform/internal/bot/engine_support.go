package bot

import (
	"encoding/json"
	"slices"

	connection "github.com/garamsh/garam/bot/api/cluster-connection/v1alpha1"
)

// Why an engine runs none of a model route, or a bot's engine takes no
// skill (garam ADR-0526).
const (
	ReasonEngineNotOnCluster = "engineNotOnCluster"
	ReasonRouteNotServed     = "routeNotServed"
	ReasonEngineNotKnown     = "notKnown"
	ReasonEngineTakesNone    = "engineTakesNone"
)

// RouteEngine is what of one model route an engine runs. Reason says
// why it runs none, and is empty where Models is not.
type RouteEngine struct {
	Name   string
	Models []string
	Reason string
}

// RouteEngines answers what of route, a model route of r, each engine r
// lists runs, and then defaultEngine where r does not list it. A report
// that says nothing of engines says only that it does not (REP-18).
func RouteEngines(r *Report, defaultEngine string, route connection.Route) []RouteEngine {
	if r == nil || r.Engines == nil {
		return []RouteEngine{{Name: defaultEngine, Models: []string{}, Reason: ReasonEngineNotKnown}}
	}
	out := make([]RouteEngine, 0, len(r.Engines)+1)
	for _, engine := range r.Engines {
		models := []string{}
		for _, model := range route.LLM.AllowedModels {
			if runsModel(engine, route.Name, model) {
				models = append(models, model)
			}
		}
		reason := ""
		if len(models) == 0 {
			reason = ReasonRouteNotServed
		}
		out = append(out, RouteEngine{Name: engine.Name, Models: models, Reason: reason})
	}
	if _, listed := engineOf(r, defaultEngine); !listed {
		out = append(out, RouteEngine{Name: defaultEngine, Models: []string{}, Reason: ReasonEngineNotOnCluster})
	}
	return out
}

// runsModel reports whether engine runs model of the route named route:
// one that names no routes runs on every one (REP-18).
func runsModel(engine connection.Engine, route, model string) bool {
	if engine.Routes == nil {
		return true
	}
	return slices.ContainsFunc(engine.Routes, func(r connection.EngineRoute) bool {
		return r.Name == route && slices.Contains(r.Models, model)
	})
}

// engineOf is r's entry of the engine named name.
func engineOf(r *Report, name string) (connection.Engine, bool) {
	at := slices.IndexFunc(r.Engines, func(e connection.Engine) bool { return e.Name == name })
	if at < 0 {
		return connection.Engine{}, false
	}
	return r.Engines[at], true
}

// SkillState is whether a declared bot takes applied skills.
type SkillState string

// The states of a declared bot's skills.
const (
	SkillsAvailable   SkillState = "available"
	SkillsUnavailable SkillState = "unavailable"
	SkillsUnknown     SkillState = "unknown"
)

// SkillSupport is a declared bot's answer about skills. Reason is said
// where State is SkillsUnavailable alone.
type SkillSupport struct {
	State  SkillState
	Reason string
}

// SkillSupportOf answers whether the Bot that object declares, on a
// cluster whose latest report is r (nil for none), takes skills. A Bot
// that names no engine runs DefaultEngine, whatever the server's setting
// says. False where object is no Bot.
func SkillSupportOf(object json.RawMessage, r *Report) (SkillSupport, bool) {
	var declared struct {
		Kind string `json:"kind"`
		Spec struct {
			Agent struct {
				Harness string `json:"harness"`
			} `json:"agent"`
		} `json:"spec"`
	}
	if json.Unmarshal(object, &declared) != nil || declared.Kind != BotKind {
		return SkillSupport{}, false
	}
	if r == nil || r.Engines == nil {
		return SkillSupport{State: SkillsUnknown}, true
	}
	harness := declared.Spec.Agent.Harness
	if harness == "" {
		harness = DefaultEngine
	}
	engine, listed := engineOf(r, harness)
	switch {
	case !listed:
		return SkillSupport{State: SkillsUnavailable, Reason: ReasonEngineNotOnCluster}, true
	case !engine.Skills:
		return SkillSupport{State: SkillsUnavailable, Reason: ReasonEngineTakesNone}, true
	}
	return SkillSupport{State: SkillsAvailable}, true
}
