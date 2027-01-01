//go:build policyservice

package integration_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"testing"

	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	feedpg "github.com/garamsh/garam-server/platform/internal/policyfeed/postgres"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// made creates a team or a project as the owner and answers the path of
// its members and its GRN.
func (s *relayStack) made(t *testing.T, of, name string) (members, id string) {
	t.Helper()
	status, got := browse(t, http.MethodPost, s.origin+"/"+of, s.owner,
		fmt.Sprintf(`{"name":%q}`, name))
	require.Equal(t, http.StatusCreated, status, got)
	var one struct {
		GRN string `json:"grn"`
	}
	require.NoError(t, json.Unmarshal([]byte(got), &one))
	s.rp.deliver(t)
	return "/" + of + "/" + path.Base(one.GRN) + "/members", one.GRN
}

// put adds who to the members at members, and take removes them.
func (s *relayStack) put(t *testing.T, as *http.Cookie, members, who string) (int, string) {
	t.Helper()
	status, got := browse(t, http.MethodPost, s.origin+members, as,
		fmt.Sprintf(`{"memberGrn":%q}`, who))
	s.rp.deliver(t)
	return status, got
}

func (s *relayStack) take(t *testing.T, as *http.Cookie, members, who string) (int, string) {
	t.Helper()
	status, got := browse(t, http.MethodDelete,
		s.origin+members+"/"+url.PathEscape(who), as, "")
	s.rp.deliver(t)
	return status, got
}

// stand writes and activates a guardrail as the owner.
func (s *relayStack) stand(t *testing.T, text string) {
	t.Helper()
	status, got := s.create(t, s.owner, textBody("guardrail", text))
	require.Equal(t, http.StatusCreated, status, got)
	status, got = s.send(t, http.MethodPost, "/"+policyID(t, got)+"/activate", s.owner, "")
	require.Equal(t, http.StatusNoContent, status, got)
}

// ADR-0473 decision 5: putting in, taking out and deleting free nobody
// of a guardrail that is on them, for teams and for projects alike.
func TestMembershipGuardrail_NobodyFreesThemselvesOfAGuardrail(t *testing.T) {
	for _, of := range []struct{ route, kind string }{
		{route: "groups", kind: policyfeed.TeamType},
		{route: "projects", kind: policyfeed.ProjectType},
	} {
		t.Run(of.route, func(t *testing.T) {
			s := newRelayStack(t, realRelay)
			bob := "grn:root/iam/user/bob"
			admin := s.adminGRN.String()
			frozen, frozenID := s.made(t, of.route, "frozen")
			exempt, exemptID := s.made(t, of.route, "exempt")
			other, _ := s.made(t, of.route, "other")
			for _, members := range []string{frozen, other} {
				status, got := s.put(t, s.owner, members, admin)
				require.Equal(t, http.StatusNoContent, status, got)
			}
			s.stand(t, fmt.Sprintf(`forbid (principal in %s::%q, action == Iam::Action::"org.read", resource);`,
				of.kind, frozenID))
			s.stand(t, fmt.Sprintf(`forbid (principal is Iam::User, action == Iam::Action::"org.read", resource)
unless { principal in %s::%q };`, of.kind, exemptID))

			status, got := s.take(t, s.admin, frozen, admin)
			assert.Equal(t, http.StatusForbidden, status, "leaving: %s", got)
			status, got = browse(t, http.MethodDelete, s.origin+path.Dir(frozen), s.admin, "")
			assert.Equal(t, http.StatusForbidden, status, "deleting: %s", got)
			status, got = s.put(t, s.admin, exempt, admin)
			assert.Equal(t, http.StatusForbidden, status, "entering: %s", got)
			moved, err := feedpg.NewStore(s.rp.pool).Proposed(t.Context(),
				policyfeed.Membership{In: policyfeed.Entity{Type: of.kind, ID: frozenID}},
				[]policyfeed.Entity{{Type: policyfeed.UserType, ID: admin}})
			require.NoError(t, err)
			assert.Len(t, moved, 1, "the admin is still in what was refused")

			// Controls: what frees no party of the caller's goes on.
			status, got = s.take(t, s.admin, other, admin)
			assert.Equal(t, http.StatusNoContent, status, "a team no guardrail reads: %s", got)
			status, got = s.put(t, s.admin, frozen, bob)
			assert.Equal(t, http.StatusNoContent, status, "putting another under it: %s", got)
			status, got = s.take(t, s.admin, frozen, bob)
			assert.Equal(t, http.StatusNoContent, status, "taking another out: %s", got)
			status, got = s.put(t, s.owner, exempt, admin)
			assert.Equal(t, http.StatusNoContent, status, "the owner exempts them: %s", got)
			status, got = s.take(t, s.owner, frozen, admin)
			assert.Equal(t, http.StatusNoContent, status, "the owner takes them out: %s", got)
		})
	}
}
