package api_test

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam/lib/grn"
	apigen "github.com/garamsh/garam/platform/api"
	"github.com/garamsh/garam/platform/internal/org"
	"github.com/garamsh/garam/platform/internal/policydecision"
	"github.com/garamsh/garam/platform/internal/registration"
)

// memoryRegistrations holds what the Postgres store holds, in the same
// terms, so the routes are held against the store's contract. The
// store's own tests hold the contract against Postgres.
type memoryRegistrations struct {
	bots []registration.Bot
	mail []registration.Mail
}

func (m *memoryRegistrations) find(g grn.GRN) *registration.Bot {
	for i := range m.bots {
		if m.bots[i].GRN == g {
			return &m.bots[i]
		}
	}
	return nil
}

// owned is the registration of owner, or nothing: another member's is
// not found.
func (m *memoryRegistrations) owned(g, owner grn.GRN) (*registration.Bot, error) {
	b := m.find(g)
	if b == nil || b.Owner != owner {
		return nil, registration.ErrBotNotFound
	}
	return b, nil
}

func (m *memoryRegistrations) add(o, owner grn.GRN, b registration.Bot) registration.Bot {
	b.GRN = registration.NewBotGRN(o, "reg-"+strconv.Itoa(len(m.bots)+1))
	b.Organization, b.Owner, b.OwnerName = o, owner, "Owner"
	b.CreatedAt = time.Unix(0, 0).UTC()
	m.bots = append(m.bots, b)
	return b
}

func (m *memoryRegistrations) Request(_ context.Context, o, owner grn.GRN, offer registration.Offer) (registration.Bot, error) {
	return m.add(o, owner, registration.Bot{
		Name: offer.Name, State: registration.StateRequested, StartedBy: registration.StartedByOwner,
		RunsOn: offer.RunsOn, Isolation: offer.Isolation, Soul: offer.Soul, SoulVersion: 1,
	}), nil
}

func (m *memoryRegistrations) Invite(_ context.Context, o, owner grn.GRN, name string) (registration.Bot, error) {
	return m.add(o, owner, registration.Bot{
		Name: name, State: registration.StateInvited, StartedBy: registration.StartedByOrganization,
	}), nil
}

func (m *memoryRegistrations) ReviseSoul(_ context.Context, g, owner grn.GRN, soul string) (registration.Bot, error) {
	b, err := m.owned(g, owner)
	if err != nil {
		return registration.Bot{}, err
	}
	if b.State != registration.StateRequested {
		return registration.Bot{}, registration.ErrWrongState
	}
	b.Soul, b.SoulVersion = soul, b.SoulVersion+1
	return *b, nil
}

func (m *memoryRegistrations) Approve(_ context.Context, g grn.GRN, version int) (registration.Bot, error) {
	b := m.find(g)
	switch {
	case b == nil:
		return registration.Bot{}, registration.ErrBotNotFound
	case b.State != registration.StateRequested:
		return registration.Bot{}, registration.ErrWrongState
	case b.SoulVersion != version:
		return registration.Bot{}, registration.ErrSoulChanged
	}
	b.State, b.DecidedAt = registration.StateActive, time.Unix(1, 0).UTC()
	return *b, nil
}

func (m *memoryRegistrations) Answer(_ context.Context, g, owner grn.GRN, offer registration.Offer) (registration.Bot, error) {
	b, err := m.owned(g, owner)
	if err != nil {
		return registration.Bot{}, err
	}
	if b.State != registration.StateInvited {
		return registration.Bot{}, registration.ErrWrongState
	}
	b.Name, b.RunsOn, b.Isolation, b.Soul, b.SoulVersion = offer.Name, offer.RunsOn, offer.Isolation, offer.Soul, 1
	b.State = registration.StateRequested
	return *b, nil
}

func (m *memoryRegistrations) SetIsolation(_ context.Context, g, owner grn.GRN, i registration.Isolation) (registration.Bot, error) {
	b, err := m.owned(g, owner)
	if err != nil {
		return registration.Bot{}, err
	}
	if b.State != registration.StateRequested && b.State != registration.StateActive {
		return registration.Bot{}, registration.ErrWrongState
	}
	m.placed(b, b.Isolation != i)
	b.Isolation = i
	return *b, nil
}

