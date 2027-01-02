package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/operator"
	connection "github.com/garamsh/garam/bot/api/cluster-connection/v1alpha1"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ReportMaxBytes is REP-6's bound on a report's body: past it the
// connection answers 413 report_too_large.
const ReportMaxBytes = 4 << 20

// ReportsPerInstance bounds the reports one instance sends per
// operator.ExchangeWindow (ADR-0188 decision 5): two a second, far past
// REP-4's pace of one within 10 seconds of a change.
const ReportsPerInstance = 120

// Report is cluster-connection's Report as garam keeps it: the members
// the interface names and no others (T-4). Every spec, status and
// message is display data, kept as it came and never read (REP-9),
// but a Bot's condition Available and connector.contactInterval
// (ADR-0197). connector.trustPolicyAccess is read only to show whether
// the organization's trusted signers reach the cluster (REP-13), and
// connector.definitions.release only to decide which fields of
// interface 1 garam writes on the record (REP-12).
type Report struct {
	ObservedAt   time.Time            `json:"observedAt"`
	Connector    ReportConnector      `json:"connector"`
	Declarations []DeclarationOutcome `json:"declarations"`
	Objects      []ReportedObject     `json:"objects"`
	// ObjectsOmitted is how many objects a report that would be too large
	// left out, with Objects empty: they are unknown and not gone (REP-6).
	ObjectsOmitted int `json:"objectsOmitted,omitempty"`
	// Usage are the egress gateway's usage and limit events the
	// connector carried (REP-14), of the types garam knows; garam keeps
	// each once by source and id apart from the report, and never in it.
	Usage []connection.UsageEvent `json:"usage,omitempty"`
	// UsageDropped is how many events the connector dropped before this
	// report, display data.
	UsageDropped int `json:"usageDropped,omitempty"`
	// Routes are the cluster's routes by name, hosts, model API and
	// state, never their key (REP-15): nil where the connector may not
	// list them, empty where the cluster has none. A Bot names a model
	// route of them (garam ADR-0341).
	Routes []connection.Route `json:"routes,omitzero"`
	// Engines are the engines the connector's place runs (REP-18): nil
	// where it does not say, which says nothing of any engine.
	Engines []connection.Engine `json:"engines,omitzero"`
}

// ReportConnector is a report's connector member (REP-1).
type ReportConnector struct {
	Version          string   `json:"version"`
	Mode             string   `json:"mode"`
	Namespaces       []string `json:"namespaces"`
	ClaimedElsewhere []string `json:"claimedElsewhere,omitempty"`
	// ContactInterval is the one member of a report garam reads besides
	// the identifiers it filters on (REP-11).
	ContactInterval ContactInterval `json:"contactInterval,omitempty"`
	// Definitions is the release of interface 1 the cluster's
	// definitions carry, nil where the connector could not read it
	// (REP-12). garam reads it only to decide which fields of interface
	// 1 it writes on the record.
	Definitions *ReportDefinitions `json:"definitions,omitempty"`
	// Hub is true where the connector serves the garam tools to every
	// Bot, declared or not (REP-17). The web names `hub` in the
	// declarations of a cluster whose report does not say so.
	Hub bool `json:"hub,omitempty"`
	// TrustPolicyAccess is the connector's right on its cluster's
	// TrustPolicy, empty where the report names none (REP-13); Access
	// reads it.
	TrustPolicyAccess string `json:"trustPolicyAccess,omitempty"`
	// TrustPolicy is the cluster's policy as the connector read it,
	// display data kept as it came (REP-9).
	TrustPolicy json.RawMessage `json:"trustPolicy,omitempty"`
}

// ReportDefinitions is a report's connector.definitions (REP-12).
type ReportDefinitions struct {
	// Release is the lowest release of interface 1's v1alpha1 the
	// definitions of the declared kinds carry.
	Release string `json:"release"`
}

// DefinitionsRelease is the release of interface 1 c's cluster's
// definitions carry, known false where the report names none (REP-12).
func (c ReportConnector) DefinitionsRelease() (string, bool) {
	if c.Definitions == nil {
		return "", false
	}
	return c.Definitions.Release, true
}

// checkDefinitions refuses a definitions member that carries no release
// or one that is not a release <major>.<minor>.<patch> of whole
// numbers (REP-12).
func (c ReportConnector) checkDefinitions() error {
	if c.Definitions == nil {
		return nil
	}
	if _, ok := connection.DefinitionsRelease([]string{c.Definitions.Release}); !ok {
		return invalidReport("REP-12: connector.definitions.release is missing or not a release <major>.<minor>.<patch>")
	}
	return nil
}

