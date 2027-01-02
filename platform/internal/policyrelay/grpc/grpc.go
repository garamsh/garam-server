// Package grpc relays policy writes and reads to the policy service
// over its gRPC API, as the caller the connection's token names
// (ADR-0169).
package grpc

import (
	"context"
	"slices"
	"strings"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	policyv1 "github.com/garamsh/garam-server/lib/policy-sdk-go/gen/garam/policy/v1"
	"github.com/garamsh/garam-server/platform/internal/app"
	feedgrpc "github.com/garamsh/garam-server/platform/internal/policyfeed/grpc"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam-server/platform/internal/wire"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Client implements policyrelay.Service over a policy service client.
type Client struct {
	client policyv1.PolicyServiceClient
}

// Compile-time check that Client satisfies policyrelay.Service.
var _ policyrelay.Service = (*Client)(nil)

// New constructs a client over client.
func New(client policyv1.PolicyServiceClient) *Client {
	return &Client{client: client}
}

// Create stores a policy's first version.
func (c *Client) Create(ctx context.Context, w policyrelay.Write, name string, body policyrelay.Body) error {
	writer, pb, err := parties(w, body)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, feedgrpc.CallTimeout)
	defer cancel()
	_, err = c.client.CreatePolicy(ctx, &policyv1.CreatePolicyRequest{
		Writer: writer, Org: w.Org.String(), Policy: policyGRN(w), Name: name, Body: pb, NeedsCarried: w.NeedsCarried,
		PartOfChange: w.Change,
	})
	return relayed(err)
}

// AppendVersion stores a further version.
func (c *Client) AppendVersion(ctx context.Context, w policyrelay.Write, body policyrelay.Body) (int32, error) {
	writer, pb, err := parties(w, body)
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, feedgrpc.CallTimeout)
	defer cancel()
	resp, err := c.client.AppendPolicyVersion(ctx, &policyv1.AppendPolicyVersionRequest{
		Writer: writer, Org: w.Org.String(), Policy: policyGRN(w), Body: pb, NeedsCarried: w.NeedsCarried,
	})
	if err != nil {
		return 0, relayed(err)
	}
	return resp.GetVersion(), nil
}

// Activate makes the default version the policy's decision.
func (c *Client) Activate(ctx context.Context, w policyrelay.Write) error {
	writer, err := subject(w.Writer)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, feedgrpc.CallTimeout)
	defer cancel()
	_, err = c.client.ActivatePolicy(ctx, &policyv1.ActivatePolicyRequest{
		Writer: writer, Org: w.Org.String(), Policy: policyGRN(w), PartOfChange: w.Change, NeedsCarried: w.NeedsCarried,
	})
	return relayed(err)
}

// RollBack makes an earlier version the default.
func (c *Client) RollBack(ctx context.Context, w policyrelay.Write, version int32) error {
	writer, err := subject(w.Writer)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, feedgrpc.CallTimeout)
	defer cancel()
	_, err = c.client.RollBackPolicy(ctx, &policyv1.RollBackPolicyRequest{
		Writer: writer, Org: w.Org.String(), Policy: policyGRN(w), Version: version, NeedsCarried: w.NeedsCarried,
	})
	return relayed(err)
}

// Delete removes the policy.
func (c *Client) Delete(ctx context.Context, w policyrelay.Write) error {
	writer, err := subject(w.Writer)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, feedgrpc.CallTimeout)
	defer cancel()
	_, err = c.client.DeletePolicy(ctx, &policyv1.DeletePolicyRequest{
		Writer: writer, Org: w.Org.String(), Policy: policyGRN(w), PartOfChange: w.Change, NeedsCarried: w.NeedsCarried,
	})
	return relayed(err)
}