func (m *memoryRegistrations) SetRunsOn(_ context.Context, g, owner grn.GRN, r registration.RunsOn) (registration.Bot, error) {
	b, err := m.owned(g, owner)
	if err != nil {
		return registration.Bot{}, err
	}
	if b.State != registration.StateRequested && b.State != registration.StateActive {
		return registration.Bot{}, registration.ErrWrongState
	}
	m.placed(b, b.RunsOn != r)
	b.RunsOn = r
	return *b, nil
}

// placed does what the store does for a change of place: an active
// bot's change is stamped, a requested one raises the version read.
func (m *memoryRegistrations) placed(b *registration.Bot, changed bool) {
	if !changed {
		return
	}
	switch b.State {
	case registration.StateActive:
		b.PlaceChangedAt = time.Unix(3, 0).UTC()
	case registration.StateRequested:
		b.SoulVersion++
	}
}

func (m *memoryRegistrations) End(_ context.Context, g grn.GRN) error {
	b := m.find(g)
	if b == nil {
		return registration.ErrBotNotFound
	}
	if b.State != registration.StateEnded {
		b.State, b.EndedAt = registration.StateEnded, time.Unix(2, 0).UTC()
	}
	return nil
}

func (m *memoryRegistrations) ListActive(_ context.Context, o grn.GRN) ([]registration.Bot, error) {
	var out []registration.Bot
	for _, b := range m.bots {
		if b.Organization == o && b.State == registration.StateActive {
			out = append(out, b)
		}
	}
	return out, nil
}

func (m *memoryRegistrations) ListAll(_ context.Context, o grn.GRN, owner *grn.GRN) ([]registration.Bot, error) {
	var out []registration.Bot
	for _, b := range m.bots {
		if b.Organization == o && (owner == nil || b.Owner == *owner) {
			out = append(out, b)
		}
	}
	return out, nil
}

func (m *memoryRegistrations) Get(_ context.Context, g grn.GRN) (*registration.Bot, error) {
	if b := m.find(g); b != nil {
		c := *b
		return &c, nil
	}
	return nil, registration.ErrBotNotFound
}

func (m *memoryRegistrations) Send(_ context.Context, g, person grn.GRN, body string) (registration.Mail, error) {
	b := m.find(g)
	if b == nil {
		return registration.Mail{}, registration.ErrBotNotFound
	}
	if b.State != registration.StateActive {
		return registration.Mail{}, registration.ErrNotActive
	}
	mail := registration.Mail{
		ID: "m" + strconv.Itoa(len(m.mail)+1), Bot: g, Person: person, Direction: registration.DirectionIn,
		Body: body, CreatedAt: time.Unix(0, 0).UTC(),
	}
	m.mail = append(m.mail, mail)
	return mail, nil
}

func (m *memoryRegistrations) Waiting(context.Context, grn.GRN, int) ([]registration.Mail, error) {
	return nil, nil
}

func (m *memoryRegistrations) Take(context.Context, grn.GRN, string) error { return nil }

func (m *memoryRegistrations) Reply(context.Context, grn.GRN, string, string) (registration.Mail, error) {
	return registration.Mail{}, registration.ErrMailNotFound
}

func (m *memoryRegistrations) Replies(_ context.Context, person grn.GRN, _ time.Time, _ int) ([]registration.Mail, error) {
	var out []registration.Mail
	for _, x := range m.mail {
		if x.Direction == registration.DirectionOut && x.Person == person {
			out = append(out, x)
		}
	}
	return out, nil
}

// registrationFixture is an organization with an administrator who may
// register bots, a member who owns one, and another member.
type registrationFixture struct {
	*fixture
	store          *memoryRegistrations
	allowed        map[permission]bool
	slug           string
	admin, member  *http.Cookie
	reader, nobody *http.Cookie
}

