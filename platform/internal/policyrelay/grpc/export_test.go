package grpc_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	policyv1 "github.com/garamsh/garam-server/lib/policy-sdk-go/gen/garam/policy/v1"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	relaygrpc "github.com/garamsh/garam-server/platform/internal/policyrelay/grpc"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// exporting answers one page of each and keeps what it was asked.
type exporting struct {
	policyv1.PolicyServiceClient
	policies *policyv1.ExportPoliciesResponse
	records  *policyv1.ExportAuditRecordsResponse
	err      error

	policiesIn *policyv1.ExportPoliciesRequest
	recordsIn  *policyv1.ExportAuditRecordsRequest
}

func (e *exporting) ExportPolicies(_ context.Context, in *policyv1.ExportPoliciesRequest, _ ...grpc.CallOption) (*policyv1.ExportPoliciesResponse, error) {
	e.policiesIn = in
	return e.policies, e.err
}

func (e *exporting) ExportAuditRecords(_ context.Context, in *policyv1.ExportAuditRecordsRequest, _ ...grpc.CallOption) (*policyv1.ExportAuditRecordsResponse, error) {
	e.recordsIn = in
	return e.records, e.err
}

func TestExportPolicies_AnswersEachVersionWithItsPolicy(t *testing.T) {
	made, changed, wrote := time.Unix(1, 0).UTC(), time.Unix(3, 0).UTC(), time.Unix(2, 0).UTC()
	policy := summary(policyv1.PolicyKind_POLICY_KIND_PERMIT, policyv1.PolicyStatus_POLICY_STATUS_ACTIVE)
	policy.UpdatedAt = timestamppb.New(changed)
	service := &exporting{policies: &policyv1.ExportPoliciesResponse{Versions: []*policyv1.ExportedVersion{{
		Policy: policy, PolicyCreatedAt: timestamppb.New(made), DividedActions: true,
		Version: &policyv1.PolicyVersion{
			Version: 4, CreatedBy: "platform", CreatedAt: timestamppb.New(wrote),
			Body: &policyv1.PolicyBody{Body: &policyv1.PolicyBody_Permit{Permit: "permit (principal, action, resource);"}},
		},
	}}}}

	got, err := relaygrpc.New(service).ExportPolicies(context.Background(), grn.Org("acme"), policyrelay.VersionPlace{Policy: "grn:acme/iam/policy/p-0", Version: 9}, 50)

	require.NoError(t, err)
	assert.Equal(t, []policyrelay.ExportedVersion{{
		PolicyGRN: "grn:acme/iam/policy/p-1", CreatedAt: made,
		Policy:         policyrelay.Policy{ID: "p-1", Name: "n", Kind: policyrelay.KindPermit, Status: policyrelay.StatusActive, DefaultVersion: 2, UpdatedAt: changed},
		Version:        policyrelay.Version{Number: 4, CreatedBy: "platform", CreatedAt: wrote, Body: policyrelay.Body{Kind: policyrelay.KindPermit, Text: "permit (principal, action, resource);"}},
		DividedActions: true,
	}}, got)
	asked := service.policiesIn
	assert.Equal(t, "grn:root/iam/org/acme", asked.GetOrg())
	assert.Equal(t, "grn:acme/iam/policy/p-0", asked.GetAfterPolicy())
	assert.EqualValues(t, 9, asked.GetAfterVersion())
	assert.EqualValues(t, 50, asked.GetLimit())
}

func TestExportRecords_AnswersTheChangeAWriteWasPartOf(t *testing.T) {
	service := &exporting{records: &policyv1.ExportAuditRecordsResponse{Records: []*policyv1.AuditRecord{{
		Id: 5, Kind: policyv1.AuditRecordKind_AUDIT_RECORD_KIND_WRITE, Outcome: "created", PartOfChange: "31",
	}}}}

	got, err := relaygrpc.New(service).ExportRecords(context.Background(), grn.Org("acme"), 4, 50)

	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, policyrelay.AuditWrite, got[0].Kind)
	assert.Equal(t, "31", got[0].Change)
	asked := service.recordsIn
	assert.Equal(t, "grn:root/iam/org/acme", asked.GetOrg())
	assert.EqualValues(t, 4, asked.GetAfter())
	assert.EqualValues(t, 50, asked.GetLimit())
}

func TestExport_AnswersWhyTheServiceDidNot(t *testing.T) {
	for code, kind := range map[codes.Code]errorx.Kind{
		codes.Unavailable:      errorx.KindUnavailable,
		codes.DeadlineExceeded: errorx.KindDeadlineExceeded,
		codes.PermissionDenied: errorx.KindPermissionDenied,
	} {
		client := relaygrpc.New(&exporting{err: status.Error(code, "no")})

		_, err := client.ExportPolicies(context.Background(), grn.Org("acme"), policyrelay.VersionPlace{}, 1)
		assert.True(t, errorx.IsKind(err, kind), "%s: %v", code, err)
		_, err = client.ExportRecords(context.Background(), grn.Org("acme"), 0, 1)
		assert.True(t, errorx.IsKind(err, kind), "%s: %v", code, err)
	}
}
