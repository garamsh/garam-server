package grpc

import (
	"context"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/garamsh/garam/lib/errorx"

	policyv1 "github.com/garamsh/garam-server/lib/policy-sdk-go/gen/garam/policy/v1"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
)

// senderTo is a sender to service over a real connection.
func senderTo(t *testing.T, service policyv1.PolicyServiceServer) *Sender {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	srv := grpc.NewServer()
	policyv1.RegisterPolicyServiceServer(srv, service)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	conn, err := grpc.NewClient(lis.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	return NewSender(policyv1.NewPolicyServiceClient(conn))
}

// told keeps what it is told of the organizations, and had more of some.
type told struct {
	policyv1.UnimplementedPolicyServiceServer
	ahead []*policyv1.OrgCarried
	got   []*policyv1.OrgCarried
}

func (s *told) RecordCarried(_ context.Context, r *policyv1.RecordCarriedRequest) (*policyv1.RecordCarriedResponse, error) {
	s.got = r.GetOrgs()
	return &policyv1.RecordCarriedResponse{Ahead: s.ahead}, nil
}

func TestSendCarried_AnswersWhatTheServiceHadMoreOf(t *testing.T) {
	s := &told{ahead: []*policyv1.OrgCarried{{Org: "b", Number: 9}}}
	ahead, err := senderTo(t, s).SendCarried(t.Context(), []policyfeed.OrgCarried{{Org: "a", Number: 3}, {Org: "b", Number: 4}})
	require.NoError(t, err)
	assert.Equal(t, []policyfeed.OrgCarried{{Org: "b", Number: 9}}, ahead)
	require.Len(t, s.got, 2)
	assert.Equal(t, "b", s.got[1].GetOrg())
	assert.Equal(t, int64(4), s.got[1].GetNumber())
}

// The feed leaves a policy service of before alone by this kind.
func TestSendCarried_AServiceOfBeforeIsSaidToBeOne(t *testing.T) {
	_, err := senderTo(t, policyv1.UnimplementedPolicyServiceServer{}).SendCarried(t.Context(), []policyfeed.OrgCarried{{Org: "a", Number: 1}})
	assert.True(t, errorx.IsKind(err, errorx.KindUnimplemented), "%v", err)
}
