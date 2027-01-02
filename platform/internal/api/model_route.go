package api

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"slices"

	connection "github.com/garamsh/garam/bot/api/cluster-connection/v1alpha1"
	"github.com/garamsh/garam/lib/grn"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/org"
)

// checkBotRoutes refuses object, about to be written on place, where it
// is a Bot that names a model route the place's latest report does not
// carry, or none where the report carries none its harness can use
// (garam ADR-0341). Without the app system's stores there is no report
// to check against, and nothing is refused.
func (s *Server) checkBotRoutes(ctx context.Context, place grn.GRN, object json.RawMessage, creating bool) error {
	if s.apps == nil || s.apps.reports == nil {
		return nil
	}
	kept, err := s.apps.reports.LatestReport(ctx, place)
	if err != nil {
		return err
	}
	return bot.CheckBotRoutes(place, kept.Report, object, creating)
}

// ListModelRoutes answers the model routes each of the organization's
// instances carries in its latest report, by instance and name (garam
// ADR-0341). An instance whose registration was deleted is no longer
// listed, so neither are its routes.
func (s *Server) ListModelRoutes(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	_, stores, err := s.appCall(r, orgSlug, org.ActionOrgRead)
	if err != nil {
		writeError(w, err)
		return
	}
	installations, err := stores.records.ListInstallations(r.Context(), orgGRN(orgSlug))
	if err != nil {
		writeError(w, err)
		return
	}
	engine := s.defaultEngine()
	out := apigen.ModelRouteList{Routes: []apigen.ModelRoute{}, DefaultEngine: &engine}
	for _, installation := range installations {
		instances, err := stores.records.ListInstances(r.Context(), installation.GRN)
		if err != nil {
			writeError(w, err)
			return
		}
		for _, i := range instances {
			kept, err := stores.reports.LatestReport(r.Context(), i.GRN)
			if err != nil {
				writeError(w, err)
				return
			}
			for _, route := range bot.ModelRoutes(kept.Report) {
				out.Routes = append(out.Routes, apigen.ModelRoute{
					Name: route.Name, InstanceGrn: i.GRN.String(), InstanceName: i.Name,
					Hosts: nonNil(route.Hosts), Provider: apigen.ModelRouteProvider(route.LLM.Provider),
					AllowedModels: nonNil(route.LLM.AllowedModels), Ready: routeReadyToAPI(route.Ready),
					Engines: routeEnginesToAPI(bot.RouteEngines(kept.Report, engine, route)),
				})
			}
		}
	}
	slices.SortStableFunc(out.Routes, func(a, b apigen.ModelRoute) int {
		return cmp.Or(cmp.Compare(a.InstanceGrn, b.InstanceGrn), cmp.Compare(a.Name, b.Name))
	})
	writeJSON(w, http.StatusOK, out)
}

// routesToAPI is a report's routes as the instance report answers them,
// display data (REP-15); nil where the report carries none.
func routesToAPI(routes []connection.Route) *[]apigen.ClusterRoute {
	if routes == nil {
		return nil
	}
	out := make([]apigen.ClusterRoute, 0, len(routes))
	for _, route := range routes {
		r := apigen.ClusterRoute{Name: route.Name, Hosts: nonNil(route.Hosts), Ready: routeReadyToAPI(route.Ready)}
		if route.LLM != nil {
			r.Llm = &struct {
				AllowedModels []string                       `json:"allowedModels"`
				Provider      apigen.ClusterRouteLlmProvider `json:"provider"`
			}{AllowedModels: nonNil(route.LLM.AllowedModels), Provider: apigen.ClusterRouteLlmProvider(route.LLM.Provider)}
		}
		out = append(out, r)
	}
	return &out
}

func routeEnginesToAPI(engines []bot.RouteEngine) *[]apigen.ModelRouteEngine {
	out := make([]apigen.ModelRouteEngine, 0, len(engines))
	for _, e := range engines {
		out = append(out, apigen.ModelRouteEngine{Name: e.Name, Models: e.Models, Reason: optional(e.Reason)})
	}
	return &out
}

func routeReadyToAPI(ready connection.RouteReady) apigen.RouteReady {
	return apigen.RouteReady{
		Status: apigen.RouteReadyStatus(ready.Status), Reason: optional(ready.Reason), Message: optional(ready.Message),
	}
}
