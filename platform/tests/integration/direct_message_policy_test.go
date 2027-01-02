//go:build policyservice

package integration_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"

	directmessagepg "github.com/garamsh/garam-server/platform/internal/directmessage/postgres"
)

// TestDelegatedAuthorityPolicy_AMemberWritesToAMemberUntilForbidden has
// the policy service itself let a member write to another by themself,
// and stop it where the organization forbids it (garam ADR-0498
// decision 4).
func TestDelegatedAuthorityPolicy_AMemberWritesToAMemberUntilForbidden(t *testing.T) {
	w := newSeatHTTP(t)
	w.srv.WithDirectMessages(directmessagepg.New(w.pool, keySpace(t, w.pool)))
	const path = "/v1/orgs/acme/direct-messages"
	draft := func(id string) map[string]any {
		return map[string]any{"to": w.user("cy").String(), "requestId": id, "body": "hello"}
	}

	w.ok(http.StatusCreated, "dee", http.MethodPost, path, draft("r-1"))

	w.guards("quiet", `forbid (principal, action == Iam::Action::"message.send", resource);`)
	status, out := w.as("dee", http.MethodPost, path, draft("r-2"))
	assert.Equal(t, http.StatusForbidden, status, "%v", out)
}
