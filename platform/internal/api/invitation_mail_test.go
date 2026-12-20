package api_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/mail"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// fakeSender keeps what it was handed, or refuses with fail.
type fakeSender struct {
	mu   sync.Mutex
	sent []mail.Message
	fail error
}

func (s *fakeSender) Send(_ context.Context, m mail.Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return s.fail
	}
	s.sent = append(s.sent, m)
	return nil
}

// fakeSuppressions holds the suppressed hashes a test sets.
type fakeSuppressions map[mail.Hash]bool

func (s fakeSuppressions) Suppress(_ context.Context, h mail.Hash, _ mail.Cause) error {
	s[h] = true
	return nil
}

func (s fakeSuppressions) Suppressed(_ context.Context, h mail.Hash) (bool, error) {
	return s[h], nil
}

// mailFixture is a fixture whose server mails invitations, with an
// organization acme the owner may invite to.
func mailFixture(t *testing.T) (*fixture, *fakeSender, fakeSuppressions, *http.Cookie, string) {
	t.Helper()
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	f.permit(permission{userGRNOf("owner-sub"), org.ActionOrgInvite})
	sender := &fakeSender{}
	suppressed := fakeSuppressions{}
	f.server.WithMail(api.InvitationMail{
		Sender:       sender,
		Suppressions: suppressed,
		Console:      &url.URL{Scheme: "https", Host: "garam.sh"},
	})
	return f, sender, suppressed, owner, slug
}

// TestCreateInvitation_MailsTheAddress: an address is mailed the
// invitation's link, in both languages and both forms, and garam keeps
// its Hash and not the address.
func TestCreateInvitation_MailsTheAddress(t *testing.T) {
	f, sender, _, owner, slug := mailFixture(t)

	rec := f.do(t, "POST", "/orgs/"+slug+"/invitations", `{"role":"admin","email":"Ada@example.com"}`, owner)
	require.Equal(t, http.StatusCreated, rec.Code)
	inv := decodeBody[apigen.Invitation](t, rec)
	require.NotNil(t, inv.Mail)
	assert.Equal(t, apigen.InvitationMailSent, *inv.Mail)

	require.Len(t, sender.sent, 1)
	m := sender.sent[0]
	link := "https://garam.sh/console/invitations/" + inv.Token
	assert.Equal(t, "Ada@example.com", m.To)
	assert.Contains(t, m.Subject, "acme")
	for _, body := range []string{m.Text, m.HTML} {
		assert.Contains(t, body, link)
		assert.Contains(t, body, "관리자")
		assert.Contains(t, body, "an admin")
	}
	assert.Equal(t, 1, strings.Count(m.HTML, "<a "), "the mail asks for one thing")

	stored, err := f.orgs.GetInvitation(testCtx(t), inv.Token)
	require.NoError(t, err)
	require.NotNil(t, stored.Email)
	assert.Equal(t, mail.HashOf("ada@example.com"), *stored.Email)

	page := decodeBody[apigen.PendingInvitationPage](t, f.do(t, "GET", "/orgs/"+slug+"/invitations", "", owner))
	assert.True(t, page.Mails)
	require.Len(t, page.Invitations, 1)
	assert.True(t, page.Invitations[0].Emailed)
}

// TestCreateInvitation_RefusesAnAddressWhereNoMailIsSent: without mail
// configured an address is refused and nothing is created; the same
// request without one is the control.
func TestCreateInvitation_RefusesAnAddressWhereNoMailIsSent(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	f.permit(permission{userGRNOf("owner-sub"), org.ActionOrgInvite})

	rec := f.do(t, "POST", "/orgs/"+slug+"/invitations", `{"role":"member","email":"ada@example.com"}`, owner)
	require.Equal(t, http.StatusConflict, rec.Code)
	e := decodeBody[apigen.Error](t, rec)
	require.NotNil(t, e.Reason)
	assert.Equal(t, "mail_unconfigured", *e.Reason)
	page := decodeBody[apigen.PendingInvitationPage](t, f.do(t, "GET", "/orgs/"+slug+"/invitations", "", owner))
	assert.False(t, page.Mails)
	assert.Empty(t, page.Invitations)

	rec = f.do(t, "POST", "/orgs/"+slug+"/invitations", `{"role":"member"}`, owner)
	require.Equal(t, http.StatusCreated, rec.Code)
	assert.Nil(t, decodeBody[apigen.Invitation](t, rec).Mail)
}

