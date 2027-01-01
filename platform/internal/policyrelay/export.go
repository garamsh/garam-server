package policyrelay

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/garamsh/garam-server/platform/internal/accesslog"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Exporter reads all that the policy service has of an organization, as
// the platform itself. It names no reader, as the service leaves out
// nothing of what it answers and says of nothing that it did
// (ADR-0479 decision 4).
type Exporter interface {
	// ExportPolicies answers at most limit versions after the one that
	// after names, by their policy's GRN and their number.
	ExportPolicies(ctx context.Context, org grn.GRN, after VersionPlace, limit int) ([]ExportedVersion, error)
	// ExportRecords answers at most limit writes and denials whose IDs
	// are past after, lowest first.
	ExportRecords(ctx context.Context, org grn.GRN, after int64, limit int) ([]AuditRecord, error)
}

// VersionPlace is a version's place in the order of an export. Before
// the first is the zero one.
type VersionPlace struct {
	Policy  string
	Version int32
}

// ExportedVersion is a version and the policy it is of.
type ExportedVersion struct {
	// PolicyGRN is the policy's GRN, and CreatedAt when it was created.
	PolicyGRN string
	CreatedAt time.Time
	// Policy has its UpdatedAt, and no Body.
	Policy  Policy
	Version Version
	// DividedActions says the version was stored since the actions were
	// divided (ADR-0473 decision 18).
	DividedActions bool
}

func (v ExportedVersion) key() string {
	return v.PolicyGRN + " " + strconv.FormatInt(int64(v.Version.Number), 10)
}

// placeOf is the place the key after names.
func placeOf(after string) (VersionPlace, error) {
	if after == "" {
		return VersionPlace{}, nil
	}
	policy, number, _ := strings.Cut(after, " ")
	version, err := strconv.ParseInt(number, 10, 32)
	return VersionPlace{Policy: policy, Version: int32(version)}, err
}

// People answers the names of people.
type People interface {
	ListByGRNs(ctx context.Context, grns []grn.GRN) ([]*user.User, error)
}

// Export is what the file of a company's data has of the policy service:
// the organization's rules, and the record of their writes and of what
// was refused.
type Export struct {
	from   Exporter
	people People
}

var _ orgexport.Part = (*Export)(nil)

// NewExport constructs the part over the policy service and the names.
func NewExport(from Exporter, people People) *Export {
	return &Export{from: from, people: people}
}

// WriteExport implements orgexport.Part.
func (e *Export) WriteExport(ctx context.Context, org grn.GRN, w orgexport.Writer) error {
	if err := e.writeRules(ctx, org, w); err != nil {
		return err
	}
	return orgexport.LineRows(ctx, w, orgexport.FolderRecords+"/rules-and-refusals.jsonl", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		return e.lines(ctx, org, after)
	})
}

// rule is one of the organization's rules in the file, whoever wrote it.
type rule struct {
	GRN            string        `json:"grn"`
	Name           string        `json:"name"`
	Kind           Kind          `json:"kind"`
	Status         Status        `json:"status"`
	ManagedBy      ManagedBy     `json:"managedBy,omitempty"`
	DefaultVersion int32         `json:"defaultVersion"`
	CreatedAt      time.Time     `json:"createdAt"`
	UpdatedAt      time.Time     `json:"updatedAt"`
	Versions       []ruleVersion `json:"versions"`
}

type ruleVersion struct {
	Version   int32     `json:"version"`
	CreatedAt time.Time `json:"createdAt"`
	// CreatedBy is a GRN, or the service that wrote it for itself.
	CreatedBy string    `json:"createdBy"`
	Text      string    `json:"text,omitempty"`
	RoleLink  *ruleLink `json:"roleLink,omitempty"`
	// DividedActions says how the text is read: true, an action it names
	// that was divided covers its parts; false, it is asked by the action
	// its operation asked before the division.
	DividedActions bool `json:"dividedActions"`
}

type ruleLink struct {
	Role      Role   `json:"role"`
	Scope     Scope  `json:"scope"`
	Principal string `json:"principal"`
	Resource  string `json:"resource"`
}

