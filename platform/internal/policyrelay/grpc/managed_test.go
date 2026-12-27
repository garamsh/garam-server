package grpc_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	policyv1 "github.com/garamsh/garam-server/lib/policy-sdk-go/gen/garam/policy/v1"
	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	feedgrpc "github.com/garamsh/garam-server/platform/internal/policyfeed/grpc"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	relaygrpc "github.com/garamsh/garam-server/platform/internal/policyrelay/grpc"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

// writtenClient keeps the identifier of every policy a sender creates.
type writtenClient struct {
	policyv1.PolicyServiceClient
	ids *[]string
}

func (c writtenClient) CreatePolicy(
	_ context.Context, in *policyv1.CreatePolicyRequest, _ ...grpc.CallOption,
) (*policyv1.CreatePolicyResponse, error) {
	*c.ids = append(*c.ids, in.GetPolicy())
	return &policyv1.CreatePolicyResponse{}, nil
}

func (writtenClient) ActivatePolicy(
	context.Context, *policyv1.ActivatePolicyRequest, ...grpc.CallOption,
) (*policyv1.ActivatePolicyResponse, error) {
	return &policyv1.ActivatePolicyResponse{}, nil
}

func (writtenClient) DeletePolicy(
	context.Context, *policyv1.DeletePolicyRequest, ...grpc.CallOption,
) (*policyv1.DeletePolicyResponse, error) {
	return &policyv1.DeletePolicyResponse{}, nil
}

// marked lists the policies of ids and answers each one's mark.
func marked(t *testing.T, ids []string) []policyrelay.ManagedBy {
	t.Helper()
	found := make([]*policyv1.PolicySummary, len(ids))
	for i, id := range ids {
		found[i] = summary(policyv1.PolicyKind_POLICY_KIND_ROLE_LINK, policyv1.PolicyStatus_POLICY_STATUS_ACTIVE)
		found[i].Policy = id
	}
	client := relaygrpc.New(stubClient{list: &policyv1.ListPoliciesResponse{Policies: found}})
	got, err := client.List(context.Background(), reader, grn.Org("acme"))
	require.NoError(t, err)
	out := make([]policyrelay.ManagedBy, len(got))
	for i, p := range got {
		out[i] = p.ManagedBy
	}
	return out
}

// The identifiers are the ones the platform's own writers send, so a
// writer that names a policy another way loses its mark here.
func TestList_MarksWhatThePlatformsWritersWrite(t *testing.T) {
	const (
		orgGRN = "grn:root/iam/org/acme"
		user   = "grn:root/iam/user/lee"
		team   = "grn:acme/iam/group/eng"
		bot    = "grn:acme/iam/bot/scout"
		page   = "grn:acme/iam/document/plan"
	)
	send := func(write func(*feedgrpc.Sender) error) []string {
		var ids []string
		require.NoError(t, write(feedgrpc.NewSender(writtenClient{ids: &ids})))
		require.NotEmpty(t, ids)
		return ids
	}
	ctx := context.Background()
	writers := map[string]struct {
		ids  []string
		want policyrelay.ManagedBy
	}{
		"a member's role": {send(func(s *feedgrpc.Sender) error {
			var all []policyfeed.Link
			for _, role := range []string{"owner", "admin", "member"} {
				all = append(all, policyfeed.Link{Org: orgGRN, User: user, Role: role})
			}
			_, err := s.SendLinks(ctx, all)
			return err
		}), policyrelay.ManagedByMembers},
		"a group's roles": {send(func(s *feedgrpc.Sender) error {
			_, err := s.SendScopedLinks(ctx, []policyfeed.ScopedLink{{Owner: team, Roles: []string{"admin"}}})
			return err
		}), policyrelay.ManagedByMembers},
		"a team's grant": {send(func(s *feedgrpc.Sender) error {
			_, err := s.SendTeamLinks(ctx, []policyfeed.TeamLink{{Team: team, Resource: orgGRN, Role: "member"}})
			return err
		}), policyrelay.ManagedByMembers},
		"a bot's links": {send(func(s *feedgrpc.Sender) error {
			_, err := s.SendBotLinks(ctx, []policyfeed.BotLink{{Bot: bot, Worker: true, Owner: user}})
			return err
		}), policyrelay.ManagedByBots},
		"a page's share": {send(func(s *feedgrpc.Sender) error {
			_, err := s.SendDocumentAccess(ctx, []policyfeed.DocumentAccess{{
				Kind: policyfeed.DocumentShare, Doc: page, Principal: user, Role: string(cowork.RoleView),
			}})
			return err
		}), policyrelay.ManagedByDocuments},
		"an installed connector's permit": {
			[]string{"grn:acme/iam/policy/" + (&app.Installation{Incarnation: "0a1b"}).BotHostGrantID()},
			policyrelay.ManagedByClusters,
		},
	}
	for name, writer := range writers {
		t.Run(name, func(t *testing.T) {
			for i, got := range marked(t, writer.ids) {
				assert.Equal(t, writer.want, got, writer.ids[i])
			}
		})
	}
}

// What a person writes is named by NewID, whatever it says: a role
// link of a bot among them.
func TestList_LeavesWhatAPersonWroteUnmarked(t *testing.T) {
	id, err := policyrelay.NewID()
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(id, "p-"), id)

	assert.Equal(t, []policyrelay.ManagedBy{""}, marked(t, []string{"grn:acme/iam/policy/" + id}))
}

// The mark is read off the identifier and is all that reading adds: the
// rest of a marked policy is what a person's is, and nothing is written
// to the service, whose client here answers no write.
func TestList_TheMarkChangesNothingElse(t *testing.T) {
	own := summary(policyv1.PolicyKind_POLICY_KIND_ROLE_LINK, policyv1.PolicyStatus_POLICY_STATUS_ACTIVE)
	derived := summary(policyv1.PolicyKind_POLICY_KIND_ROLE_LINK, policyv1.PolicyStatus_POLICY_STATUS_ACTIVE)
	derived.Policy = "grn:acme/iam/policy/link-member-0a1b"
	client := relaygrpc.New(stubClient{list: &policyv1.ListPoliciesResponse{
		Policies: []*policyv1.PolicySummary{own, derived},
	}})

	got, err := client.List(context.Background(), reader, grn.Org("acme"))

	require.NoError(t, err)
	require.Len(t, got, 2)
	want := got[0]
	want.ID, want.ManagedBy = "link-member-0a1b", policyrelay.ManagedByMembers
	assert.Equal(t, want, got[1])
}