func newRegistrationFixture(t *testing.T) *registrationFixture {
	t.Helper()
	f := newFixture(t)
	store := &memoryRegistrations{}
	f.server.WithRegistrations(store)
	admin := f.sessionCookieFor(t, "admin-sub", "Admin")
	slug := createOrg(t, f, admin, "acme")
	for _, sub := range []string{"member-sub", "reader-sub"} {
		require.NoError(t, f.orgs.AddMember(testCtx(t), org.NewMembership(orgGRNOf(slug), userGRNOf(sub), org.RoleMember)))
	}
	allowed := map[permission]bool{
		{userGRNOf("admin-sub"), org.ActionBotRead}: true, {userGRNOf("admin-sub"), org.ActionBotRegister}: true,
		{userGRNOf("member-sub"), org.ActionBotRead}: true, {userGRNOf("reader-sub"), org.ActionBotRead}: true,
	}
	f.answers(func(q policydecision.Question) (bool, error) {
		return allowed[permission{q.Subject, q.Action}], nil
	})
	return &registrationFixture{
		fixture: f, store: store, allowed: allowed, slug: slug, admin: admin,
		member: f.sessionCookieFor(t, "member-sub", "Member"),
		reader: f.sessionCookieFor(t, "reader-sub", "Reader"),
		nobody: f.sessionCookieFor(t, "nobody-sub", "Nobody"),
	}
}

func (f *registrationFixture) path(rest string) string { return "/orgs/" + f.slug + rest }

func (f *registrationFixture) botPath(b apigen.RegisteredBot, rest string) string {
	return f.path("/registered-bots/" + b.Grn[len("grn:"+f.slug+"/iam/bot/"):] + rest)
}

const offerBody = `{"name":"Reviewer","soul":"Reads pull requests.","runsOn":"member_pc","isolation":"on_this_pc"}`

func (f *registrationFixture) request(t *testing.T, body string) apigen.RegisteredBot {
	t.Helper()
	rec := f.do(t, "POST", f.path("/registered-bots"), body, f.member)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	return decodeBody[apigen.RegisteredBot](t, rec)
}

// TestRegistration_AnOwnerRequestsAndAnAdministratorAccepts holds the
// handshake the owner starts: the offer waits, both sides read the SOUL
// before acceptance, only an administrator accepts, what is accepted is
// the version that was read, and mail is refused until it is active.
func TestRegistration_AnOwnerRequestsAndAnAdministratorAccepts(t *testing.T) {
	f := newRegistrationFixture(t)

	bot := f.request(t, offerBody)
	assert.Equal(t, apigen.RegisteredBotStateRequested, bot.State)
	assert.Equal(t, apigen.RegisteredBotStartedByOwner, bot.StartedBy)
	require.NotNil(t, bot.Soul)
	assert.Equal(t, "Reads pull requests.", *bot.Soul)
	require.NotNil(t, bot.Notice, "the organization is told a member's PC runs it")
	assert.Contains(t, *bot.Notice, "runs on a member PC")

	assert.Empty(t, decodeBody[apigen.RegisteredBotList](t, f.do(t, "GET", f.path("/registered-bots"), "", f.reader)).Bots,
		"a registration that is not active is not listed to members")
	assert.Equal(t, http.StatusConflict, f.do(t, "POST", f.botPath(bot, "/mail"), `{"body":"hi"}`, f.reader).Code,
		"mail to a registration that is not active is refused")

	for name, cookie := range map[string]*http.Cookie{"owner": f.member, "administrator": f.admin} {
		rec := f.do(t, "GET", f.botPath(bot, ""), "", cookie)
		require.Equal(t, http.StatusOK, rec.Code, name)
		got := decodeBody[apigen.RegisteredBot](t, rec)
		require.NotNil(t, got.Soul, name)
		assert.Equal(t, "Reads pull requests.", *got.Soul, "the %s reads the SOUL before acceptance", name)
	}
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", f.botPath(bot, ""), "", f.reader).Code, "another member does not")

	mine := decodeBody[apigen.RegisteredBotList](t, f.do(t, "GET", f.path("/bot-registrations"), "", f.member)).Bots
	assert.Len(t, mine, 1)
	assert.Empty(t, decodeBody[apigen.RegisteredBotList](t, f.do(t, "GET", f.path("/bot-registrations"), "", f.reader)).Bots,
		"a member reads only their own registrations")
	assert.Len(t, decodeBody[apigen.RegisteredBotList](t, f.do(t, "GET", f.path("/bot-registrations"), "", f.admin)).Bots, 1,
		"an administrator reads them all")
	assert.Nil(t, mine[0].Soul, "a list carries no SOUL")

	revised := f.do(t, "PUT", f.botPath(bot, "/soul"), `{"soul":"Reads and answers."}`, f.member)
	require.Equal(t, http.StatusOK, revised.Code, revised.Body.String())
	require.NotNil(t, decodeBody[apigen.RegisteredBot](t, revised).SoulVersion)
	assert.Equal(t, 2, *decodeBody[apigen.RegisteredBot](t, revised).SoulVersion)
	assert.Equal(t, http.StatusNotFound, f.do(t, "PUT", f.botPath(bot, "/soul"), `{"soul":"x"}`, f.reader).Code)

	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", f.botPath(bot, "/approval"), `{"soulVersion":2}`, f.member).Code,
		"the owner cannot accept their own offer")
	assert.Equal(t, http.StatusConflict, f.do(t, "POST", f.botPath(bot, "/approval"), `{"soulVersion":1}`, f.admin).Code,
		"an administrator who read the earlier SOUL does not accept the later one")
	rec := f.do(t, "POST", f.botPath(bot, "/approval"), `{"soulVersion":2}`, f.admin)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, apigen.RegisteredBotStateActive, decodeBody[apigen.RegisteredBot](t, rec).State)
	assert.Equal(t, http.StatusConflict, f.do(t, "PUT", f.botPath(bot, "/soul"), `{"soul":"x"}`, f.member).Code,
		"the SOUL is not revised once accepted")
	assert.Equal(t, http.StatusConflict, f.do(t, "POST", f.botPath(bot, "/approval"), `{"soulVersion":2}`, f.admin).Code, "nor accepted twice")

	listed := decodeBody[apigen.RegisteredBotList](t, f.do(t, "GET", f.path("/registered-bots"), "", f.reader)).Bots
	require.Len(t, listed, 1)
	require.NotNil(t, listed[0].RunsOn)
	assert.Equal(t, apigen.BotRunsOnMemberPc, *listed[0].RunsOn)
	require.NotNil(t, listed[0].Isolation)
	assert.Equal(t, apigen.OnThisPc, *listed[0].Isolation)
	assert.Equal(t, "Owner", listed[0].Owner.Name, "the organization sees whose bot it is")
	assert.Nil(t, listed[0].Soul)
	assert.Equal(t, http.StatusCreated, f.do(t, "POST", f.botPath(bot, "/mail"), `{"body":"hi"}`, f.reader).Code)
}