// writeRules writes each rule with its versions. Those of one rule stand
// together in the order they are read in, over as many pages as it takes.
func (e *Export) writeRules(ctx context.Context, org grn.GRN, w orgexport.Writer) error {
	list, err := orgexport.NewList(w, orgexport.FolderOrganization+"/rules.json")
	if err != nil {
		return err
	}
	var held rule
	read := func(ctx context.Context, after string) ([]ExportedVersion, error) {
		place, err := placeOf(after)
		if err != nil {
			return nil, errorx.Wrap(err, "the policy service answered a version of no place", errorx.KindInternal)
		}
		versions, err := e.from.ExportPolicies(ctx, org, place, orgexport.PageSize)
		return versions, answered(ctx, err)
	}
	if err := orgexport.EachRow(ctx, w, read, ExportedVersion.key, func(v ExportedVersion) error {
		if v.PolicyGRN != held.GRN {
			if held.GRN != "" {
				if err := list.Add(held); err != nil {
					return err
				}
			}
			held = rule{
				GRN: v.PolicyGRN, Name: v.Policy.Name, Kind: v.Policy.Kind, Status: v.Policy.Status, ManagedBy: v.Policy.ManagedBy,
				DefaultVersion: v.Policy.DefaultVersion, CreatedAt: v.CreatedAt, UpdatedAt: v.Policy.UpdatedAt,
			}
		}
		version := ruleVersion{Version: v.Version.Number, CreatedAt: v.Version.CreatedAt, CreatedBy: v.Version.CreatedBy, Text: v.Version.Body.Text,
			DividedActions: v.DividedActions}
		if link := v.Version.Body.Link; link != nil {
			version.RoleLink = &ruleLink{Role: link.Role, Scope: link.Scope, Principal: link.Principal.String(), Resource: link.Resource.String()}
		}
		held.Versions = append(held.Versions, version)
		return nil
	}); err != nil {
		return err
	}
	if held.GRN != "" {
		if err := list.Add(held); err != nil {
			return err
		}
	}
	return list.Close()
}

// answered is err, where the policy service gave no answer in time, or
// is one that does not know the operation yet, as one that is out of
// reach, which the making of a file waits for.
func answered(ctx context.Context, err error) error {
	switch {
	case ctx.Err() != nil:
		return err
	case errorx.IsKind(err, errorx.KindDeadlineExceeded):
		return errorx.Wrap(err, "the policy service did not answer in time", errorx.KindUnavailable)
	case errorx.IsKind(err, errorx.KindUnimplemented):
		return errorx.Wrap(err, "the policy service is not new enough to answer", errorx.KindUnavailable)
	default:
		return err
	}
}

// line is a record in the shape of a line of listAccessLog (ADR-0479
// decision 5), as records/changes.jsonl has it. Service, Rules and
// PartOfChange are beside that shape, as the file has all that is
// recorded: the log shows a write that is part of a change as the change
// alone. People have their names here and bots do not. A message that
// was refused has no Item, which would say whom somebody wrote to.
type line struct {
	ID  string     `json:"id"`
	At  time.Time  `json:"at"`
	Who actorNamed `json:"who"`
	// Owner is who a bot asked for. A registered bot that was refused on
	// its own has none here: organization/registered-bots.json says whose
	// it is.
	Owner    *named      `json:"owner,omitempty"`
	AskedBy  []named     `json:"askedBy,omitempty"`
	Kind     string      `json:"kind"`
	Event    string      `json:"event"`
	Item     *named      `json:"item,omitempty"`
	Result   string      `json:"result"`
	Before   *ruleValues `json:"before,omitempty"`
	After    *ruleValues `json:"after,omitempty"`
	Count    int64       `json:"count,omitempty"`
	LastAt   *time.Time  `json:"lastAt,omitempty"`
	Undoable bool        `json:"undoable"`
	// Service asked or wrote.
	Service string `json:"service,omitempty"`
	// Rules decided a refusal. One of another organization is
	// anotherOrganization alone.
	Rules []string `json:"rules,omitempty"`
	// PartOfChange is the ID of a line of records/changes.jsonl, which
	// may still be missing there.
	PartOfChange string `json:"partOfChange,omitempty"`
}

type named struct {
	GRN  string `json:"grn"`
	Name string `json:"name,omitempty"`
}

type actorNamed struct {
	Kind string `json:"kind"`
	GRN  string `json:"grn,omitempty"`
	Name string `json:"name,omitempty"`
}

type ruleValues struct {
	Version int32  `json:"version,omitempty"`
	Name    string `json:"name,omitempty"`
}

// eventRefusalsNotKept is a UTC day's refusals that were counted and not
// kept one by one, which the access log says are missing.
const eventRefusalsNotKept = "refusals-not-kept"

// anotherOrganization stands for a guardrail of an organization that the
// file is not of, which decided on what its member asked here.
const anotherOrganization = "another-organization"

// lines reads a page of records and names who is in them.
func (e *Export) lines(ctx context.Context, org grn.GRN, after string) ([]orgexport.Row, error) {
	var from int64
	if after != "" {
		var err error
		if from, err = strconv.ParseInt(after, 10, 64); err != nil {
			return nil, errorx.Wrap(err, "the policy service answered a record of no number", errorx.KindInternal)
		}
	}
	records, err := e.from.ExportRecords(ctx, org, from, orgexport.PageSize)
	if err != nil {
		return nil, answered(ctx, err)
	}
	names, err := e.names(ctx, records)
	if err != nil {
		return nil, err
	}
	rows := make([]orgexport.Row, len(records))
	for i, r := range records {
		l := lineOf(org, r)
		l.name(names)
		value, err := json.Marshal(l)
		if err != nil {
			return nil, errorx.Wrap(err, "a record is no JSON", errorx.KindInternal)
		}
		rows[i] = orgexport.Row{Key: strconv.FormatInt(r.ID, 10), Value: value}
	}
	return rows, nil
}