// Access is c's access to its cluster's TrustPolicy, none where the
// report names none (REP-13).
func (c ReportConnector) Access() string {
	if c.TrustPolicyAccess == "" {
		return TrustPolicyAccessNone
	}
	return c.TrustPolicyAccess
}

// checkTrustPolicy refuses an access REP-13 does not name, and a
// policy that is not a TrustPolicy spec or that an access of none
// could not have read. A null policy is none.
func (c *ReportConnector) checkTrustPolicy() error {
	if c.TrustPolicyAccess != "" && !slices.Contains(trustPolicyAccesses, c.TrustPolicyAccess) {
		return invalidReport("REP-13: connector.trustPolicyAccess is unknown")
	}
	if bytes.Equal(bytes.TrimSpace(c.TrustPolicy), []byte("null")) {
		c.TrustPolicy = nil
	}
	if c.TrustPolicy == nil {
		return nil
	}
	if c.Access() == TrustPolicyAccessNone {
		return invalidReport("REP-13: connector.trustPolicy is sent with no access to read it")
	}
	var spec TrustPolicy
	if !bytes.HasPrefix(bytes.TrimSpace(c.TrustPolicy), []byte("{")) || json.Unmarshal(c.TrustPolicy, &spec) != nil {
		return invalidReport("REP-13: connector.trustPolicy is not a TrustPolicy spec")
	}
	return nil
}

// DeclarationOutcome is what the connector made of one declaration.
type DeclarationOutcome struct {
	ID         string `json:"id"`
	Generation int64  `json:"generation"`
	Outcome    string `json:"outcome"`
	Message    string `json:"message,omitempty"`
	// Reason is why a refused outcome was refused. DECL-12 names no
	// value since release 0.9.0, so garam acts on none (ADR-0326).
	Reason string `json:"reason,omitempty"`
}

// ReportedObject is one object the connector reports (REP-2).
type ReportedObject struct {
	APIVersion    string          `json:"apiVersion"`
	Kind          string          `json:"kind"`
	Namespace     string          `json:"namespace"`
	Name          string          `json:"name"`
	UID           string          `json:"uid"`
	Owner         string          `json:"owner"`
	Generation    int64           `json:"generation"`
	Cluster       string          `json:"cluster,omitempty"`
	DeclarationID string          `json:"declarationId,omitempty"`
	Orphaned      *bool           `json:"orphaned,omitempty"`
	Spec          json.RawMessage `json:"spec,omitempty"`
	Status        json.RawMessage `json:"status"`
}

// The owners an object is reported under.
const (
	OwnerGaram   = "garam"
	OwnerCluster = "cluster"
)

var (
	declaredKinds  = []string{"Bot", "Workspace"}
	connectorModes = []string{"apply", "reportOnly"}
	// removedKinds are declared no longer (release 0.18.0). A connector
	// of an earlier release still reports them, so they are left out
	// rather than refusing its whole report.
	removedKinds = []string{"WorkspaceClass", "BotPool"}
	outcomes     = []string{"applied", "conflict", "invalid", "namespaceNotWatched", "refused"}
	owners       = []string{OwnerGaram, OwnerCluster}
)