// Purge removes, for its actor, every policy of its organization
// naming one of its entities, and returns the identifiers the service
// removed.
func (c *Client) Purge(ctx context.Context, p policyrelay.Purge) ([]string, error) {
	who, err := subject(p.Actor)
	if err != nil {
		return nil, err
	}
	refs := make([]*policyv1.EntityRef, 0, len(p.Entities))
	for _, g := range p.Entities {
		ref, err := entityRef(g)
		if err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}
	ctx, cancel := context.WithTimeout(ctx, feedgrpc.CallTimeout)
	defer cancel()
	resp, err := c.client.PurgePolicies(ctx, &policyv1.PurgePoliciesRequest{
		Actor: who, Org: p.Org.String(), Entities: refs, IdPrefix: p.Within,
		PartOfChange: p.Change, KeepsNaming: p.KeepsNaming, NeedsCarried: p.NeedsCarried,
	})
	if err != nil {
		return nil, relayed(err)
	}
	ids := make([]string, 0, len(resp.GetPolicies()))
	for _, p := range resp.GetPolicies() {
		g, err := grn.Parse(p)
		if err != nil {
			return nil, errorx.Wrap(err, "policy service purged no GRN", errorx.KindInternal)
		}
		ids = append(ids, g.Identifier)
	}
	return ids, nil
}

// Get reads a policy and its versions.
func (c *Client) Get(ctx context.Context, w policyrelay.Write) (policyrelay.Detail, error) {
	writer, err := subject(w.Writer)
	if err != nil {
		return policyrelay.Detail{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, feedgrpc.CallTimeout)
	defer cancel()
	resp, err := c.client.GetPolicy(ctx, &policyv1.GetPolicyRequest{
		Writer: writer, Org: w.Org.String(), Policy: policyGRN(w),
	})
	if err != nil {
		return policyrelay.Detail{}, relayed(err)
	}
	summary, err := policyOf(resp.GetPolicy())
	if err != nil {
		return policyrelay.Detail{}, err
	}
	detail := policyrelay.Detail{Policy: summary}
	for _, v := range resp.GetVersions() {
		body, err := bodyOf(v.GetBody())
		if err != nil {
			return policyrelay.Detail{}, err
		}
		version := policyrelay.Version{Number: v.GetVersion(), Body: body, CreatedBy: v.GetCreatedBy()}
		// A policy service older than this process says no time.
		if v.GetCreatedAt() != nil {
			version.CreatedAt = v.GetCreatedAt().AsTime()
		}
		detail.Versions = append(detail.Versions, version)
		if version.Number == detail.Policy.DefaultVersion {
			readDocumentRule(&detail.Policy, body)
		}
	}
	return detail, nil
}

// List reads the organization's policies.
func (c *Client) List(ctx context.Context, reader, orgGRN grn.GRN) ([]policyrelay.Policy, error) {
	return c.list(ctx, reader, orgGRN, false)
}

// ListWithBodies reads them with what each says.
func (c *Client) ListWithBodies(ctx context.Context, reader, orgGRN grn.GRN) ([]policyrelay.Policy, error) {
	return c.list(ctx, reader, orgGRN, true)
}

func (c *Client) list(ctx context.Context, reader, orgGRN grn.GRN, bodies bool) ([]policyrelay.Policy, error) {
	who, err := subject(reader)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, feedgrpc.CallTimeout)
	defer cancel()
	resp, err := c.client.ListPolicies(ctx, &policyv1.ListPoliciesRequest{
		Writer: who, Org: orgGRN.String(), Bodies: bodies,
	})
	if err != nil {
		return nil, relayed(err)
	}
	out := make([]policyrelay.Policy, len(resp.GetPolicies()))
	for i, p := range resp.GetPolicies() {
		if out[i], err = policyOf(p); err != nil {
			return nil, err
		}
		if err := describe(&out[i], p); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// WroteAny implements policyrelay.Service.
func (c *Client) WroteAny(ctx context.Context, orgGRN grn.GRN) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, feedgrpc.CallTimeout)
	defer cancel()
	resp, err := c.client.AnyPolicyDecides(ctx, &policyv1.AnyPolicyDecidesRequest{
		Org: orgGRN.String(), ExceptIdPrefix: feedgrpc.SharePrefix,
	})
	if err != nil {
		return false, relayed(err)
	}
	return resp.GetDecides(), nil
}

