package api

import (
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The question of the guardrails names the writer alone, so a change
// made by anyone but a person signed in is refused.
func TestKeepsGuardrails_RefusesWhoIsNotAPersonInPerson(t *testing.T) {
	ada := grn.New("acme", user.ServiceType, "ada")
	for _, by := range []*user.User{
		{GRN: grn.New("acme", "bot", "helper"), OnBehalfOf: ada},
		{GRN: ada, OnBehalfOf: grn.New("acme", user.ServiceType, "kim")},
	} {
		err := (&Server{}).keepsGuardrails(httptest.NewRequest("DELETE", "/", nil), "acme", by, policyfeed.Membership{})
		assert.True(t, errorx.IsKind(err, errorx.KindPermissionDenied), "%s: %v", by.GRN, err)
	}
	assert.NoError(t, (&Server{}).keepsGuardrails(httptest.NewRequest("DELETE", "/", nil), "acme",
		&user.User{GRN: ada}, policyfeed.Membership{}))
}
