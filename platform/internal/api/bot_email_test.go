package api_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/grn"
)

// silentMailboxes holds bots whose email was never set; whatever else is
// asked of it panics.
type silentMailboxes struct{ agentemail.Mailboxes }

func (silentMailboxes) Read(context.Context, grn.GRN, grn.GRN) (agentemail.Settings, error) {
	return agentemail.Settings{}, nil
}

func (silentMailboxes) MayRead(context.Context, grn.GRN, grn.GRN, grn.GRN) (bool, error) {
	return false, nil
}

func (silentMailboxes) PartyNames(context.Context, grn.GRN, []grn.GRN) (map[grn.GRN]string, error) {
	return nil, nil
}

// noLiveDomain is a store that holds no domain; whatever else is asked of
// it panics.
type noLiveDomain struct{ agentemail.Repository }

func (noLiveDomain) Live(context.Context, grn.GRN) ([]agentemail.Domain, error) { return nil, nil }

func TestGetBotEmail_TellsNoMailServiceFromNoDomain(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	f.permit(permission{userGRNOf("owner-sub"), org.ActionBotConfigure})
	path := "/orgs/" + slug + "/bots/helper/email"

	// A deployment that keeps bots' email and sets no mail service.
	f.server.WithAgentEmail(agentemail.NewRecipients(silentMailboxes{}), nil)
	rec := f.do(t, "GET", path, "", owner)
	require.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	refused := decodeBody[apigen.Error](t, rec)
	require.NotNil(t, refused.Reason, rec.Body.String())
	assert.Equal(t, agentemail.ReasonUnconfigured, *refused.Reason)

	f.server.WithAgentEmail(agentemail.NewRecipients(silentMailboxes{}),
		agentemail.NewService(noLiveDomain{}, nil, nil, agentemail.Config{}, time.Now))
	rec = f.do(t, "GET", path, "", owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	mail := decodeBody[apigen.BotEmail](t, rec)
	require.NotNil(t, mail.Available, rec.Body.String())
	assert.False(t, *mail.Available, "no domain is connected")
}
