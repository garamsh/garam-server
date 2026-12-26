package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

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

func (s fakeSuppressions) Allow(_ context.Context, h mail.Hash) (bool, error) {
	held := s[h]
	delete(s, h)
	return held, nil
}

func (s fakeSuppressions) Suppressed(_ context.Context, h mail.Hash) (bool, error) {
	return s[h], nil
}

// fakeSends counts sends per organization, ignoring the window: a test
// runs inside one.
type fakeSends struct {
	mu    sync.Mutex
	taken map[grn.GRN]int
}

func (s *fakeSends) TakeSend(_ context.Context, o grn.GRN, limit int, _ time.Duration) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.taken[o] >= limit {
		return false, nil
	}
	s.taken[o]++
	return true, nil
}

// mailFixture is a fixture whose server mails invitations, with an
// organization acme the owner may invite to.
func mailFixture(t *testing.T) (*fixture, *fakeSender, fakeSuppressions, *http.Cookie, string) {
	t.Helper()
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	f.permit(permission{userGRNOf("owner-sub"), org.ActionOrgInvite}, permission{userGRNOf("owner-sub"), org.ActionOrgUpdate})
	sender := &fakeSender{}
	suppressed := fakeSuppressions{}
	f.server.WithMail(api.InvitationMail{
		Sender:       sender,
		Suppressions: suppressed,
		Sends:        &fakeSends{taken: map[grn.GRN]int{}},
		Console:      &url.URL{Scheme: "https", Host: "garam.sh"},
	}).WithSignInAddresses(f.orgs)
	return f, sender, suppressed, owner, slug
}

var mailedLink = regexp.MustCompile(`https://garam\.sh/console/invitations/([A-Za-z0-9_-]+)`)

// mailedToken reads the token out of the link a mail carries: the only
// place a mailed invitation's token goes.
func mailedToken(t *testing.T, m mail.Message) string {
	t.Helper()
	found := mailedLink.FindStringSubmatch(m.Text)
	require.NotNil(t, found, "the mail carries the link")
	return found[1]
}

// invite mails an invitation to address and answers its token, read
// from the mail.
func invite(t *testing.T, f *fixture, sender *fakeSender, owner *http.Cookie, slug, address string) string {
	t.Helper()
	rec := f.do(t, "POST", "/orgs/"+slug+"/invitations", `{"role":"member","email":"`+address+`"}`, owner)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	return mailedToken(t, sender.sent[len(sender.sent)-1])
}

func reasonOf(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	e := decodeBody[apigen.Error](t, rec)
	require.NotNil(t, e.Reason, rec.Body.String())
	return *e.Reason
}

// TestCreateInvitation_MailsTheAddressAndAnswersNoToken: an address is
// mailed the invitation's link, in both languages and both forms;
// garam keeps its Hash and not the address, and the answer carries no
// token, so whoever asked for the mail cannot accept it in the
// mailbox's place. A link invitation is the control that a token is
// answered.
func TestCreateInvitation_MailsTheAddressAndAnswersNoToken(t *testing.T) {
	f, sender, _, owner, slug := mailFixture(t)

	rec := f.do(t, "POST", "/orgs/"+slug+"/invitations", `{"role":"admin","email":"Ada@example.com"}`, owner)
	require.Equal(t, http.StatusCreated, rec.Code)
	inv := decodeBody[apigen.Invitation](t, rec)
	assert.Nil(t, inv.Token, "a mailed invitation's token goes to the mailbox alone")
	assert.NotContains(t, rec.Body.String(), "token")

	require.Len(t, sender.sent, 1)
	m := sender.sent[0]
	token := mailedToken(t, m)
	assert.Equal(t, "ada@example.com", m.To.Mailbox())
	assert.Contains(t, m.Subject, "acme")
	for _, body := range []string{m.Text, m.HTML} {
		assert.Contains(t, body, "https://garam.sh/console/invitations/"+token)
		assert.Contains(t, body, "관리자")
		assert.Contains(t, body, "an admin")
	}
	assert.Equal(t, 1, strings.Count(m.HTML, "<a "), "the mail asks for one thing")

	stored, err := f.orgs.GetInvitation(testCtx(t), token)
	require.NoError(t, err)
	require.NotNil(t, stored.Email)
	assert.Equal(t, addressHash(t, "ada@example.com"), *stored.Email)

	page := decodeBody[apigen.PendingInvitationPage](t, f.do(t, "GET", "/orgs/"+slug+"/invitations", "", owner))
	assert.True(t, page.Mails)
	require.Len(t, page.Invitations, 1)
	assert.True(t, page.Invitations[0].Emailed)

	rec = f.do(t, "POST", "/orgs/"+slug+"/invitations", `{"role":"member"}`, owner)
	require.Equal(t, http.StatusCreated, rec.Code)
	link := decodeBody[apigen.Invitation](t, rec)
	require.NotNil(t, link.Token, "a link invitation answers its token")
	assert.True(t, f.orgs.holdsInvitation(*link.Token))
}