// TestRegistration_TheOrganizationInvitesTheOwnerAnswersAndAnAdministratorAccepts
// holds the handshake the organization starts: the owner answers by
// attaching the SOUL, the registration is then requested, and it is
// active only once an administrator accepts it with the SOUL in view.
func TestRegistration_TheOrganizationInvitesTheOwnerAnswersAndAnAdministratorAccepts(t *testing.T) {
	f := newRegistrationFixture(t)
	invite := `{"user":"` + userGRNOf("member-sub").String() + `","name":"Triage"}`

	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", f.path("/bot-registrations"), invite, f.member).Code,
		"only an administrator invites")
	assert.Equal(t, http.StatusBadRequest, f.do(t, "POST", f.path("/bot-registrations"), `{"user":"nope","name":"T"}`, f.admin).Code)
	rec := f.do(t, "POST", f.path("/bot-registrations"), invite, f.admin)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	bot := decodeBody[apigen.RegisteredBot](t, rec)
	assert.Equal(t, apigen.RegisteredBotStateInvited, bot.State)
	assert.Equal(t, apigen.RegisteredBotStartedByOrganization, bot.StartedBy)
	assert.Nil(t, bot.Soul, "an invitation holds no SOUL")

	assert.Equal(t, http.StatusConflict, f.do(t, "POST", f.botPath(bot, "/mail"), `{"body":"hi"}`, f.reader).Code, "an invitation takes no mail")
	assert.Equal(t, http.StatusConflict, f.do(t, "POST", f.botPath(bot, "/approval"), `{"soulVersion":1}`, f.admin).Code,
		"the organization cannot accept before a SOUL is attached")
	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", f.botPath(bot, "/answer"), offerBody, f.reader).Code,
		"another member cannot answer it")
	assert.Equal(t, http.StatusBadRequest, f.do(t, "POST", f.botPath(bot, "/answer"),
		`{"name":"T","soul":"","runsOn":"cluster","isolation":"isolated"}`, f.member).Code)
	rec = f.do(t, "POST", f.botPath(bot, "/answer"),
		`{"name":"Triage","soul":"Sorts issues.","runsOn":"cluster","isolation":"isolated"}`, f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeBody[apigen.RegisteredBot](t, rec)
	assert.Equal(t, apigen.RegisteredBotStateRequested, got.State, "answering does not activate it")
	assert.Nil(t, got.Notice, "a cluster bot is not opened from a member's PC")
	assert.Equal(t, http.StatusConflict, f.do(t, "POST", f.botPath(bot, "/mail"), `{"body":"hi"}`, f.reader).Code,
		"still no mail before the administrator accepts")
	assert.Equal(t, http.StatusConflict, f.do(t, "POST", f.botPath(bot, "/answer"), offerBody, f.member).Code, "answered once")

	read := decodeBody[apigen.RegisteredBot](t, f.do(t, "GET", f.botPath(bot, ""), "", f.admin))
	require.NotNil(t, read.Soul, "the administrator reads the SOUL before accepting")
	assert.Equal(t, "Sorts issues.", *read.Soul)
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", f.botPath(bot, "/approval"), `{"soulVersion":1}`, f.member).Code)
	rec = f.do(t, "POST", f.botPath(bot, "/approval"), `{"soulVersion":1}`, f.admin)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, apigen.RegisteredBotStateActive, decodeBody[apigen.RegisteredBot](t, rec).State)
	assert.Equal(t, http.StatusCreated, f.do(t, "POST", f.botPath(bot, "/mail"), `{"body":"hi"}`, f.reader).Code)
}