// TestCreateInvitation_SendsNothingToASuppressedAddress: the
// invitation stands and says why no mail went; another address is the
// control that mail is sent.
func TestCreateInvitation_SendsNothingToASuppressedAddress(t *testing.T) {
	f, sender, suppressed, owner, slug := mailFixture(t)
	suppressed[mail.HashOf("gone@example.com")] = true

	rec := f.do(t, "POST", "/orgs/"+slug+"/invitations", `{"role":"member","email":"gone@example.com"}`, owner)
	require.Equal(t, http.StatusCreated, rec.Code)
	inv := decodeBody[apigen.Invitation](t, rec)
	assert.Equal(t, apigen.InvitationMailSuppressed, *inv.Mail)
	assert.Empty(t, sender.sent)
	assert.True(t, f.orgs.holdsInvitation(inv.Token))

	rec = f.do(t, "POST", "/orgs/"+slug+"/invitations", `{"role":"member","email":"here@example.com"}`, owner)
	require.Equal(t, http.StatusCreated, rec.Code)
	assert.Equal(t, apigen.InvitationMailSent, *decodeBody[apigen.Invitation](t, rec).Mail)
	assert.Len(t, sender.sent, 1)
}

// TestCreateInvitation_KeepsTheInvitationWhenTheMailFails: a refused
// mail leaves the link to hand over.
func TestCreateInvitation_KeepsTheInvitationWhenTheMailFails(t *testing.T) {
	f, sender, _, owner, slug := mailFixture(t)
	sender.fail = errorx.New(errorx.KindUnavailable, "smtp dial")

	rec := f.do(t, "POST", "/orgs/"+slug+"/invitations", `{"role":"member","email":"ada@example.com"}`, owner)
	require.Equal(t, http.StatusCreated, rec.Code)
	inv := decodeBody[apigen.Invitation](t, rec)
	assert.Equal(t, apigen.InvitationMailFailed, *inv.Mail)
	assert.True(t, f.orgs.holdsInvitation(inv.Token))
}

// TestCreateInvitation_RefusesWhatIsNotOneAddress: nothing is created
// or sent for a value that is not one bare address; one bare address
// is the control.
func TestCreateInvitation_RefusesWhatIsNotOneAddress(t *testing.T) {
	f, sender, _, owner, slug := mailFixture(t)
	for _, email := range []string{"ada", "ada@example.com, eve@example.com"} {
		rec := f.do(t, "POST", "/orgs/"+slug+"/invitations", `{"role":"member","email":"`+email+`"}`, owner)
		assert.Equal(t, http.StatusBadRequest, rec.Code, email)
	}
	assert.Empty(t, sender.sent)
	page := decodeBody[apigen.PendingInvitationPage](t, f.do(t, "GET", "/orgs/"+slug+"/invitations", "", owner))
	assert.Empty(t, page.Invitations)

	rec := f.do(t, "POST", "/orgs/"+slug+"/invitations", `{"role":"member","email":"ada@example.com"}`, owner)
	assert.Equal(t, http.StatusCreated, rec.Code, "one bare address is taken")
	assert.Len(t, sender.sent, 1)
}

// TestAcceptInvitation_AdmitsOnlyTheAccountTheAddressBelongsTo: the
// first account to accept by an address holds it, and a later
// invitation to that address refuses another account 403 and admits
// the holder.
func TestAcceptInvitation_AdmitsOnlyTheAccountTheAddressBelongsTo(t *testing.T) {
	f, _, _, owner, slug := mailFixture(t)
	invite := func() string {
		rec := f.do(t, "POST", "/orgs/"+slug+"/invitations", `{"role":"member","email":"ada@example.com"}`, owner)
		require.Equal(t, http.StatusCreated, rec.Code)
		return decodeBody[apigen.Invitation](t, rec).Token
	}
	ada := f.sessionCookieFor(t, "ada-sub", "Ada")
	eve := f.sessionCookieFor(t, "eve-sub", "Eve")

	require.Equal(t, http.StatusOK, f.do(t, "POST", "/invitations/"+invite()+"/accept", "", ada).Code)
	require.NoError(t, f.orgs.RemoveMember(testCtx(t), grn.Org(slug), userGRNOf("ada-sub"), org.RoleMember))

	again := invite()
	rec := f.do(t, "POST", "/invitations/"+again+"/accept", "", eve)
	require.Equal(t, http.StatusForbidden, rec.Code)
	e := decodeBody[apigen.Error](t, rec)
	require.NotNil(t, e.Reason)
	assert.Equal(t, "invitation_other_account", *e.Reason)
	assert.False(t, f.orgs.spent(again))

	assert.Equal(t, http.StatusOK, f.do(t, "POST", "/invitations/"+again+"/accept", "", ada).Code)
}
