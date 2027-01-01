package api

import (
	"net/http"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/errorx"
)

// GetInstanceReport answers the instance's latest report and its latest
// contact (ADR-0188). What the instance said is answered as data and
// never read here (REP-9).
func (s *Server) GetInstanceReport(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, installationSlug apigen.InstallationSlug, instanceSlug apigen.InstanceSlug) {
	stores, i, err := s.instanceCall(r, s.reader, orgSlug, installationSlug, instanceSlug, org.ActionInstanceRead)
	if err != nil {
		writeError(w, err)
		return
	}
	if stores.reports == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "reports are not configured"))
		return
	}
	kept, err := stores.reports.LatestReport(r.Context(), i.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	contact, err := stores.records.LastContact(r.Context(), i.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, withHub(reportToAPI(kept, contact), kept))
}

// reportToAPI is kept with the instance's last contact, which the app
// system records.
func reportToAPI(kept bot.KeptReport, contact *time.Time) apigen.InstanceReportView {
	view := apigen.InstanceReportView{Instance: kept.Instance.String(), LastContactAt: contact}
	if kept.Report == nil {
		return view
	}
	r := kept.Report
	out := &apigen.InstanceReport{
		ObservedAt: r.ObservedAt,
		Connector: apigen.ReportConnector{
			Version: r.Connector.Version, Mode: apigen.ReportConnectorMode(r.Connector.Mode),
			Namespaces: r.Connector.Namespaces,
		},
		Declarations: make([]apigen.DeclarationOutcome, 0, len(r.Declarations)),
		Objects:      make([]apigen.ReportedObject, 0, len(r.Objects)),
	}
	if r.Connector.Definitions != nil {
		out.Connector.Definitions = &struct {
			Release string `json:"release"`
		}{Release: r.Connector.Definitions.Release}
	}
	if r.Connector.ClaimedElsewhere != nil {
		out.Connector.ClaimedElsewhere = &r.Connector.ClaimedElsewhere
	}
	access := apigen.ReportConnectorTrustPolicyAccess(r.Connector.Access())
	out.Connector.TrustPolicyAccess = &access
	if r.Connector.TrustPolicy != nil {
		// Display data (REP-9): a policy that does not read as a spec
		// is left out rather than refused.
		out.Connector.TrustPolicy, _ = trustPolicySpecToAPI(r.Connector.TrustPolicy)
	}
	for _, o := range r.Declarations {
		out.Declarations = append(out.Declarations, apigen.DeclarationOutcome{
			Id: o.ID, Generation: o.Generation, Outcome: apigen.DeclarationOutcomeOutcome(o.Outcome),
			Message: optional(o.Message),
		})
	}
	for _, o := range r.Objects {
		object := apigen.ReportedObject{
			ApiVersion: o.APIVersion, Kind: apigen.ReportedObjectKind(o.Kind), Namespace: o.Namespace,
			Name: o.Name, Uid: o.UID, Owner: apigen.ReportedObjectOwner(o.Owner), Generation: o.Generation,
			Cluster: optional(o.Cluster), DeclarationId: optional(o.DeclarationID), Orphaned: o.Orphaned,
			Status: o.Status,
		}
		if o.Spec != nil {
			spec := o.Spec
			object.Spec = &spec
		}
		out.Objects = append(out.Objects, object)
	}
	out.Routes = routesToAPI(r.Routes)
	view.Report = out
	return view
}

// hubReportView is an InstanceReportView whose connector also says
// whether it serves the garam tools to every bot (REP-17). The pinned
// api module's ReportConnector has no such member yet.
type hubReportView struct {
	apigen.InstanceReportView
	Report *hubReport `json:"report"`
}

type hubReport struct {
	*apigen.InstanceReport
	Connector hubConnector `json:"connector"`
}

type hubConnector struct {
	apigen.ReportConnector
	Hub bool `json:"hub,omitempty"`
}

// withHub is view, saying so where kept's connector serves every bot.
func withHub(view apigen.InstanceReportView, kept bot.KeptReport) any {
	if kept.Report == nil || !kept.Report.Connector.Hub {
		return view
	}
	return hubReportView{InstanceReportView: view, Report: &hubReport{
		InstanceReport: view.Report,
		Connector:      hubConnector{ReportConnector: view.Report.Connector, Hub: true},
	}}
}

// optional is v as an optional member: absent where it is zero.
func optional[T comparable](v T) *T {
	var zero T
	if v == zero {
		return nil
	}
	return &v
}