// Naming implements policyrelay.Service.
func (c *Client) Naming(
	ctx context.Context, orgGRN, entity grn.GRN, parties ...grn.GRN,
) ([]policyrelay.Named, bool, error) {
	ref, err := entityRef(entity)
	if err != nil {
		return nil, false, err
	}
	request := &policyv1.PoliciesNamingRequest{Org: orgGRN.String(), Entity: ref}
	for _, party := range parties {
		s, err := subject(party)
		if err != nil {
			return nil, false, err
		}
		request.Parties = append(request.Parties, s)
	}
	ctx, cancel := context.WithTimeout(ctx, feedgrpc.CallTimeout)
	defer cancel()
	resp, err := c.client.PoliciesNaming(ctx, request)
	if err != nil {
		return nil, false, relayed(err)
	}
	out := make([]policyrelay.Named, len(resp.GetPolicies()))
	for i, p := range resp.GetPolicies() {
		if out[i].Policy, err = policyOf(p.GetPolicy()); err != nil {
			return nil, false, err
		}
		if out[i].Body, err = bodyOf(p.GetBody()); err != nil {
			return nil, false, err
		}
		out[i].Gives = givesOf(p.GetGives())
		out[i].ResourceOnly = p.GetResourceOnly()
	}
	return out, resp.GetGuarded(), nil
}

// givesOf reads what a permit gives. One entity that is no GRN leaves
// the whole of it untold.
func givesOf(given []*policyv1.Given) []policyrelay.Given {
	var out []policyrelay.Given
	for _, g := range given {
		resource, err := grn.Parse(g.GetResource().GetId())
		if err != nil {
			return nil
		}
		out = append(out, policyrelay.Given{Action: g.GetAction(), Resource: resource, Within: g.GetWithin()})
	}
	return out
}

// describe copies onto a policy what a listing with bodies says of it.
func describe(to *policyrelay.Policy, p *policyv1.PolicySummary) error {
	if p.GetBody() != nil {
		body, err := bodyOf(p.GetBody())
		if err != nil {
			return err
		}
		to.Body = &body
	}
	// A list holds no text of a document's access policy. The service
	// sends the text of one that has no choices to be read here.
	if to.ManagedBy == policyrelay.ManagedByDocuments && to.Body != nil {
		readDocumentRule(to, *to.Body)
		to.Body = nil
	}
	if p.GetUpdatedAt() != nil {
		to.UpdatedAt = p.GetUpdatedAt().AsTime()
	}
	// The service names its own write by its caller's subject, which is
	// no GRN and names no one a reader knows.
	if _, err := grn.Parse(p.GetUpdatedBy()); err == nil {
		to.UpdatedBy = p.GetUpdatedBy()
	}
	return nil
}

// readDocumentRule says on a sharing setting's policy what its default
// version's body covers, where writing that setting again gives that
// text.
func readDocumentRule(to *policyrelay.Policy, body policyrelay.Body) {
	if to.ManagedBy != policyrelay.ManagedByDocuments {
		return
	}
	if rule, ok := feedgrpc.ReadDocumentRule(to.Name, to.Resource, body.Text); ok {
		to.DocumentRule = documentRuleOf(rule)
	}
}

func documentRuleOf(r feedgrpc.DocumentRule) *policyrelay.DocumentRule {
	out := &policyrelay.DocumentRule{Kind: string(r.Kind), Principals: r.Principals}
	for _, action := range r.Actions {
		out.Actions = append(out.Actions, string(action))
	}
	return out
}