// ParseReport reads raw as a report, refusing one that misses a
// member the interface requires or carries an object of a kind that is
// not declared, a Secret and a ConfigMap among them (REP-7).
func ParseReport(raw []byte) (Report, error) {
	var r Report
	if err := json.NewDecoder(bytes.NewReader(raw)).Decode(&r); err != nil {
		return Report{}, invalidReport("the body is not a report")
	}
	switch {
	case r.ObservedAt.IsZero():
		return Report{}, invalidReport("observedAt is missing")
	case r.Connector.Version == "" || !slices.Contains(connectorModes, r.Connector.Mode):
		return Report{}, invalidReport("connector.version or connector.mode is missing or unknown")
	case r.Connector.Namespaces == nil || r.Declarations == nil || r.Objects == nil:
		return Report{}, invalidReport("connector.namespaces, declarations or objects is missing")
	}
	if r.ObjectsOmitted < 0 || (r.ObjectsOmitted > 0 && len(r.Objects) > 0) {
		return Report{}, invalidReport("REP-6: objectsOmitted is below 1, or sent with an object")
	}
	if err := r.Connector.checkDefinitions(); err != nil {
		return Report{}, err
	}
	if err := r.Connector.checkTrustPolicy(); err != nil {
		return Report{}, err
	}
	usage, err := connection.CheckUsage(r.Usage)
	if err != nil || r.UsageDropped < 0 {
		return Report{}, invalidReport("REP-14: an item of usage is malformed, or usage is too long")
	}
	r.Usage = usage
	if err := connection.CheckRoutes(r.Routes); err != nil {
		return Report{}, invalidReport("REP-15: a route is malformed, repeated, or routes is too long")
	}
	if err := connection.CheckEngines(r.Engines); err != nil {
		return Report{}, invalidReport("REP-18: an engine is malformed or repeated, or engines is too long")
	}
	for _, o := range r.Declarations {
		if o.ID == "" || o.Generation < 1 || !slices.Contains(outcomes, o.Outcome) {
			return Report{}, invalidReport("a declaration outcome is incomplete or unknown")
		}
	}
	r.Objects = slices.DeleteFunc(r.Objects, func(o ReportedObject) bool {
		return slices.Contains(removedKinds, o.Kind)
	})
	for _, o := range r.Objects {
		if !slices.Contains(declaredKinds, o.Kind) {
			return Report{}, invalidReport("REP-7: an object is not of a declared kind")
		}
		if !slices.Contains(owners, o.Owner) || o.Generation < 1 || o.Status == nil {
			return Report{}, invalidReport("an object lacks its owner, generation or status")
		}
	}
	return r, nil
}

func invalidReport(message string) error {
	return errorx.New(errorx.KindInvalidArgument, message)
}

// identifiers are the declaration identifiers r names.
func (r Report) identifiers() []string {
	ids := make([]string, 0, len(r.Declarations)+len(r.Objects))
	for _, o := range r.Declarations {
		ids = append(ids, o.ID)
	}
	for _, o := range r.Objects {
		if o.DeclarationID != "" {
			ids = append(ids, o.DeclarationID)
		}
	}
	for _, e := range r.Usage {
		ids = append(ids, e.Data.DeclarationID)
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// placedOn is r without the outcomes and objects naming a declaration
// not placed on g (REP-8), and without a garam-owned object whose
// marker names another record or no declaration.
func (r Report) placedOn(g grn.GRN, placed map[string]bool) Report {
	r.Declarations = slices.DeleteFunc(slices.Clone(r.Declarations), func(o DeclarationOutcome) bool {
		return !placed[o.ID]
	})
	r.Objects = slices.DeleteFunc(slices.Clone(r.Objects), func(o ReportedObject) bool {
		if o.Owner != OwnerGaram {
			return o.DeclarationID != "" && !placed[o.DeclarationID]
		}
		return !placed[o.DeclarationID] || (o.Cluster != "" && o.Cluster != g.String())
	})
	r.Usage = slices.DeleteFunc(slices.Clone(r.Usage), func(e connection.UsageEvent) bool {
		return !placed[e.Data.DeclarationID]
	})
	return r
}

// KeptReport is what garam holds of an instance's reports: its latest
// report, nil where there is none. Its last contact is the app
// system's, on app.Instance.
type KeptReport struct {
	Instance grn.GRN
	Report   *Report
}

// Report keeps r as caller's report in place of the one kept, with only
// what names a declaration placed on caller (REP-5, REP-8). A record
// deleted meanwhile is operator.ErrClientInvalid.
func (s *service) Report(ctx context.Context, caller grn.GRN, r Report) error {
	if !app.IsInstanceGRN(caller) {
		return operator.ErrClientInvalid
	}
	if err := s.reportsLimit.Check(caller.String()); err != nil {
		return err
	}
	placed, err := s.reports.PlacedDeclarationIDs(ctx, caller, r.identifiers())
	if err != nil {
		return err
	}
	kept := r.placedOn(caller, placed)
	usage := kept.Usage
	kept.Usage, kept.UsageDropped = nil, 0
	// The usage is kept apart from the report, each event once, so a
	// report sent again adds none (REP-14).
	err = s.reports.KeepUsage(ctx, caller, usage)
	if err == nil {
		err = s.reports.KeepReport(ctx, caller, kept)
	}
	if err == nil && s.cfg.Availability != nil {
		err = s.cfg.Availability.Evaluate(ctx, caller)
	}
	if errors.Is(err, app.ErrInstanceNotFound) {
		return operator.ErrClientInvalid
	}
	return err
}