// names are the names of the people that the records name.
func (e *Export) names(ctx context.Context, records []AuditRecord) (map[string]string, error) {
	asked := map[grn.GRN]bool{}
	var all []grn.GRN
	for _, r := range records {
		for _, s := range append([]string{r.Subject, r.Actor, r.Resource}, r.Askers...) {
			g, err := grn.Parse(s)
			if err == nil && !asked[g] && g.ServiceType == typePerson {
				asked[g] = true
				all = append(all, g)
			}
		}
	}
	if len(all) == 0 {
		return nil, nil
	}
	found, err := e.people.ListByGRNs(ctx, all)
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(found))
	for _, u := range found {
		names[u.GRN.String()] = u.Nickname
	}
	return names, nil
}

// The GRN types of who a record may be by.
const (
	typePerson = "user"
	typeBot    = "bot"
)

// lineOf is r with no name but those r holds.
func lineOf(org grn.GRN, r AuditRecord) line {
	l := line{ID: "rule-record-" + strconv.FormatInt(r.ID, 10), At: r.FirstAt.UTC(), Who: whoOf(r), Service: r.Service}
	if r.Actor != "" && r.Subject != "" {
		l.Owner = &named{GRN: r.Subject}
	}
	for _, asker := range r.Askers {
		l.AskedBy = append(l.AskedBy, named{GRN: asker})
	}
	if r.Change != "" {
		l.PartOfChange = "change-" + r.Change
	}
	switch r.Kind {
	case AuditWrite:
		l.Kind, l.Event, l.Result = accesslog.KindRules, "rule."+r.Outcome, "allowed"
		l.Item = &named{GRN: r.Resource, Name: r.NameTo}
		l.Before, l.After = valuesOf(r.VersionFrom, r.NameFrom), valuesOf(r.VersionTo, r.NameTo)
		return l
	case AuditDenialOverflow:
		l.At = r.Day.UTC()
		l.Kind, l.Event = accesslog.KindOrganization, eventRefusalsNotKept
		l.Item = &named{GRN: org.String()}
	default:
		l.Kind, l.Event, l.Rules = accesslog.KindOfAction(r.Action), r.Action, rulesOf(org, r)
		if r.Action != message.ActionSend {
			l.Item = &named{GRN: r.Resource}
		}
	}
	last := r.LastAt.UTC()
	l.Result, l.Count, l.LastAt = "denied", r.Count, &last
	return l
}

// rulesOf are the rules that decided r, where the policy service names
// one of another organization by that organization and its GRN.
func rulesOf(org grn.GRN, r AuditRecord) []string {
	rules := slices.Clone(r.PolicyIDs)
	for i, rule := range rules {
		if from, _, ok := strings.Cut(rule, "/grn:"); ok && from != org.String() {
			rules[i] = anotherOrganization
		}
	}
	return rules
}

// whoOf is who r is by: the bot, where one asked for its owner or for
// the organization, and garam for a write the platform made itself. Who
// is of a kind that garam does not know, as another service's caller is,
// has the GRN alone.
func whoOf(r AuditRecord) actorNamed {
	who := r.Actor
	if who == "" {
		who = r.Subject
	}
	switch g, err := grn.Parse(who); {
	case who == "" && r.Kind == AuditWrite:
		return actorNamed{Kind: "garam"}
	case err != nil:
		return actorNamed{Kind: "unknown", GRN: who}
	case g.ServiceType == typePerson:
		return actorNamed{Kind: "person", GRN: who}
	case g.ServiceType == typeBot:
		return actorNamed{Kind: "bot", GRN: who}
	default:
		return actorNamed{Kind: "machine", GRN: who}
	}
}

func valuesOf(version int32, name string) *ruleValues {
	if version == 0 && name == "" {
		return nil
	}
	return &ruleValues{Version: version, Name: name}
}

// name gives the people l names their names.
func (l *line) name(names map[string]string) {
	l.Who.Name = names[l.Who.GRN]
	if l.Owner != nil {
		l.Owner.Name = names[l.Owner.GRN]
	}
	for i := range l.AskedBy {
		l.AskedBy[i].Name = names[l.AskedBy[i].GRN]
	}
	if l.Item != nil && l.Item.Name == "" {
		l.Item.Name = names[l.Item.GRN]
	}
}