// TestRegistration_EndingKeepsTheRecordAndItsMail holds that ending sets
// a state and deletes nothing, that the owner or an administrator ends
// it and nobody else, and that an ended registration takes no mail.
func TestRegistration_EndingKeepsTheRecordAndItsMail(t *testing.T) {
	f := newRegistrationFixture(t)
	bot := f.request(t, offerBody)
	require.Equal(t, http.StatusOK, f.do(t, "POST", f.botPath(bot, "/approval"), `{"soulVersion":1}`, f.admin).Code)
	require.Equal(t, http.StatusCreated, f.do(t, "POST", f.botPath(bot, "/mail"), `{"body":"hi"}`, f.reader).Code)

	assert.Equal(t, http.StatusNotFound, f.do(t, "DELETE", f.botPath(bot, ""), "", f.reader).Code, "another member cannot end it")
	assert.Equal(t, http.StatusNoContent, f.do(t, "DELETE", f.botPath(bot, ""), "", f.member).Code)
	assert.Equal(t, http.StatusNoContent, f.do(t, "DELETE", f.botPath(bot, ""), "", f.admin).Code, "ending twice changes nothing")

	all := decodeBody[apigen.RegisteredBotList](t, f.do(t, "GET", f.path("/bot-registrations"), "", f.admin)).Bots
	require.Len(t, all, 1, "the record stays")
	assert.Equal(t, apigen.RegisteredBotStateEnded, all[0].State)
	assert.NotNil(t, all[0].EndedAt)
	assert.Len(t, f.store.mail, 1, "and so does its mail")
	assert.Empty(t, decodeBody[apigen.RegisteredBotList](t, f.do(t, "GET", f.path("/registered-bots"), "", f.reader)).Bots)
	assert.Equal(t, http.StatusConflict, f.do(t, "POST", f.botPath(bot, "/mail"), `{"body":"again"}`, f.reader).Code)
	assert.Len(t, f.store.mail, 1)
}

