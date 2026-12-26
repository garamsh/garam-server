//go:build policyservice

package integration_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
)

// Writing is asked on the skills' page once it is there, so a list on
// it holds who makes a skill, and a share of it alone lets a member.
func TestDocumentAccess_AListOnTheSkillsPageHoldsWhoMakesASkill(t *testing.T) {
	ctx := context.Background()
	w := newAccessWorld(t)
	const skills = "/v1/orgs/acme/skills"
	status, out := w.as("ada", http.MethodPost, skills, map[string]any{"title": "Refunds"})
	require.Equal(t, http.StatusCreated, status, out)
	top, err := w.store.AllChildren(ctx, w.acme, "")
	require.NoError(t, err)
	var under document.Node
	for _, p := range top {
		if p.Reserved == document.ReservedSkills {
			under = p
		}
	}
	require.NotEmpty(t, under.ID)
	w.list(under.ID, true, given{w.user("bob"), "edit"}, given{w.user("dee"), "view"})

	// Refused as a page under it is: one who may not read the page is
	// not told it is there (ADR-0373).
	for who, refused := range map[string]int{"cy": http.StatusNotFound, "dee": http.StatusForbidden} {
		status, out = w.as(who, http.MethodPost, skills, map[string]any{"title": "Theirs"})
		assert.Equal(t, refused, status, "%s: %v", who, out)
	}
	made, err := w.store.AllChildren(ctx, w.acme, under.ID)
	require.NoError(t, err)
	assert.Len(t, made, 1)

	status, out = w.as("bob", http.MethodPost, skills, map[string]any{"title": "Returns"})
	assert.Equal(t, http.StatusCreated, status, out)
}