// ListAudit reads a page of the organization's audit records.
func (c *Client) ListAudit(
	ctx context.Context, reader, orgGRN grn.GRN, policy string, pageSize int32, pageToken string,
) (policyrelay.AuditPage, error) {
	who, err := subject(reader)
	if err != nil {
		return policyrelay.AuditPage{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, feedgrpc.CallTimeout)
	defer cancel()
	resp, err := c.client.ListAuditRecords(ctx, &policyv1.ListAuditRecordsRequest{
		Writer: who, Org: orgGRN.String(), Policy: policy, PageSize: pageSize, PageToken: pageToken,
	})
	if err != nil {
		return policyrelay.AuditPage{}, relayed(err)
	}
	page := policyrelay.AuditPage{
		Records:       make([]policyrelay.AuditRecord, 0, len(resp.GetRecords())),
		NextPageToken: resp.GetNextPageToken(),
	}
	for _, r := range resp.GetRecords() {
		// A policy service newer than this process holds kinds it does
		// not know, which it leaves out rather than fail the page.
		if _, declared := policyv1.AuditRecordKind_name[int32(r.GetKind())]; !declared {
			continue
		}
		kind, err := auditKindOf(r.GetKind())
		if err != nil {
			return policyrelay.AuditPage{}, err
		}
		record, err := auditRecordOf(r, kind)
		if err != nil {
			return policyrelay.AuditPage{}, err
		}
		page.Records = append(page.Records, record)
	}
	return page, nil
}

// auditRecordOf is r, of the kind it was read as.
func auditRecordOf(r *policyv1.AuditRecord, kind policyrelay.AuditKind) (policyrelay.AuditRecord, error) {
	record := policyrelay.AuditRecord{
		ID: r.GetId(), Kind: kind,
		FirstAt: r.GetFirstAt().AsTime(), LastAt: r.GetLastAt().AsTime(),
		Count: r.GetCount(), Service: r.GetService(), Subject: r.GetSubject(),
		Action: r.GetAction(), Resource: r.GetResource(), Outcome: r.GetOutcome(),
		PolicyIDs: r.GetPolicyIds(), VersionFrom: r.GetVersionFrom(), VersionTo: r.GetVersionTo(),
		NameFrom: r.GetNameFrom(), NameTo: r.GetNameTo(), Actor: r.GetActor(), Askers: r.GetAskers(),
		Change: r.GetPartOfChange(),
	}
	if t := r.GetTrial(); t != nil {
		trial := policyrelay.AuditTrial{By: t.GetBy()}
		var err error
		if trial.Now, err = triedOf(t.GetNow()); err != nil {
			return policyrelay.AuditRecord{}, err
		}
		if trial.Applied, err = triedOf(t.GetApplied()); err != nil {
			return policyrelay.AuditRecord{}, err
		}
		record.Trial = &trial
	}
	record.Undoable = r.GetUndoable()
	record.Undoes, record.UndoneBy = tiedOf(r.GetUndoes()), tiedOf(r.GetUndoneBy())
	if r.GetDay() != nil {
		record.Day = r.GetDay().AsTime()
	}
	return record, nil
}

func tiedOf(t *policyv1.AuditTied) *policyrelay.AuditTied {
	if t == nil {
		return nil
	}
	return &policyrelay.AuditTied{
		ID: t.GetId(), Subject: t.GetSubject(), Actor: t.GetActor(), At: t.GetAt().AsTime(),
		Outcome: t.GetOutcome(), VersionFrom: t.GetVersionFrom(), VersionTo: t.GetVersionTo(),
	}
}

func auditKindOf(k policyv1.AuditRecordKind) (policyrelay.AuditKind, error) {
	switch k {
	case policyv1.AuditRecordKind_AUDIT_RECORD_KIND_WRITE:
		return policyrelay.AuditWrite, nil
	case policyv1.AuditRecordKind_AUDIT_RECORD_KIND_DENIAL:
		return policyrelay.AuditDenial, nil
	case policyv1.AuditRecordKind_AUDIT_RECORD_KIND_DENIAL_OVERFLOW:
		return policyrelay.AuditDenialOverflow, nil
	case policyv1.AuditRecordKind_AUDIT_RECORD_KIND_TRIAL:
		return policyrelay.AuditTried, nil
	case policyv1.AuditRecordKind_AUDIT_RECORD_KIND_UNSPECIFIED:
	}
	return "", errorx.New(errorx.KindInternal, "policy service answered an audit record of no kind")
}

// relayed carries the service's refusal as the kind it answered with,
// and its message, which the service wrote for the writer. A credential
// the service does not accept is the platform's fault and not the
// caller's.
func relayed(err error) error {
	switch {
	case err == nil:
		return nil
	case status.Code(err) == codes.Unauthenticated:
		return errorx.Wrap(err, "policy service refused the platform's credential", errorx.KindUnavailable)
	case isBehind(err):
		return policyrelay.ErrBehind
	default:
		return wire.ErrorOf(err)
	}
}

// The ErrorInfo of a write the service refused since it was not told of
// a change the write rests on.
const (
	behindReason = "BEHIND"
	behindDomain = "garam.policy.v1"
)

func isBehind(err error) bool {
	st, ok := status.FromError(err)
	return ok && st.Code() == codes.FailedPrecondition && slices.ContainsFunc(st.Details(), func(d any) bool {
		info, ok := d.(*errdetails.ErrorInfo)
		return ok && info.GetReason() == behindReason && info.GetDomain() == behindDomain
	})
}

// policyGRN names the policy the service is asked about, which it
// takes as `grn:<org>/iam/policy/<id>`.
func policyGRN(w policyrelay.Write) string {
	return grn.New(w.Org.Identifier, "policy", w.ID).String()
}

// subject names the writer as the entity type its GRN's service
// declares.
func subject(g grn.GRN) (*policyv1.Subject, error) {
	typ, err := entityType(g)
	if err != nil {
		return nil, err
	}
	return &policyv1.Subject{Type: typ, Id: g.String()}, nil
}

func parties(w policyrelay.Write, body policyrelay.Body) (*policyv1.Subject, *policyv1.PolicyBody, error) {
	writer, err := subject(w.Writer)
	if err != nil {
		return nil, nil, err
	}
	pb, err := protoBody(body)
	if err != nil {
		return nil, nil, err
	}
	return writer, pb, nil
}

func entityType(g grn.GRN) (string, error) {
	if err := g.Validate(); err != nil {
		return "", errorx.Wrap(err, "policy relay names no GRN", errorx.KindInvalidArgument)
	}
	info, ok := grn.Types(g.Service)[g.ServiceType]
	if !ok {
		return "", errorx.New(errorx.KindInvalidArgument, "no entity type for "+g.Service+" "+g.ServiceType)
	}
	return info.Entity, nil
}

func entityRef(g grn.GRN) (*policyv1.EntityRef, error) {
	typ, err := entityType(g)
	if err != nil {
		return nil, err
	}
	return &policyv1.EntityRef{Type: typ, Id: g.String()}, nil
}

func protoBody(b policyrelay.Body) (*policyv1.PolicyBody, error) {
	switch b.Kind {
	case policyrelay.KindGuardrail:
		return &policyv1.PolicyBody{Body: &policyv1.PolicyBody_Guardrail{Guardrail: b.Text}}, nil
	case policyrelay.KindPermit:
		return &policyv1.PolicyBody{Body: &policyv1.PolicyBody_Permit{Permit: b.Text}}, nil
	case policyrelay.KindRoleLink:
		if b.Link == nil {
			return nil, errorx.New(errorx.KindInvalidArgument, "a role link carries a role link")
		}
		principal, err := entityRef(b.Link.Principal)
		if err != nil {
			return nil, err
		}
		resource, err := entityRef(b.Link.Resource)
		if err != nil {
			return nil, err
		}
		role, err := protoRole(b.Link.Role)
		if err != nil {
			return nil, err
		}
		scope, err := protoScope(b.Link.Scope)
		if err != nil {
			return nil, err
		}
		return &policyv1.PolicyBody{Body: &policyv1.PolicyBody_RoleLink{RoleLink: &policyv1.RoleLink{
			Role: role, Scope: scope, Principal: principal, Resource: resource,
		}}}, nil
	}
	return nil, errorx.New(errorx.KindInvalidArgument, "policy kind is not role-link, guardrail or permit")
}

func protoRole(r policyrelay.Role) (policyv1.Role, error) {
	// The worker role and the bot scope have no arm: the platform's own
	// bot links are the feed's to write, not the relay's.
	switch r {
	case policyrelay.RoleOwner:
		return policyv1.Role_ROLE_OWNER, nil
	case policyrelay.RoleAdmin:
		return policyv1.Role_ROLE_ADMIN, nil
	case policyrelay.RoleMember:
		return policyv1.Role_ROLE_MEMBER, nil
	case policyrelay.RoleWorker:
	}
	return 0, errorx.New(errorx.KindInvalidArgument, "org: unknown role")
}

func protoScope(s policyrelay.Scope) (policyv1.RoleScope, error) {
	switch s {
	case policyrelay.ScopeOrganization:
		return policyv1.RoleScope_ROLE_SCOPE_ORGANIZATION, nil
	case policyrelay.ScopeTeamOrProject:
		return policyv1.RoleScope_ROLE_SCOPE_TEAM_OR_PROJECT, nil
	case policyrelay.ScopeBot:
	}
	return 0, errorx.New(errorx.KindInvalidArgument, "role link scope is not organization or team-or-project")
}

// bodyOf reads a stored body back. The service stores what the
// platform sent, so a body of none of the three kinds is the service's
// fault.
func bodyOf(pb *policyv1.PolicyBody) (policyrelay.Body, error) {
	switch b := pb.GetBody().(type) {
	case *policyv1.PolicyBody_Guardrail:
		return policyrelay.Body{Kind: policyrelay.KindGuardrail, Text: b.Guardrail}, nil
	case *policyv1.PolicyBody_Permit:
		return policyrelay.Body{Kind: policyrelay.KindPermit, Text: b.Permit}, nil
	case *policyv1.PolicyBody_RoleLink:
		l := b.RoleLink
		principal, err := grn.Parse(l.GetPrincipal().GetId())
		if err != nil {
			return policyrelay.Body{}, errorx.Wrap(err, "policy service answered a role link principal", errorx.KindInternal)
		}
		resource, err := grn.Parse(l.GetResource().GetId())
		if err != nil {
			return policyrelay.Body{}, errorx.Wrap(err, "policy service answered a role link resource", errorx.KindInternal)
		}
		scope, err := scopeOf(l.GetScope())
		if err != nil {
			return policyrelay.Body{}, err
		}
		role, err := roleOf(l.GetRole())
		if err != nil {
			return policyrelay.Body{}, err
		}
		return policyrelay.Body{Kind: policyrelay.KindRoleLink, Link: &policyrelay.RoleLink{
			Role: role, Scope: scope, Principal: principal, Resource: resource,
		}}, nil
	}
	return policyrelay.Body{}, errorx.New(errorx.KindInternal, "policy service answered a body of no kind")
}

// roleOf, scopeOf, kindOf and statusOf read the service's enums back
// exhaustively: a value the platform does not know, or one left
// unspecified, is the service's fault and never a value the spec's
// enums forbid.
func roleOf(r policyv1.Role) (policyrelay.Role, error) {
	switch r {
	case policyv1.Role_ROLE_OWNER:
		return policyrelay.RoleOwner, nil
	case policyv1.Role_ROLE_ADMIN:
		return policyrelay.RoleAdmin, nil
	case policyv1.Role_ROLE_MEMBER:
		return policyrelay.RoleMember, nil
	case policyv1.Role_ROLE_WORKER:
		return policyrelay.RoleWorker, nil
	case policyv1.Role_ROLE_UNSPECIFIED:
	}
	return "", errorx.New(errorx.KindInternal, "policy service answered a role link of no role")
}

func scopeOf(s policyv1.RoleScope) (policyrelay.Scope, error) {
	switch s {
	case policyv1.RoleScope_ROLE_SCOPE_ORGANIZATION:
		return policyrelay.ScopeOrganization, nil
	case policyv1.RoleScope_ROLE_SCOPE_TEAM_OR_PROJECT:
		return policyrelay.ScopeTeamOrProject, nil
	case policyv1.RoleScope_ROLE_SCOPE_BOT:
		return policyrelay.ScopeBot, nil
	case policyv1.RoleScope_ROLE_SCOPE_UNSPECIFIED:
	}
	return "", errorx.New(errorx.KindInternal, "policy service answered a role link of no scope")
}

func kindOf(k policyv1.PolicyKind) (policyrelay.Kind, error) {
	switch k {
	case policyv1.PolicyKind_POLICY_KIND_ROLE_LINK:
		return policyrelay.KindRoleLink, nil
	case policyv1.PolicyKind_POLICY_KIND_GUARDRAIL:
		return policyrelay.KindGuardrail, nil
	case policyv1.PolicyKind_POLICY_KIND_PERMIT:
		return policyrelay.KindPermit, nil
	case policyv1.PolicyKind_POLICY_KIND_UNSPECIFIED:
	}
	return "", errorx.New(errorx.KindInternal, "policy service answered a policy of no kind")
}

func statusOf(s policyv1.PolicyStatus) (policyrelay.Status, error) {
	switch s {
	case policyv1.PolicyStatus_POLICY_STATUS_DRAFT:
		return policyrelay.StatusDraft, nil
	case policyv1.PolicyStatus_POLICY_STATUS_ACTIVE:
		return policyrelay.StatusActive, nil
	case policyv1.PolicyStatus_POLICY_STATUS_UNSPECIFIED:
	}
	return "", errorx.New(errorx.KindInternal, "policy service answered a policy of no status")
}

func policyOf(p *policyv1.PolicySummary) (policyrelay.Policy, error) {
	id := p.GetPolicy()
	if i := strings.LastIndex(id, "/"); i >= 0 {
		id = id[i+1:]
	}
	kind, err := kindOf(p.GetKind())
	if err != nil {
		return policyrelay.Policy{}, err
	}
	status, err := statusOf(p.GetStatus())
	if err != nil {
		return policyrelay.Policy{}, err
	}
	out := policyrelay.Policy{
		ID: id, Name: p.GetName(), Kind: kind, Status: status,
		DefaultVersion: p.GetDefaultVersion(), ManagedBy: managedBy(id),
		Resource: p.GetResource(),
	}
	if p.GetChoices() != nil {
		choices, err := choicesOf(p.GetChoices())
		if err != nil {
			return policyrelay.Policy{}, err
		}
		out.Choices = &choices
	}
	return out, nil
}

// managedPrefixes is what each identifier the platform derives begins
// with, by who writes it. A policy a person writes is named by
// policyrelay.NewID, `p-`, so none begins with any of them.
var managedPrefixes = []struct {
	prefix string
	by     policyrelay.ManagedBy
}{
	{feedgrpc.SharePrefix, policyrelay.ManagedByDocuments},
	{"link-owner-", policyrelay.ManagedByMembers},
	{"link-admin-", policyrelay.ManagedByMembers},
	{"link-member-", policyrelay.ManagedByMembers},
	{"link-scoped-", policyrelay.ManagedByMembers},
	{"link-team-", policyrelay.ManagedByMembers},
	{"link-worker-", policyrelay.ManagedByBots},
	{"link-bot-owner-", policyrelay.ManagedByBots},
	{app.GrantPrefix, policyrelay.ManagedByClusters},
}

// managedBy reads from a policy's identifier what the platform wrote it
// for, so a policy stored before is read as one written now.
func managedBy(id string) policyrelay.ManagedBy {
	for _, m := range managedPrefixes {
		if strings.HasPrefix(id, m.prefix) {
			return m.by
		}
	}
	return ""
}

// Undo implements policyrelay.Service.
func (c *Client) Undo(ctx context.Context, w policyrelay.Write, line int64) (policyrelay.Undone, error) {
	writer, err := subject(w.Writer)
	if err != nil {
		return policyrelay.Undone{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, feedgrpc.CallTimeout)
	defer cancel()
	resp, err := c.client.UndoWrite(ctx, &policyv1.UndoWriteRequest{
		Writer: writer, Org: w.Org.String(), Id: line, NeedsCarried: w.NeedsCarried,
	})
	if err != nil {
		return policyrelay.Undone{}, relayed(err)
	}
	out := policyrelay.Undone{By: resp.GetChangedBy(), Actor: resp.GetChangedActor()}
	if at := resp.GetChangedAt(); at != nil {
		out.At = at.AsTime()
	}
	switch resp.GetResult() {
	case policyv1.UndoResult_UNDO_RESULT_UNDONE:
		out.Result = policyrelay.UndoDone
	case policyv1.UndoResult_UNDO_RESULT_NEVER:
		out.Result = policyrelay.UndoNever
	case policyv1.UndoResult_UNDO_RESULT_CHANGED:
		out.Result = policyrelay.UndoChanged
	case policyv1.UndoResult_UNDO_RESULT_UNSPECIFIED:
		return policyrelay.Undone{}, errorx.New(errorx.KindInternal, "policy service said nothing of the undoing")
	default:
		return policyrelay.Undone{}, errorx.New(errorx.KindInternal, "policy service answered an unknown undoing")
	}
	return out, nil
}