// TestRegistration_IsolationIsShownAndNeverRefuses holds that the
// owner's desktop sets it and nothing is refused for it.
func TestRegistration_IsolationIsShownAndNeverRefuses(t *testing.T) {
	f := newRegistrationFixture(t)
	bot := f.request(t, offerBody)

	rec := f.do(t, "PUT", f.botPath(bot, "/isolation"), `{"isolation":"isolated"}`, f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotNil(t, decodeBody[apigen.RegisteredBot](t, rec).Isolation)
	assert.Equal(t, apigen.Isolated, *decodeBody[apigen.RegisteredBot](t, rec).Isolation)
	assert.Equal(t, http.StatusNotFound, f.do(t, "PUT", f.botPath(bot, "/isolation"), `{"isolation":"isolated"}`, f.reader).Code)
	assert.Equal(t, http.StatusBadRequest, f.do(t, "PUT", f.botPath(bot, "/isolation"), `{"isolation":"strong"}`, f.member).Code)

	require.Equal(t, http.StatusOK, f.do(t, "PUT", f.botPath(bot, "/isolation"), `{"isolation":"on_this_pc"}`, f.member).Code)
	assert.Equal(t, http.StatusConflict, f.do(t, "POST", f.botPath(bot, "/approval"), `{"soulVersion":1}`, f.admin).Code,
		"a change of place after the administrator read is not accepted unread")
	require.Equal(t, http.StatusOK, f.do(t, "POST", f.botPath(bot, "/approval"), `{"soulVersion":3}`, f.admin).Code,
		"a bot on this PC as read is accepted")
}

// TestRegistration_ChangeOfPlaceAfterActivationIsShownNotAsked holds
// that where the bot runs and its isolation change under an active
// registration without asking the organization again, and that the
// administrators read when it changed.
func TestRegistration_ChangeOfPlaceAfterActivationIsShownNotAsked(t *testing.T) {
	f := newRegistrationFixture(t)
	bot := f.request(t, offerBody)
	require.Equal(t, http.StatusOK, f.do(t, "POST", f.botPath(bot, "/approval"), `{"soulVersion":1}`, f.admin).Code)
	got := decodeBody[apigen.RegisteredBot](t, f.do(t, "GET", f.botPath(bot, ""), "", f.admin))
	assert.Nil(t, got.PlaceChangedAt, "nothing has changed yet")

	assert.Equal(t, http.StatusOK, f.do(t, "PUT", f.botPath(bot, "/isolation"), `{"isolation":"on_this_pc"}`, f.member).Code)
	got = decodeBody[apigen.RegisteredBot](t, f.do(t, "GET", f.botPath(bot, ""), "", f.admin))
	assert.Nil(t, got.PlaceChangedAt, "the same isolation is no change")

	rec := f.do(t, "PUT", f.botPath(bot, "/runs-on"), `{"runsOn":"cluster"}`, f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got = decodeBody[apigen.RegisteredBot](t, f.do(t, "GET", f.botPath(bot, ""), "", f.admin))
	require.NotNil(t, got.PlaceChangedAt, "the administrators read when it changed")
	assert.Equal(t, apigen.RegisteredBotState("active"), got.State, "and the registration is not asked again")
	assert.Equal(t, apigen.BotRunsOn("cluster"), *got.RunsOn)

	assert.Equal(t, http.StatusBadRequest, f.do(t, "PUT", f.botPath(bot, "/runs-on"), `{"runsOn":"cloud"}`, f.member).Code)
	assert.Equal(t, http.StatusNotFound, f.do(t, "PUT", f.botPath(bot, "/runs-on"), `{"runsOn":"cluster"}`, f.reader).Code)

	require.Equal(t, http.StatusNoContent, f.do(t, "DELETE", f.botPath(bot, ""), "", f.member).Code)
	assert.Equal(t, http.StatusConflict, f.do(t, "PUT", f.botPath(bot, "/runs-on"), `{"runsOn":"member_pc"}`, f.member).Code,
		"an ended registration takes no change")
}

// TestRegistration_StaysInsideTheOrganizationAndItsPolicy holds the
// isolation of the routes: a person outside the organization is
// refused whatever the policy says, a bot of one organization is not
// reached through another, and a member the policy denies is refused.
func TestRegistration_StaysInsideTheOrganizationAndItsPolicy(t *testing.T) {
	f := newRegistrationFixture(t)
	bot := f.request(t, offerBody)
	require.Equal(t, http.StatusOK, f.do(t, "POST", f.botPath(bot, "/approval"), `{"soulVersion":1}`, f.admin).Code)
	other := createOrg(t, f.fixture, f.admin, "other")
	slug := bot.Grn[len("grn:"+f.slug+"/iam/bot/"):]

	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", "/orgs/"+other+"/registered-bots/"+slug+"/mail", `{"body":"hi"}`, f.admin).Code)
	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", "/orgs/"+other+"/registered-bots/"+slug+"/approval", `{"soulVersion":1}`, f.admin).Code)
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", "/orgs/"+other+"/registered-bots/"+slug, "", f.admin).Code)
	assert.Empty(t, f.store.mail)

	for _, c := range []struct{ method, path, body string }{
		{"POST", f.path("/registered-bots"), offerBody},
		{"GET", f.path("/registered-bots"), ""},
		{"GET", f.path("/bot-registrations"), ""},
		{"POST", f.botPath(bot, "/mail"), `{"body":"hi"}`},
		{"DELETE", f.botPath(bot, ""), ""},
	} {
		assert.Equal(t, http.StatusForbidden, f.do(t, c.method, c.path, c.body, f.nobody).Code, "%s %s", c.method, c.path)
	}

	delete(f.allowed, permission{userGRNOf("admin-sub"), org.ActionBotRegister})
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", f.path("/bot-registrations"),
		`{"user":"`+userGRNOf("member-sub").String()+`","name":"T"}`, f.admin).Code, "an administrator the policy denies iam:bot.register")
	delete(f.allowed, permission{userGRNOf("reader-sub"), org.ActionBotRead})
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", f.botPath(bot, "/mail"), `{"body":"hi"}`, f.reader).Code,
		"a member the policy denies iam:bot.read")
}