// TestCreateInvitation_RefusesAnAddressWhereNoMailIsSent: without mail
// configured an address is refused and nothing is created; the same
// request without one is the control.
func TestCreateInvitation_RefusesAnAddressWhereNoMailIsSent(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	f.permit(permission{userGRNOf("owner-sub"), org.ActionOrgInvite}, permission{userGRNOf("owner-sub"), org.ActionOrgUpdate})

	rec := f.do(t, "POST", "/orgs/"+slug+"/invitations", `{"role":"member","email":"ada@example.com"}`, owner)
	require.Equal(t, http.StatusConflict, rec.Code)
	assert.Equal(t, "mail_unconfigured", reasonOf(t, rec))
	page := decodeBody[apigen.PendingInvitationPage](t, f.do(t, "GET", "/orgs/"+slug+"/invitations", "", owner))
	assert.False(t, page.Mails)
	assert.Empty(t, page.Invitations)

	rec = f.do(t, "POST", "/orgs/"+slug+"/invitations", `{"role":"member"}`, owner)
	require.Equal(t, http.StatusCreated, rec.Code)
}

// TestCreateInvitation_RefusesASuppressedAddress: nothing is created or
// sent; another address is the control that mail is sent.
func TestCreateInvitation_RefusesASuppressedAddress(t *testing.T) {
	f, sender, suppressed, owner, slug := mailFixture(t)
	suppressed[addressHash(t, "gone@example.com")] = true

	rec := f.do(t, "POST", "/orgs/"+slug+"/invitations", `{"role":"member","email":"gone@example.com"}`, owner)
	require.Equal(t, http.StatusConflict, rec.Code)
	assert.Equal(t, "mail_suppressed", reasonOf(t, rec))
	assert.Empty(t, sender.sent)
	page := decodeBody[apigen.PendingInvitationPage](t, f.do(t, "GET", "/orgs/"+slug+"/invitations", "", owner))
	assert.Empty(t, page.Invitations)

	invite(t, f, sender, owner, slug, "here@example.com")
	assert.Len(t, sender.sent, 1)
}

// TestCreateInvitation_DeletesTheInvitationWhenTheMailFails: a refused
// mail leaves no invitation, since nobody else holds its token, and
// says so by its own 503 reason.
func TestCreateInvitation_DeletesTheInvitationWhenTheMailFails(t *testing.T) {
	f, sender, _, owner, slug := mailFixture(t)
	sender.fail = errorx.New(errorx.KindUnavailable, "smtp dial")

	rec := f.do(t, "POST", "/orgs/"+slug+"/invitations", `{"role":"member","email":"ada@example.com"}`, owner)
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.Equal(t, "mail_failed", reasonOf(t, rec))
	page := decodeBody[apigen.PendingInvitationPage](t, f.do(t, "GET", "/orgs/"+slug+"/invitations", "", owner))
	assert.Empty(t, page.Invitations)

	sender.fail = nil
	invite(t, f, sender, owner, slug, "ada@example.com")
	page = decodeBody[apigen.PendingInvitationPage](t, f.do(t, "GET", "/orgs/"+slug+"/invitations", "", owner))
	assert.Len(t, page.Invitations, 1, "control: a mail the service took leaves its invitation")
}

// TestCreateInvitation_BoundsAnOrganizationsMail: past the hourly
// bound an organization's mail is refused 429 and nothing is created;
// every send up to it is the control.
func TestCreateInvitation_BoundsAnOrganizationsMail(t *testing.T) {
	f, sender, _, owner, slug := mailFixture(t)
	for i := range 50 {
		rec := f.do(t, "POST", "/orgs/"+slug+"/invitations", `{"role":"member","email":"a`+strings.Repeat("a", i)+`@example.com"}`, owner)
		require.Equal(t, http.StatusCreated, rec.Code, "send %d", i)
	}

	rec := f.do(t, "POST", "/orgs/"+slug+"/invitations", `{"role":"member","email":"one-more@example.com"}`, owner)
	require.Equal(t, http.StatusTooManyRequests, rec.Code)
	assert.Equal(t, "mail_rate_limited", reasonOf(t, rec))
	assert.Len(t, sender.sent, 50)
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

	invite(t, f, sender, owner, slug, "ada@example.com")
	assert.Len(t, sender.sent, 1, "one bare address is taken")
}

// TestCreateInvitation_RefusesAMemberWhoMayNotInvite: a member without
// org.invite sends nothing; the owner's send is the control.
func TestCreateInvitation_RefusesAMemberWhoMayNotInvite(t *testing.T) {
	f, sender, _, owner, slug := mailFixture(t)
	member := f.sessionCookieFor(t, "member-sub", "Member")

	rec := f.do(t, "POST", "/orgs/"+slug+"/invitations", `{"role":"member","email":"ada@example.com"}`, member)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Empty(t, sender.sent)

	invite(t, f, sender, owner, slug, "ada@example.com")
	assert.Len(t, sender.sent, 1)
}

