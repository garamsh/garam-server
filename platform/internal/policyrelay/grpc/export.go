package grpc

import (
	"context"

	policyv1 "github.com/garamsh/garam-server/lib/policy-sdk-go/gen/garam/policy/v1"
	feedgrpc "github.com/garamsh/garam-server/platform/internal/policyfeed/grpc"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/grn"
)

var _ policyrelay.Exporter = (*Client)(nil)

// ExportPolicies implements policyrelay.Exporter.
func (c *Client) ExportPolicies(ctx context.Context, org grn.GRN, after policyrelay.VersionPlace, limit int) ([]policyrelay.ExportedVersion, error) {
	ctx, cancel := context.WithTimeout(ctx, feedgrpc.CallTimeout)
	defer cancel()
	resp, err := c.client.ExportPolicies(ctx, &policyv1.ExportPoliciesRequest{
		Org: org.String(), AfterPolicy: after.Policy, AfterVersion: after.Version, Limit: int32(limit),
	})
	if err != nil {
		return nil, relayed(err)
	}
	out := make([]policyrelay.ExportedVersion, 0, len(resp.GetVersions()))
	for _, v := range resp.GetVersions() {
		policy, err := policyOf(v.GetPolicy())
		if err != nil {
			return nil, err
		}
		policy.UpdatedAt = v.GetPolicy().GetUpdatedAt().AsTime()
		body, err := bodyOf(v.GetVersion().GetBody())
		if err != nil {
			return nil, err
		}
		out = append(out, policyrelay.ExportedVersion{
			PolicyGRN: v.GetPolicy().GetPolicy(), CreatedAt: v.GetPolicyCreatedAt().AsTime(), Policy: policy,
			Version: policyrelay.Version{
				Number: v.GetVersion().GetVersion(), Body: body,
				CreatedBy: v.GetVersion().GetCreatedBy(), CreatedAt: v.GetVersion().GetCreatedAt().AsTime(),
			},
			DividedActions: v.GetDividedActions(),
		})
	}
	return out, nil
}

// ExportRecords implements policyrelay.Exporter.
func (c *Client) ExportRecords(ctx context.Context, org grn.GRN, after int64, limit int) ([]policyrelay.AuditRecord, error) {
	ctx, cancel := context.WithTimeout(ctx, feedgrpc.CallTimeout)
	defer cancel()
	resp, err := c.client.ExportAuditRecords(ctx, &policyv1.ExportAuditRecordsRequest{
		Org: org.String(), After: after, Limit: int32(limit),
	})
	if err != nil {
		return nil, relayed(err)
	}
	out := make([]policyrelay.AuditRecord, 0, len(resp.GetRecords()))
	for _, r := range resp.GetRecords() {
		kind, err := auditKindOf(r.GetKind())
		if err != nil {
			return nil, err
		}
		record, err := auditRecordOf(r, kind)
		if err != nil {
			return nil, err
		}
		out = append(out, record)
	}
	return out, nil
}
