package grpc

import (
	"context"

	"google.golang.org/protobuf/types/known/timestamppb"

	policyv1 "github.com/garamsh/garam-server/lib/policy-sdk-go/gen/garam/policy/v1"
	feedgrpc "github.com/garamsh/garam-server/platform/internal/policyfeed/grpc"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/errorx"
)

// Compile-time check that Client satisfies policyrelay.AccessReader.
var _ policyrelay.AccessReader = (*Client)(nil)

// ListAccess reads the policy service's lines of an organization's
// access log.
func (c *Client) ListAccess(ctx context.Context, q policyrelay.AccessQuery) (policyrelay.Accessed, error) {
	who, err := subject(q.Reader)
	if err != nil {
		return policyrelay.Accessed{}, err
	}
	req := &policyv1.ListAccessRequest{
		Writer: who, Org: q.Org.String(), Who: q.Who, Writes: q.Writes, Denials: q.Denials, Actions: q.Actions,
		Automatic: q.Automatic, CountAutomatic: q.CountAutomatic, Limit: int32(q.Limit),
	}
	if !q.Actor.IsZero() {
		if err := q.Actor.Validate(); err != nil {
			return policyrelay.Accessed{}, errorx.Wrap(err, "access log names no actor GRN", errorx.KindInvalidArgument)
		}
		req.Actor = &policyv1.Actor{Type: "bot", Id: q.Actor.String()}
	}
	switch q.WhoKind {
	case "":
	case "person":
		req.WhoKind = policyv1.AccessWhoKind_ACCESS_WHO_KIND_PERSON
	case "bot":
		req.WhoKind = policyv1.AccessWhoKind_ACCESS_WHO_KIND_BOT
	default:
		return policyrelay.Accessed{}, errorx.New(errorx.KindInternal, "access log: unknown kind of who")
	}
	if q.Search != nil {
		req.Search = &policyv1.AccessSearch{Grns: q.Search.GRNs, Name: q.Search.Name}
	}
	if !q.From.IsZero() {
		req.From = timestamppb.New(q.From)
	}
	if !q.To.IsZero() {
		req.To = timestamppb.New(q.To)
	}
	if q.Before != nil {
		req.Before = &policyv1.AccessPosition{At: timestamppb.New(q.Before.At), Id: q.Before.ID}
	}
	ctx, cancel := context.WithTimeout(ctx, feedgrpc.CallTimeout)
	defer cancel()
	resp, err := c.client.ListAccess(ctx, req)
	if err != nil {
		return policyrelay.Accessed{}, relayed(err)
	}
	out := policyrelay.Accessed{
		Records:          make([]policyrelay.AuditRecord, 0, len(resp.GetRecords())),
		DeniedIncomplete: resp.GetDenialsIncomplete(),
		AutomaticCount:   int(resp.GetAutomaticCount()),
	}
	for _, r := range resp.GetRecords() {
		kind, err := auditKindOf(r.GetKind())
		if err != nil {
			return policyrelay.Accessed{}, err
		}
		record, err := auditRecordOf(r, kind)
		if err != nil {
			return policyrelay.Accessed{}, err
		}
		out.Records = append(out.Records, record)
	}
	return out, nil
}
