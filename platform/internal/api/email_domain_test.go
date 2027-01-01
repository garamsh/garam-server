package api_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/grn"
)

// noEmailDomains is a store no domain was connected in; whatever else is
// asked of it panics.
type noEmailDomains struct{ agentemail.Repository }

func (noEmailDomains) List(context.Context, grn.GRN, uuid.UUID, int) ([]agentemail.Domain, error) {
	return nil, nil
}

func TestListEmailDomains_TellsNoMailServiceFromNoDomain(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	member := f.sessionCookieFor(t, "member-sub", "Member")
	slug := createOrg(t, f, owner, "acme")
	f.permit(permission{userGRNOf("owner-sub"), org.ActionEmailDomainManage})
	path := "/orgs/" + slug + "/email-domains"

	// A deployment that keeps bots' email and sets no mail service.
	f.server.WithAgentEmail(agentemail.NewRecipients(nil), nil)
	rec := f.do(t, "GET", path, "", owner)
	require.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	refused := decodeBody[apigen.Error](t, rec)
	require.NotNil(t, refused.Reason, rec.Body.String())
	assert.Equal(t, agentemail.ReasonUnconfigured, *refused.Reason)
	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", path, "", member).Code,
		"who may not manage it is not told whether there is one")

	f.server.WithAgentEmail(agentemail.NewRecipients(nil),
		agentemail.NewService(noEmailDomains{}, nil, nil, agentemail.Config{}, time.Now))
	rec = f.do(t, "GET", path, "", owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Empty(t, decodeBody[apigen.EmailDomainPage](t, rec).Domains)
}