// TestAcceptInvitation_AdmitsOnlyTheAccountTheAddressIsVerifiedFor: an
// account whose verified sign-in address is another is refused 403 and
// the invitation stays unspent; the account verified for the address
// accepts it.
func TestAcceptInvitation_AdmitsOnlyTheAccountTheAddressIsVerifiedFor(t *testing.T) {
	f, sender, _, owner, slug := mailFixture(t)
	ada := f.sessionCookieFor(t, "ada-sub", "Ada")
	eve := f.sessionCookieFor(t, "eve-sub", "Eve")
	adaHash, eveHash := addressHash(t, "ada@example.com"), addressHash(t, "eve@example.com")
	require.NoError(t, f.orgs.RecordSignInAddress(testCtx(t), userGRNOf("ada-sub"), &adaHash))
	require.NoError(t, f.orgs.RecordSignInAddress(testCtx(t), userGRNOf("eve-sub"), &eveHash))

	token := invite(t, f, sender, owner, slug, "Ada@Example.com")
	rec := f.do(t, "POST", "/invitations/"+token+"/accept", "", eve)
	require.Equal(t, http.StatusForbidden, rec.Code)
	assert.Equal(t, "invitation_other_account", reasonOf(t, rec))
	assert.False(t, f.orgs.spent(token))

	assert.Equal(t, http.StatusOK, f.do(t, "POST", "/invitations/"+token+"/accept", "", ada).Code)
}

// TestAcceptInvitation_TakesAMailedLinkFromAnAccountWithNoVerifiedAddress:
// nothing names the mailbox such an account holds, so the invitation
// admits it as a link would, once; nothing binds the address to it for
// another organization's invitation.
func TestAcceptInvitation_TakesAMailedLinkFromAnAccountWithNoVerifiedAddress(t *testing.T) {
	f, sender, _, owner, slug := mailFixture(t)
	pat := f.sessionCookieFor(t, "pat-sub", "Pat")
	other := f.sessionCookieFor(t, "other-sub", "Other")

	token := invite(t, f, sender, owner, slug, "pat@example.com")
	require.Equal(t, http.StatusOK, f.do(t, "POST", "/invitations/"+token+"/accept", "", pat).Code)
	assert.Equal(t, http.StatusConflict, f.do(t, "POST", "/invitations/"+token+"/accept", "", other).Code,
		"the invitation is spent once")

	require.NoError(t, f.orgs.RemoveMember(testCtx(t), grn.Org(slug), userGRNOf("pat-sub"), org.RoleMember))
	again := invite(t, f, sender, owner, slug, "pat@example.com")
	assert.Equal(t, http.StatusOK, f.do(t, "POST", "/invitations/"+again+"/accept", "", other).Code,
		"no earlier acceptance holds the address")
}

// TestAcceptInvitation_RefusesAnExpiredMailedLink: the mail's link is
// spent by its expiry like any invitation; the same link before it is
// the control.
func TestAcceptInvitation_RefusesAnExpiredMailedLink(t *testing.T) {
	f, sender, _, owner, slug := mailFixture(t)
	ada := f.sessionCookieFor(t, "ada-sub", "Ada")
	fresh := invite(t, f, sender, owner, slug, "ada@example.com")
	stale := invite(t, f, sender, owner, slug, "ada@example.com")
	f.orgs.expire(stale)

	rec := f.do(t, "POST", "/invitations/"+stale+"/accept", "", ada)
	require.Equal(t, http.StatusConflict, rec.Code)
	assert.Equal(t, "invitation_expired", reasonOf(t, rec))

	assert.Equal(t, http.StatusOK, f.do(t, "POST", "/invitations/"+fresh+"/accept", "", ada).Code)
}

// TestOauthCallback_RecordsTheVerifiedAddress: a sign-in whose provider
// verified an address keeps its Hash, and one that verified none
// forgets it.
func TestOauthCallback_RecordsTheVerifiedAddress(t *testing.T) {
	f := callbackFixture(t)
	f.server.WithSignInAddresses(f.orgs)
	f.provider.identity.VerifiedEmail = "Ada@Example.com"
	require.NoError(t, f.states.Issue(testCtx(t), "state-1", time.Minute, signingUp))
	require.Equal(t, http.StatusFound, f.callback(t, "state-1").Code)
	h, ok := f.orgs.signInAddress(f.accountBy(t, "google", "123"))
	require.True(t, ok)
	assert.Equal(t, addressHash(t, "ada@example.com"), h)

	f.provider.identity.VerifiedEmail = ""
	require.NoError(t, f.states.Issue(testCtx(t), "state-2", time.Minute, signingUp))
	require.Equal(t, http.StatusFound, f.callback(t, "state-2").Code)
	_, ok = f.orgs.signInAddress(f.accountBy(t, "google", "123"))
	assert.False(t, ok)
}

func addressHash(t *testing.T, s string) mail.Hash {
	t.Helper()
	a, err := mail.ParseAddress(s)
	require.NoError(t, err)
	return mail.HashOf(a)
}