// TestRegistration_HoldsItsBounds holds what a request may carry.
func TestRegistration_HoldsItsBounds(t *testing.T) {
	f := newRegistrationFixture(t)
	post := func(body string) int { return f.do(t, "POST", f.path("/registered-bots"), body, f.member).Code }
	offer := func(name, soul, runsOn string) string {
		return `{"name":"` + name + `","soul":"` + soul + `","runsOn":"` + runsOn + `","isolation":"isolated"}`
	}

	assert.Equal(t, http.StatusBadRequest, post(offer(" ", "s", "cluster")), "a blank name")
	assert.Equal(t, http.StatusBadRequest, post(offer(`a\u0000`, "s", "cluster")), "a NUL character in a name")
	assert.Equal(t, http.StatusBadRequest, post(offer("n", "", "cluster")), "no SOUL")
	assert.Equal(t, http.StatusBadRequest, post(offer("n", strings.Repeat("s", registration.MaxSoul+1), "cluster")), "a SOUL of 65537 characters")
	assert.Equal(t, http.StatusBadRequest, post(offer("n", "s", "cloud")), "an unknown place")
	assert.Equal(t, http.StatusBadRequest, post(`{"name":"n","soul":"s","runsOn":"cluster","isolation":"strong"}`), "an unknown isolation")
	assert.Equal(t, http.StatusCreated, post(offer("n", strings.Repeat("s", registration.MaxSoul), "cluster")), "a SOUL of 65536 characters")

	bot := f.request(t, offerBody)
	require.Equal(t, http.StatusOK, f.do(t, "POST", f.botPath(bot, "/approval"), `{"soulVersion":1}`, f.admin).Code)
	assert.Equal(t, http.StatusBadRequest, f.do(t, "POST", f.botPath(bot, "/mail"),
		`{"body":"`+strings.Repeat("a", registration.MaxBody+1)+`"}`, f.reader).Code, "a body of 65537 characters")
	assert.Equal(t, http.StatusBadRequest, f.do(t, "POST", f.botPath(bot, "/mail"), `{"body":"a\u0000b"}`, f.reader).Code)
	assert.Equal(t, http.StatusCreated, f.do(t, "POST", f.botPath(bot, "/mail"),
		`{"body":"`+strings.Repeat("a", registration.MaxBody)+`"}`, f.reader).Code, "a body of 65536 characters")
}

// TestRegistration_NoStoreIsUnavailable and the routes that went with
// the owner as the bot: nothing lets the owner's session take or answer
// a registered bot's mail.
func TestRegistration_NoStoreIsUnavailableAndOwnerMailRoutesAreGone(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	assert.Equal(t, http.StatusServiceUnavailable, f.do(t, "POST", "/orgs/"+slug+"/registered-bots", offerBody, owner).Code)

	for _, c := range []struct{ method, path string }{
		{"GET", "/me/desktops/pc-1/mail"},
		{"PUT", "/me/desktops/pc-1/mail/m1/taken"},
		{"POST", "/me/desktops/pc-1/mail/m1/replies"},
		{"PUT", "/me/desktops/pc-1/organizations/" + slug + "/bots"},
	} {
		code := f.do(t, c.method, c.path, `{}`, owner).Code
		assert.Contains(t, []int{http.StatusNotFound, http.StatusMethodNotAllowed}, code, "%s %s", c.method, c.path)
	}
}
